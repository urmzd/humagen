package platform

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
)

const ToolGitHubMerge = "github_merge_pull_request"

var mergeRepo = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,39}/[a-zA-Z0-9_.-]{1,100}$`)
var mergeBranch = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.\/-]{0,127}$`)
var mergeHead = regexp.MustCompile(`^[0-9a-f]{40}$`)
var errMergeUnavailable = fmt.Errorf("%w: GitHub merge requires a private console session, a linked GitHub account and an installation that grants this action on the exact repository", operations.ErrDenied)

type githubMerge struct {
	ref    github.Ref
	base   string
	head   string
	person string
	prompt string
}

func (p *Platform) githubPrivateWriteScope(req runtime.Request, unavailable error) (runs.Run, string, error) {
	run, person, err := p.ownPrivateConversation(req)
	if err != nil || !req.Park || IsEvaluation(run) || run.Client != "" || runs.AskedBy(run) != person ||
		p.foreign(req.Tenant, req.RunID) || p.aloneWith(req, person) != nil || !p.byPolicy(req.Tenant, person).Can(auth.RunsWrite) {
		return runs.Run{}, "", unavailable
	}
	return run, person, nil
}

func (p *Platform) githubMergeRequest(req runtime.Request, args map[string]any) (githubMerge, error) {
	_, person, err := p.githubPrivateWriteScope(req, errMergeUnavailable)
	if err != nil {
		return githubMerge{}, err
	}
	repo, head, base := arg(args, "repository"), arg(args, "head_sha"), arg(args, "base")
	number, parseErr := strconv.Atoi(arg(args, "pull_request"))
	if len(args) != 4 || !mergeRepo.MatchString(repo) || !mergeHead.MatchString(head) || !mergeBranch.MatchString(base) || parseErr != nil || number < 1 {
		return githubMerge{}, errors.New("provide an owner/repository, a positive pull request number, the destination branch and its full pull request head SHA")
	}
	owner, name, _ := strings.Cut(repo, "/")
	if name == "." || name == ".." {
		return githubMerge{}, errMergeUnavailable
	}
	prompt := fmt.Sprintf("Squash merge https://github.com/%s/pull/%d into %s at head %s? This can trigger the repository's deployment workflows.", repo, number, base, head)
	return githubMerge{ref: github.Ref{Owner: owner, Repo: name, Number: number}, base: base, head: head, person: person, prompt: prompt}, nil
}

func (p *Platform) githubWriteSeat(st *seat, tenant, agent, repo, tool string) bool {
	if st.client.Tenant != tenant || st.installed == nil {
		return false
	}
	c, enabled := p.currentInstallation(st.client)
	if !enabled || !c.Routes(agent) || c.GitHub == nil || c.Capabilities == nil || !c.AllowsAction(tool) {
		return false
	}
	return repo == "" || slices.ContainsFunc(c.GitHub.ActionRepositories, func(grant string) bool { return strings.EqualFold(grant, repo) })
}

// githubWriteAPI resolves an unambiguous, currently enabled installation.
func (p *Platform) githubWriteAPI(ctx context.Context, req runtime.Request, ref github.Ref, tool string, unavailable error) (*seat, github.API, error) {
	repo := ref.Owner + "/" + ref.Repo
	if !p.readableElsewhere(req.Tenant, repo) {
		return nil, nil, unavailable
	}
	var chosen *seat
	for _, st := range p.surfaces[github.Name].all() {
		if !p.githubWriteSeat(st, req.Tenant, req.Agent(), repo, tool) {
			continue
		}
		if chosen != nil {
			return nil, nil, errors.New("github: more than one installation grants this action")
		}
		chosen = st
	}
	if chosen == nil || !chosen.installed.Covers(ctx, ref.Owner, ref.Repo) {
		return nil, nil, unavailable
	}
	api, ok := chosen.commenter.(github.API)
	if !ok {
		return nil, nil, unavailable
	}
	return chosen, api, nil
}

func (p *Platform) githubMergeOffered(turn *ToolTurn) error {
	run, _, err := p.githubPrivateWriteScope(turn.Request, errMergeUnavailable)
	if err == nil {
		for _, st := range p.surfaces[github.Name].all() {
			if p.githubWriteSeat(st, run.Tenant, run.Agent, "", ToolGitHubMerge) {
				return nil
			}
		}
	}
	return &notOffered{err: errMergeUnavailable, note: "Open a private console session and use a GitHub installation with explicitly enabled pull request merges."}
}

func (p *Platform) githubMergeApproval() ToolApproval {
	return ToolApproval{Mode: ApprovalAlways, SelfApproval: true, PerCall: func(call ApprovalCall) (ToolApproval, bool) {
		merge, err := p.githubMergeRequest(call.Request, call.Call.Arguments)
		if err != nil {
			return ToolApproval{}, false
		}
		return ToolApproval{Mode: ApprovalAlways, Approvers: []string{merge.person}, SelfApproval: true,
			Expires: policyApprovalWait, Prompt: func(ApprovalCall) string { return merge.prompt }}, true
	}}
}

func (p *Platform) githubMergeTool(req runtime.Request) types.Tool {
	return &types.ToolFunc{Def: types.ToolDef{
		Name:        ToolGitHubMerge,
		Description: "Ask the requester to approve one exact GitHub squash merge. Use the current pull request head and base. After GitHub confirms a merge, check its workflow separately to verify any deployment.",
		Parameters: schema([]string{"repository", "pull_request", "base", "head_sha"}, map[string]string{
			"repository": "Exact GitHub owner/repository", "pull_request": "Pull request number as text",
			"base": "Destination branch", "head_sha": "Full current pull request head commit SHA",
		}),
	}, Fn: func(ctx context.Context, args map[string]any) (string, error) {
		merge, err := p.githubMergeRequest(req, args)
		if err != nil {
			return "", err
		}
		info, _ := types.ToolCallInfoFromContext(ctx)
		if !approvedExactToolCall(req, info.ID, ToolGitHubMerge, merge.person, merge.prompt) {
			return "", fmt.Errorf("%w: this exact merge requires the requester's approval", operations.ErrDenied)
		}
		ref := merge.ref
		repo := ref.Owner + "/" + ref.Repo
		chosen, api, err := p.githubWriteAPI(ctx, req, ref, ToolGitHubMerge, errMergeUnavailable)
		if err != nil {
			return "", err
		}
		writer, ok := api.(github.PullMergeAPI)
		if !ok {
			return "", errMergeUnavailable
		}
		account, err := p.Accounts.Of(req.Tenant, accounts.GitHub, merge.person)
		if err != nil {
			return "", errMergeUnavailable
		}
		if err := p.authorizeLinkedFixPull(ctx, api, req.Tenant, merge.person, account.ID, ref); err != nil {
			return "", err
		}
		if _, _, err := p.githubPrivateWriteScope(req, errMergeUnavailable); err != nil || !p.githubWriteSeat(chosen, req.Tenant, req.Agent(), repo, ToolGitHubMerge) {
			return "", errMergeUnavailable
		}
		sha, err := writer.SquashMergePull(ctx, ref, merge.base, merge.head)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("GitHub confirmed https://github.com/%s/pull/%d merged into %s at commit %s. Deployment status requires a separate workflow check.", repo, ref.Number, merge.base, sha), nil
	}}
}
