package platform_test

import (
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestRepositoryGuidanceReviewPinsTheBaseDefaultBranch(t *testing.T) {
	p, f, deliver := repoStage(t)
	fake := f.githubFor("token-gh")
	ref := github.Ref{Owner: "acme", Repo: "site", Number: 7}
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "trunk", SHA: base})
	if err := fake.SeedTree(ref, base, github.FakeTree{Files: map[string]string{"AGENTS.md": "BASE GUIDANCE"}}); err != nil {
		t.Fatal(err)
	}
	if err := fake.SeedTree(ref, head, github.FakeTree{Files: map[string]string{"AGENTS.md": "HEAD GUIDANCE"}}); err != nil {
		t.Fatal(err)
	}
	path := "pkg/example/feature.go"
	if err := fake.SeedContext(ref, github.Context{Files: []github.ContextFile{{Filename: path}}}); err != nil {
		t.Fatal(err)
	}
	snapshot := reposettings.Settings{
		AutoReview:  &reposettings.AutoReview{Opened: true},
		RepoContext: &reposettings.RepoContext{Instructions: true},
	}
	if _, err := p.SetGitHubRepository(t.Context(), admin, "gh", "acme/site", snapshot, 0); err != nil {
		t.Fatal(err)
	}
	delivery := strings.Replace(pullDelivery("opened", "acme/site", head), `"head":{`, `"head":{"repo":{"full_name":"fork/site"},`, 1)
	deliver("pull_request", "guidance", delivery)
	run, ok := reviewRun(p, "acme/site", head)
	if !ok {
		t.Fatal("the review was not admitted")
	}
	raw := wire.Meta(run.Tag())[wire.MetaRepositoryGuidance]
	g, err := wire.DecodeRepositoryGuidance(raw)
	if err != nil || g.Pin.Ref != base || g.Pin.Repository != "github.com/acme/site" || !g.Review || strings.Contains(raw, "BASE GUIDANCE") {
		t.Fatalf("guidance pin = %+v, err = %v", g, err)
	}
	if !slices.Equal(g.Paths, []string{path}) {
		t.Fatalf("pinned changed paths = %v, want %q", g.Paths, path)
	}
	if got := fake.TreeReads().Trees; got != 1 {
		t.Fatalf("discovery read %d trees, want 1", got)
	}
}

func TestRepositoryGuidanceChildReadsItsParentsPin(t *testing.T) {
	f := &fakes{}
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {say("Parent answer.")}, "helper": {say("Child answer.")}},
		spawn: map[string][]string{"lead": {"helper"}},
		gates: map[string]chan struct{}{"lead": make(chan struct{})},
	}
	cfg := f.config()
	cfg.Limits = call.Limits{MaxDepth: 2, MaxFanOut: 4}
	p := stage(t, c, cfg)
	defer c.release("lead")
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Agents: []string{clients.AnyAgent}, DefaultAgent: "lead",
			Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"},
			GitHub:   &clients.GitHubOptions{ReadRepositories: []string{"acme/site"}, RepoContext: &reposettings.RepoContext{Instructions: true}},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	fake := f.githubFor("token-gh")
	ref := github.Ref{Owner: "acme", Repo: "site"}
	before, after := strings.Repeat("c", 40), strings.Repeat("d", 40)
	fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: before})
	if err := fake.SeedTree(ref, before, github.FakeTree{Files: map[string]string{"AGENTS.md": "PARENT GUIDANCE"}}); err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{
		ID: "repository-guidance-parent", Tenant: tenant, Agent: "lead", Origin: runs.OriginGitHub,
		Channel: "github://acme/site/issues/7", Text: "Start",
		Context: map[string]string{runs.MetaClient: "gh", wire.MetaRepositoryGuidance: "invalid ingress pin"},
	})
	root, err := p.Invoke(t.Context(), tag)
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, root.ID, runs.Running)
	fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: after})
	child, err := p.Call(t.Context(), tenant, root.ID, call.Request{
		Key: "inherit-repository-guidance", Agent: "helper", Mode: call.Subagent,
		Input: callInput(call.SummaryFormat{MaxWords: 20}, textMessage("user", "Read the guidance.")),
	})
	if err != nil {
		t.Fatal(err)
	}
	finished := await(t, p, child.ID, runs.Completed)
	parentPin := wire.Meta(root.Tag())[wire.MetaRepositoryGuidance]
	childPin := wire.Meta(finished.Tag())[wire.MetaRepositoryGuidance]
	g, err := wire.DecodeRepositoryGuidance(childPin)
	if err != nil || g.Pin == (repoguidance.Pin{}) || childPin != parentPin || g.Pin.Ref != before || fake.TreeReads().Trees != 1 {
		t.Fatalf("child pin = %+v, err = %v, tree reads = %d", g, err, fake.TreeReads().Trees)
	}
	req := strings.Join(c.requests("helper"), "\n")
	if !strings.Contains(req, "PARENT GUIDANCE") || strings.Contains(req, "invalid ingress pin") {
		t.Fatalf("child did not get the parent's repository guidance: %q", req)
	}
}

func TestRepositoryGuidanceSessionRetainsItsFirstPin(t *testing.T) {
	p, f, _ := repoStage(t)
	settings, err := p.SetGitHubRepository(t.Context(), admin, "gh", "acme/site", reposettings.Settings{
		RepoContext: &reposettings.RepoContext{Instructions: true},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	fake := f.githubFor("token-gh")
	ref := github.Ref{Owner: "acme", Repo: "site"}
	first, second := strings.Repeat("e", 40), strings.Repeat("f", 40)
	fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: first})
	if err := fake.SeedTree(ref, first, github.FakeTree{Files: map[string]string{"AGENTS.md": "FIRST GUIDANCE"}}); err != nil {
		t.Fatal(err)
	}
	session, err := p.StartSession(t.Context(), admin, platform.SessionInput{
		Agent: "lead", Text: "Start this repository task.", Repos: []string{"acme/site"},
	})
	if err != nil {
		t.Fatal(err)
	}
	root, err := p.Runs.LatestConversationTurn(tenant, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, root.ID, runs.Completed)
	firstPin := wire.Meta(root.Tag())[wire.MetaRepositoryGuidance]
	g, err := wire.DecodeRepositoryGuidance(firstPin)
	if err != nil || g.Pin.Ref != first {
		t.Fatalf("first pin = %+v, err = %v", g, err)
	}
	fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: second})
	if _, err := p.PostSession(t.Context(), admin, session.ID, platform.MessageInput{Text: "Continue on this task."}); err != nil {
		t.Fatal(err)
	}
	next, err := p.Runs.LatestConversationTurn(tenant, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := wire.Meta(next.Tag())[wire.MetaRepositoryGuidance]; next.ID == root.ID || got != firstPin || fake.TreeReads().Trees != 1 {
		t.Fatalf("follow-up pin = %s, want %s and no second tree read", got, firstPin)
	}
	await(t, p, next.ID, runs.Completed)

	off := false
	if _, err := p.SetGitHubRepository(t.Context(), admin, "gh", "acme/site", reposettings.Settings{CrossSurfaceReads: &off}, settings.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PostSession(t.Context(), admin, session.ID, platform.MessageInput{Text: "Continue after access changed."}); err != nil {
		t.Fatal(err)
	}
	later, err := p.Runs.LatestConversationTurn(tenant, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := wire.Meta(later.Tag())[wire.MetaRepositoryGuidance]; later.ID == next.ID || got != "" || fake.TreeReads().Trees != 1 {
		t.Fatalf("pin after GitHub-only policy = %q, want no pin and no extra reads", got)
	}
}

func TestRepositoryGuidancePullRefreshesOnlyOnNewHead(t *testing.T) {
	p, f, _ := repoStage(t)
	if _, err := p.SetGitHubRepository(t.Context(), admin, "gh", "acme/site", reposettings.Settings{
		RepoContext: &reposettings.RepoContext{Instructions: true},
	}, 0); err != nil {
		t.Fatal(err)
	}
	fake := f.githubFor("token-gh")
	ref := github.Ref{Owner: "acme", Repo: "site"}
	seed := func(sha, guidance string) {
		t.Helper()
		if err := fake.SeedTree(ref, sha, github.FakeTree{Files: map[string]string{"AGENTS.md": guidance}}); err != nil {
			t.Fatal(err)
		}
		fake.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: sha})
	}
	ask := func(key, head string) wire.RepositoryGuidance {
		t.Helper()
		const origin = "github://acme/site/pull/7"
		tag := wire.NewEvent(wire.Raise{
			ID: key, Tenant: tenant, Agent: "lead", Origin: runs.OriginGitHub, Channel: origin, Text: "Review this pull request.",
			Context: map[string]string{runs.MetaClient: "gh"},
		})
		tag.Source = origin
		wire.SetGitHubHeadSHA(&tag, head)
		run, err := p.Invoke(t.Context(), tag)
		if err != nil {
			t.Fatal(err)
		}
		await(t, p, run.ID, runs.Completed)
		g, err := wire.DecodeRepositoryGuidance(wire.Meta(run.Tag())[wire.MetaRepositoryGuidance])
		if err != nil {
			t.Fatal(err)
		}
		return g
	}

	firstDefault, nextDefault := strings.Repeat("a", 40), strings.Repeat("b", 40)
	firstHead, nextHead := strings.Repeat("c", 40), strings.Repeat("d", 40)
	seed(firstDefault, "First default.")
	original := ask("first", firstHead)
	seed(nextDefault, "Next default.")
	followup := ask("same-head", firstHead)
	refresh := ask("new-head", nextHead)
	if original.Pin.Ref != firstDefault || followup.Pin != original.Pin || refresh.Pin.Ref != nextDefault || fake.TreeReads().Trees != 2 {
		t.Fatalf("guidance refs = %s, %s, %s with %d tree reads", original.Pin.Ref, followup.Pin.Ref, refresh.Pin.Ref, fake.TreeReads().Trees)
	}
}
