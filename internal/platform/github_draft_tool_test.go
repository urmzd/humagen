package platform

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/types"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

type draftGitHub struct {
	*github.Fake
	writes int
	ref    github.Ref
	draft  transport.DraftPullRequest
}

func (d *draftGitHub) InstallationRepositories(context.Context, int) ([]string, error) {
	return []string{"acme/repo"}, nil
}

func (d *draftGitHub) CanWriteAs(_ context.Context, ref github.Ref, id int64) (bool, error) {
	return ref.Owner == "acme" && ref.Repo == "repo" && id == 42, nil
}

func (d *draftGitHub) CreateDraftPull(_ context.Context, ref github.Ref, _ string, draft transport.DraftPullRequest) (transport.FixPullResult, error) {
	d.writes++
	d.ref, d.draft = ref, draft
	return transport.FixPullResult{Number: 9, Branch: "humagen/fix-receipt", SHA: strings.Repeat("b", 40)}, nil
}

func TestGitHubDraftPublishesOnlyTheApprovedManifest(t *testing.T) {
	const tenant, person, repo = "acme", "ana", "acme/repo"
	policy, err := auth.ParsePolicy("draft", `role operator { allow write on runs }
grant operator to subject "ana"`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Workspace: t.TempDir(), Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if _, err = p.People.Ensure(tenant, person, people.GitHub, p.now()); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Accounts.Link(tenant, accounts.Account{Surface: accounts.GitHub, ID: "42", Login: "ana", Subject: person}); err != nil {
		t.Fatal(err)
	}
	c, err := p.Clients.Create(tenant, clients.Client{
		ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Agents: []string{BuiltinCoder},
		Identity:     clients.Identity{Owners: []string{"acme"}, Installation: "101"},
		GitHub:       &clients.GitHubOptions{ActionRepositories: []string{repo}},
		Capabilities: &clients.Capabilities{Events: []string{}, Actions: []string{ToolGitHubDraft}},
	}, clients.DefaultCaps(), p.now())
	if err != nil {
		t.Fatal(err)
	}
	peer := &draftGitHub{Fake: github.NewFake()}
	p.surfaces[github.Name].seats = []*seat{{
		client: c, commenter: peer, peer: &githubActionPeer{}, installed: github.NewInstalledRepos(peer, p.now, nil),
	}}
	req := runtime.Request{Tenant: tenant, Park: true, Definition: native.Revision{Spec: native.Spec{Name: BuiltinCoder}}}
	req.RunID = recordRunIn(t, p, tenant, BuiltinCoder, person, threads.Thread{
		Visibility: threads.Private, Participants: participantsNamed(person), Default: BuiltinCoder, Agents: []string{BuiltinCoder},
		Session: &threads.SessionIdentity{Agent: BuiltinCoder, Parent: "console", Repos: []string{repo + "@main"}},
	})
	run, err := p.Runs.Get(tenant, req.RunID)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	if err := p.Runs.RecordRepos(tenant, req.RunID, []runs.RepoCheckout{{Repo: repo, Ref: "main", Commit: sha, Status: runs.RepoCheckedOut}}); err != nil {
		t.Fatal(err)
	}
	if err := p.githubDraftOffered(&ToolTurn{Request: req}); err != nil {
		t.Fatal(err)
	}
	inventory, err := p.ClientCapabilities(tenant, c.ID)
	if err != nil || len(inventory.Actions) != 2 || inventory.Actions[1].ID != ToolGitHubDraft || !inventory.Actions[1].Enabled {
		t.Fatalf("draft action is missing from configuration: %+v, %v", inventory, err)
	}

	// Publish the checked file through the same file publication the coding agent uses.
	if err := p.PutFile(tenant, run.Thread, "changes.json", `{"message":"fix: update readme","files":[{"path":"README.md","content":"tested bytes\n"}]}`); err != nil {
		t.Fatal(err)
	}
	manifest, err := p.Publish(t.Context(), Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: BuiltinCoder, Path: "changes.json"})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"repository": repo, "base": "main", "base_sha": sha, "title": "Update README", "body": "Tests passed", "manifest": manifest.ID}
	approval, ok := p.githubDraftApproval().PerCall(ApprovalCall{Request: req, Call: types.ToolCallPart{Arguments: args}})
	if !ok || approval.Mode != ApprovalAlways {
		t.Fatal("draft did not ask for approval")
	}
	prompt := approval.Prompt(ApprovalCall{})
	if !strings.Contains(prompt, manifest.SHA256) || !strings.Contains(prompt, repo) {
		t.Fatal("approval did not identify the file and destination")
	}

	ctx := types.WithToolCallInfo(t.Context(), types.ToolCallInfo{ID: "draft", Name: ToolGitHubDraft})
	invoke := func() (string, error) { return p.githubDraftTool(req).Execute(ctx, args) }
	if _, err := invoke(); !errors.Is(err, operations.ErrDenied) || peer.writes != 0 {
		t.Fatalf("unapproved draft called GitHub: %v", err)
	}
	req.Resume = &native.Parked{
		CallID: "draft", Question: event.Question{ID: "approval", Kind: event.QuestionApproval, Prompt: prompt,
			Approvers: []string{person}, Tool: &event.QuestionTool{Name: ToolGitHubDraft, CallID: "draft"}},
		Answers: map[string]event.Answer{"draft": {QuestionID: "approval", Decision: event.DecisionApprove, By: person}},
	}
	args["body"] = "changed after approval"
	if _, err := invoke(); !errors.Is(err, operations.ErrDenied) || peer.writes != 0 {
		t.Fatalf("changed draft called GitHub: %v", err)
	}
	args["body"] = "Tests passed"
	out, err := invoke()
	if err != nil || peer.writes != 1 || !strings.Contains(out, "https://github.com/acme/repo/pull/9") {
		t.Fatalf("approved draft = %q, %v, writes = %d", out, err, peer.writes)
	}
	if peer.ref != (github.Ref{Owner: "acme", Repo: "repo"}) ||
		peer.draft.Base != (transport.RepositoryBase{Name: "main", SHA: sha}) ||
		len(peer.draft.Changes.Files) != 1 || peer.draft.Changes.Files[0].Content != "tested bytes\n" {
		t.Fatalf("published wrong destination or bytes: %+v, %+v", peer.ref, peer.draft)
	}

	c.Capabilities.Actions = []string{}
	if _, err := p.Clients.Update(tenant, c, p.now()); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(); !errors.Is(err, operations.ErrDenied) || peer.writes != 1 {
		t.Fatalf("revoked draft called GitHub: %v", err)
	}
	args["manifest"] = "art-missing"
	if _, err := invoke(); err == nil || peer.writes != 1 {
		t.Fatal("missing artifact reached GitHub")
	}
}
