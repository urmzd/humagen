package platform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/types"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/artifacts"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
)

const ToolGitHubDraft = "github_open_draft_pull_request"

const maxDraftManifestBytes = 1 << 20

var errDraftUnavailable = fmt.Errorf("%w: opening a GitHub draft requires your private coding session, a linked GitHub account and an installation that grants draft PRs on the selected repository", operations.ErrDenied)

type githubDraft struct {
	ref      github.Ref
	request  transport.DraftPullRequest
	manifest artifacts.Artifact
	person   string
	prompt   string
}

func (p *Platform) githubDraftOffered(turn *ToolTurn) error {
	run, _, err := p.githubPrivateWriteScope(turn.Request, errDraftUnavailable)
	if err == nil {
		for _, repo := range p.sessionRepos(run.Tenant, run.Thread) {
			for _, st := range p.surfaces[github.Name].all() {
				if p.githubWriteSeat(st, run.Tenant, run.Agent, repo.Repo, ToolGitHubDraft) {
					return nil
				}
			}
		}
	}
	return &notOffered{err: errDraftUnavailable, note: "Select a repository in your private coding session and enable the draft pull request action for it."}
}

func (p *Platform) githubDraftRequest(req runtime.Request, args map[string]any) (githubDraft, error) {
	run, person, err := p.githubPrivateWriteScope(req, errDraftUnavailable)
	if err != nil {
		return githubDraft{}, err
	}
	repo, base, sha := arg(args, "repository"), arg(args, "base"), arg(args, "base_sha")
	title, body, id := arg(args, "title"), arg(args, "body"), arg(args, "manifest")
	if len(args) != 6 || !mergeRepo.MatchString(repo) || !mergeBranch.MatchString(base) || !transport.ValidCheckoutRef(base) ||
		!mergeHead.MatchString(sha) || strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") ||
		len(title) > 180 || len(body) > native.MaxQuestionText || id == "" || len(id) > 128 {
		return githubDraft{}, errors.New("provide the selected repository, destination branch, full checkout SHA, title, description and published manifest ID")
	}
	owner, name, _ := strings.Cut(repo, "/")
	if name == "." || name == ".." {
		return githubDraft{}, errDraftUnavailable
	}
	if !slices.ContainsFunc(p.sessionRepos(req.Tenant, run.Thread), func(selected SessionRepo) bool {
		return strings.EqualFold(selected.Repo, repo) && draftCheckoutMatchesBase(selected.Ref, base, sha)
	}) || !slices.ContainsFunc(run.Repos, func(checkout runs.RepoCheckout) bool {
		return strings.EqualFold(checkout.Repo, repo) && checkout.Status == runs.RepoCheckedOut &&
			checkout.Commit == sha && draftCheckoutMatchesBase(checkout.Ref, base, sha)
	}) {
		return githubDraft{}, errors.New("open the selected repository in the sandbox and verify the destination branch and checkout SHA before proposing a draft")
	}
	manifest, err := p.Artifacts.Get(req.Tenant, id)
	if err != nil || manifest.Thread != run.Thread || manifest.Run != run.ID ||
		manifest.Size <= 0 || manifest.Size > maxDraftManifestBytes || manifest.SHA256 == "" {
		return githubDraft{}, errors.New("publish the checked files as a JSON change manifest in this coding run and provide its artifact ID")
	}

	draft := transport.DraftPullRequest{Base: transport.RepositoryBase{Name: base, SHA: sha}, Title: title, Body: body}
	prompt := fmt.Sprintf("Open a draft pull request in %s against %s at %s?\n\nTitle: %s\n\n%s\n\nReview the exact file contents in %s (artifact %s, SHA-256 %s) before approving.",
		repo, base, sha, title, body, manifest.Title, manifest.ID, manifest.SHA256)
	if len(prompt) > native.MaxQuestionText {
		return githubDraft{}, errors.New("shorten the pull request description so the full draft fits in the approval")
	}
	return githubDraft{ref: github.Ref{Owner: owner, Repo: name}, request: draft, manifest: manifest, person: person, prompt: prompt}, nil
}

func draftCheckoutMatchesBase(ref, branch, sha string) bool {
	return ref == "" || ref == branch || ref == "refs/heads/"+branch || ref == sha
}

func (p *Platform) githubDraftApproval() ToolApproval {
	return ToolApproval{Mode: ApprovalAlways, SelfApproval: true, PerCall: func(call ApprovalCall) (ToolApproval, bool) {
		draft, err := p.githubDraftRequest(call.Request, call.Call.Arguments)
		if err != nil {
			return ToolApproval{}, false
		}
		return ToolApproval{Mode: ApprovalAlways, Approvers: []string{draft.person}, SelfApproval: true,
			Expires: policyApprovalWait, Prompt: func(ApprovalCall) string { return draft.prompt }}, true
	}}
}

func (p *Platform) readDraftManifest(ctx context.Context, tenant string, manifest artifacts.Artifact) (transport.ChangeRequest, error) {
	reader, _, err := p.Blobs.Get(ctx, dirName(tenant), manifest.Key)
	if err != nil {
		return transport.ChangeRequest{}, errors.New("the approved change manifest is unavailable")
	}
	defer func() { _ = reader.Close() }()
	raw, err := io.ReadAll(io.LimitReader(reader, maxDraftManifestBytes+1))
	if err != nil || len(raw) > maxDraftManifestBytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != manifest.SHA256 {
		return transport.ChangeRequest{}, errors.New("the change manifest does not match the approved artifact")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var changes transport.ChangeRequest
	if err := decoder.Decode(&changes); err != nil || decoder.Decode(new(any)) != io.EOF {
		return transport.ChangeRequest{}, errors.New("the approved manifest must contain one JSON change object with message and files")
	}
	return changes, nil
}

func (p *Platform) githubDraftTool(req runtime.Request) types.Tool {
	return &types.ToolFunc{Def: types.ToolDef{
		Name:        ToolGitHubDraft,
		Description: "Open a GitHub draft pull request from the coding session's checked-out revision. Publish a JSON manifest containing the exact tested files first. The requester must approve that artifact and the destination in this conversation. Returns the pull request URL, branch and head SHA.",
		Parameters: schema([]string{"repository", "base", "base_sha", "title", "body", "manifest"}, map[string]string{
			"repository": "Exact selected GitHub owner/repository", "base": "Destination branch",
			"base_sha": "Full checkout commit SHA", "title": "Draft pull request title",
			"body": "Pull request description, including observed tests", "manifest": "ID of the JSON change manifest published in this run",
		}),
	}, Fn: func(ctx context.Context, args map[string]any) (string, error) {
		draft, err := p.githubDraftRequest(req, args)
		if err != nil {
			return "", err
		}
		info, _ := types.ToolCallInfoFromContext(ctx)
		if !approvedExactToolCall(req, info.ID, ToolGitHubDraft, draft.person, draft.prompt) {
			return "", fmt.Errorf("%w: this exact draft requires the requester's approval", operations.ErrDenied)
		}
		chosen, api, err := p.githubWriteAPI(ctx, req, draft.ref, ToolGitHubDraft, errDraftUnavailable)
		if err != nil {
			return "", err
		}
		writer, ok := api.(transport.DraftPullAPI)
		if !ok {
			return "", errDraftUnavailable
		}
		account, err := p.Accounts.Of(req.Tenant, accounts.GitHub, draft.person)
		if err != nil {
			return "", errDraftUnavailable
		}
		if err := p.authorizeLinkedFixPull(ctx, api, req.Tenant, draft.person, account.ID, draft.ref); err != nil {
			return "", err
		}
		draft.request.Changes, err = p.readDraftManifest(ctx, req.Tenant, draft.manifest)
		if err != nil {
			return "", err
		}
		repo := draft.ref.Owner + "/" + draft.ref.Repo
		current, err := p.githubDraftRequest(req, args)
		if err != nil || current.prompt != draft.prompt || !p.githubWriteSeat(chosen, req.Tenant, req.Agent(), repo, ToolGitHubDraft) || !p.readableElsewhere(req.Tenant, repo) {
			return "", errDraftUnavailable
		}
		result, err := writer.CreateDraftPull(ctx, draft.ref, req.RunID+"/"+info.ID, draft.request)
		if err != nil {
			return "", err
		}
		link := fmt.Sprintf("https://github.com/%s/pull/%d", repo, result.Number)
		return fmt.Sprintf("GitHub confirmed %s from branch %s at head %s.", link, result.Branch, result.SHA), nil
	}}
}
