package platform_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// A person's console turn to an agent that is not a GitHub session's owner
// is a conversation of its own, as it always was: a later GitHub run of
// that agent in the session does not continue it.
func TestAConsoleTurnToAnotherAgentDoesNotReachAGitHubRun(t *testing.T) {
	f := &fakes{}
	c := &cast{says: map[string][][]sdktypes.Delta{"docs": {say("Docs here.")}, "ops": {say("Ops here."), say("Ops again.")}}, continues: true}
	cfg := f.config()
	cfg.Policy = operators(t, "ana", "mona")
	cfg.Log = slog.New(slog.DiscardHandler)
	p := stage(t, c, cfg)
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	if _, err := p.CreateProject(t.Context(), tenant, ada, platform.ProjectInput{Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}}, DefaultAgent: "docs", Agents: []string{"ops"},
			GitHub: &clients.GitHubOptions{Login: "humagen[bot]", People: map[string]string{"octocat": "ana", "monalisa": "mona"}},
			Home:   &clients.Home{Project: "Launch"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	r := &raiser{tags: make(chan event.Envelope)}
	if err := p.SeatPeer(tenant, "gh", r); err != nil {
		t.Fatal(err)
	}
	pull := "github://acme/handbook/pull/12"
	first := mentionAt("gh-1", "docs", pull+"?head_sha="+strings.Repeat("a", 40), "octocat")
	r.raise(t, first)
	_, th := filedRun(t, p, r, first)
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	posted, err := p.PostMessage(t.Context(), ana, th.ID, platform.MessageInput{Text: "@ops my note CONSOLEMARKER"})
	if err != nil || len(posted.Runs) == 0 {
		t.Fatalf("ana's console message: %+v, %v", posted.Runs, err)
	}
	console := await(t, p, posted.Runs[0].ID, runs.Completed)
	if console.Origin == runs.OriginGitHub || console.Agent != "ops" {
		t.Fatalf("the console turn is %s's from %s", console.Agent, console.Origin)
	}
	n := len(c.requests("ops"))
	later := mentionAt("gh-3", "ops", pull+"?head_sha="+strings.Repeat("b", 40), "monalisa")
	r.raise(t, later)
	run := await(t, p, runIDOf(later), runs.Completed)
	if run.Thread != th.ID {
		t.Fatalf("the later mention is in %q, want the session %s", run.Thread, th.ID)
	}
	for _, s := range c.requests("ops")[n:] {
		if strings.Contains(s, "CONSOLEMARKER") {
			t.Fatal("a GitHub run of ops continues ana's console turn to it")
		}
	}
}

// The backfill files past runs only in a place's session from before
// sessions were keyed by project: a place whose surface finds a session a
// mention opened since (keyed by its project) leaves its past runs as they
// are, and the backfill goes on.
func TestTheBackfillLeavesAPlaceWhoseSessionIsKeyedByItsProject(t *testing.T) {
	ctx := t.Context()
	st := state.NewMemory()
	p, r, _ := githubRoomWith(t, platform.Backends{State: st}, func(in *platform.ClientInput) {
		in.GitHub.People = map[string]string{"octocat": "ana"}
		in.Home = &clients.Home{Project: "Launch"}
	}, func(cfg *platform.Config) { cfg.Policy = operators(t, "ana") })
	pull := "github://acme/handbook/pull/12"
	head := pull + "?head_sha=" + strings.Repeat("a", 40)
	past := pastGitHubRun(t, p, "gh-past-12", "docs", head, "octocat", 12, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC), false)
	mention := mentionAt("gh-now-12", "docs", pull+"?head_sha="+strings.Repeat("b", 40), "octocat")
	r.raise(t, mention)
	now := await(t, p, runIDOf(mention), runs.Completed)
	keyed, err := p.Threads.Get(tenant, now.Thread)
	if err != nil || keyed.Session == nil || keyed.Session.Label != "home:github-acme-handbook" {
		t.Fatalf("the mention's session = %+v, %v", keyed, err)
	}
	applied, err := p.BackfillSessions(ctx, tenant, true)
	if err != nil {
		t.Fatalf("the backfill stopped: %v", err)
	}
	if again, err := p.Runs.Get(tenant, past.ID); err != nil || again.Thread != past.ID {
		t.Fatalf("the past run was filed in %q, %v", again.Thread, err)
	}
	left := false
	for _, l := range applied.Lines {
		left = left || l.Kind == platform.BackfillRunLeft && l.Subject == past.ID && strings.Contains(l.Detail, "keyed by its project")
	}
	if !left {
		t.Fatalf("the backfill did not say why it left the past run: %+v", applied.Lines)
	}
}
