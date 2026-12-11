package platform_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	github "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/signature"

	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/guardtest"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/webhooktest"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// guardedStage starts a primary sign-in platform on a guarded Anthropic
// declaration, as production runs: the built-in agents (the entry agent
// "humagen" included) on claude-sonnet-5-5, and the guard's scope taken
// from Platform.ModelEgressScope, as internal/app wires it. Its workspace
// has the projects site and docs.
func guardedStage(t *testing.T, f *fakes) (*platform.Platform, *guardtest.Models) {
	t.Helper()
	m := guardtest.Start(t)
	var host atomic.Pointer[platform.Platform]
	registry := platform.NewProtectedChat(m.Guard, m.Scope(func(ctx context.Context) egressscope.Scope { return host.Load().ModelEgressScope(ctx) }), slog.New(slog.DiscardHandler), nil)
	block, keys := m.Anthropic()
	registry.Declare("anthropic", "anthropic", block, keys)
	cfg := f.config()
	cfg.Workspace = t.TempDir()
	cfg.Log = slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn}))
	cfg.StopGrace = 2 * time.Second
	cfg.RequirePrimaryPerson = true
	cfg.ProtectedChat = registry
	cfg.DeclaredKinds = map[string]string{"anthropic": "anthropic"}
	cfg.TestBuiltinProvider, cfg.TestBuiltinModel = "anthropic", "claude-sonnet-5-5"
	p, err := platform.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	host.Store(p)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform stopped with %v", err)
		}
	})
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"site", "docs"} {
		if _, err := p.CreateProject(ctx, tenant, projects.Writer{By: "ada"}, platform.ProjectInput{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	return p, m
}

// homedClient is a GitHub client for acme homed in site, as an
// administrator sets one up in the console.
func homedClient(mutate func(*clients.Client)) platform.ClientInput {
	in := platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"}, DefaultAgent: platform.BuiltinEntry,
			Home:   &clients.Home{Project: "site"},
			GitHub: &clients.GitHubOptions{Login: "humagen[bot]"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	}
	if mutate != nil {
		mutate(&in.Client)
	}
	return in
}

// deliverGitHub posts a signed GitHub delivery to the platform.
func deliverGitHub(t *testing.T, p *platform.Platform, kind, delivery, body string) {
	t.Helper()
	mac := hmac.New(sha256.New, []byte("secret-gh"))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
	r.Header.Set(signature.HeaderGitHubSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("X-GitHub-Event", kind)
	r.Header.Set("X-GitHub-Delivery", webhooktest.GitHubDeliveryID(delivery))
	w := httptest.NewRecorder()
	p.IngressHandler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s answered %d", delivery, w.Code)
	}
}

// githubMention posts a signed "@humagen" comment on a pull request by a
// collaborator, and returns the id of the event it raises.
func githubMention(t *testing.T, p *platform.Platform, delivery string, number int, login, text string) string {
	t.Helper()
	quoted := strconv.Quote(text)
	body := `{"action":"created","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},` +
		`"sender":{"login":"` + login + `","type":"User","id":583231},"issue":{"number":` + strconv.Itoa(number) + `,"pull_request":{"url":"https://api.github.com/repos/acme/site/pulls/` + strconv.Itoa(number) + `"}},` +
		`"comment":{"id":` + strconv.Itoa(1000+number) + `,"body":` + quoted + `,"user":{"login":"` + login + `","id":583231},"author_association":"COLLABORATOR"}}`
	deliverGitHub(t, p, "issue_comment", delivery, body)
	return webhooktest.GitHubEventID(body)
}

// claimOf is a model attempt's context for a run, as its turn has it.
func claimOf(t *testing.T, run runs.Run) context.Context {
	return isolation.WithRun(t.Context(), isolation.NewRun(nil, isolation.Request{Tenant: run.Tenant, Run: run.ID}, nil))
}

// replaceGitHubClient replaces the client "gh" with in.
func replaceGitHubClient(t *testing.T, p *platform.Platform, in platform.ClientInput) {
	t.Helper()
	if _, err := p.UpdateClient(t.Context(), tenant, "gh", "test", in); err != nil {
		t.Fatal(err)
	}
}

// A pull request mention on a primary sign-in deployment starts a run that
// acts for nobody: GitHub logins map to no person there. Its model requests
// still carry the run's placement to the guard, the tenant and the project
// the client files in, while the client still holds the run: its asker may
// still ask, it is still homed there, and it is still enabled. Without a
// scope the chat transport withholds a request before the guard sees it,
// so the guard logs nothing.
func TestAGitHubMentionsFirstModelRequestCarriesItsProject(t *testing.T) {
	f := &fakes{}
	p, m := guardedStage(t, f)
	in := homedClient(nil)
	create(t, p, tenant, in)
	// The pull request as production saw it: a long description and ten
	// changed files whose patches get_context clips.
	pr := github.Context{}
	pr.Subject.Number, pr.Subject.Title, pr.Subject.State = 815, "Show agents and failures inside background tasks", "open"
	pr.Subject.Body = strings.Repeat("The console lists each background task with the agents it called and why a step failed. ", 40)[:3500]
	pr.Subject.Head.SHA, pr.Subject.Head.Ref = strings.Repeat("ab", 20), "feat/background-agents"
	pr.Subject.User.Login, pr.Subject.User.ID = "octocat", 583231
	for i := range 10 {
		pr.Files = append(pr.Files, github.ContextFile{Filename: "apps/console/src/task" + strconv.Itoa(i) + ".tsx", Status: "modified", Patch: "@@ -1,40 +1,60 @@\n" + strings.Repeat("+export const row = (task: Task) => task.agents.map((a) => a.name).join(\", \");\n", 40)})
	}
	if err := f.githubFor("token-gh").SeedContext(github.Ref{Owner: "acme", Repo: "site", Number: 815}, pr); err != nil {
		t.Fatal(err)
	}
	// The model reads the pull request before it answers, so the second
	// request carries the description and the clipped patches.
	m.Script(guardtest.ToolUse("toolu_1", platform.ToolGetContext, `{"request":"the pull request description and its patches"}`))
	run := await(t, p, runtime.RunID(tenant, githubMention(t, p, "mention-815", 815, "octocat", "@humagen review please")), runs.Completed)
	scopes, decisions, sent := m.Snapshot()
	t.Logf("run: agent=%s origin=%s project=%q thread=%q actor=%+v status=%s", run.Agent, run.Origin, run.Project, run.Thread, run.Actor, run.Status)
	t.Logf("scope function returned %v; guard decisions %+v; provider requests %v", scopes, decisions, sent)
	want := egressscope.Scope{Tenant: tenant, Project: "site"}
	if run.Actor.User != "" || len(decisions) < 2 {
		t.Fatalf("run for %q after %d model requests", run.Actor.User, len(decisions))
	}
	for i, d := range decisions {
		if d.Scope != want || !strings.HasSuffix(d.Destination, "/v1/messages") || d.Bytes != sent[i] {
			t.Fatalf("model request %d reached the guard as %+v and the provider with %d bytes", i, d, sent[i])
		}
	}
	ctx := claimOf(t, run)
	if got := p.ModelEgressScope(ctx); got != want {
		t.Fatalf("scope while the client holds the run = %+v", got)
	}
	for name, mutate := range map[string]func(*clients.Client){
		"the asker is no longer one of the client's askers": func(c *clients.Client) { c.GitHub.Askers = []string{"maintainer"} },
		"the client is homed in another project now":        func(c *clients.Client) { c.Home = &clients.Home{Project: "docs"} },
		"the client is homed at the root now":               func(c *clients.Client) { c.Home = nil },
		"the client is disabled":                            func(c *clients.Client) { c.Enabled = false },
	} {
		replaceGitHubClient(t, p, homedClient(mutate))
		if got := p.ModelEgressScope(ctx); got != (egressscope.Scope{}) {
			t.Fatalf("%s, and the run kept scope %+v", name, got)
		}
		replaceGitHubClient(t, p, in)
		if got := p.ModelEgressScope(ctx); got != want {
			t.Fatalf("after %s was undone, scope = %+v", name, got)
		}
	}
}

// An automation the client's owner configured runs whoever opened the
// issue, an outsider included: GitHub work runs on its own. Its run acts
// for nobody and reaches the guard under the client's home, where the
// guard still checks and redacts its text. Pausing the automation takes the
// scope away from the next attempt.
func TestAnOwnersAutomationOnAnOutsidersIssueReachesTheGuard(t *testing.T) {
	f := &fakes{}
	p, m := guardedStage(t, f)
	triage := clients.GitHubAutomation{Name: "triage", Repository: "acme/repo", Event: "issues", Action: "opened", Agent: platform.BuiltinEntry, Instructions: "Investigate this issue."}
	withTriage := func(paused bool) platform.ClientInput {
		return homedClient(func(c *clients.Client) {
			rule := triage
			rule.Paused = paused
			c.GitHub.Askers, c.GitHub.Automations = []string{"maintainer"}, []clients.GitHubAutomation{rule}
		})
	}
	create(t, p, tenant, withTriage(false))
	deliverGitHub(t, p, "issues", "d1", `{"action":"opened","installation":{"id":101},"repository":{"full_name":"acme/repo","name":"repo","owner":{"login":"acme"}},"sender":{"login":"stranger","type":"User","id":999},"issue":{"number":7,"title":"Outsider title","body":"Outsider body","user":{"login":"stranger","id":999},"author_association":"NONE"}}`)
	run := await(t, p, runtime.RunID(tenant, "automation/gh/"+webhooktest.GitHubDeliveryID("d1")+"/triage"), runs.Completed)
	_, decisions, _ := m.Snapshot()
	want := egressscope.Scope{Tenant: tenant, Project: "site"}
	if run.Actor.User != "" || run.Project != "site" || len(decisions) == 0 || decisions[0].Scope != want {
		t.Fatalf("automation run for %q in %q; guard decisions %+v, want %+v", run.Actor.User, run.Project, decisions, want)
	}
	ctx := claimOf(t, run)
	replaceGitHubClient(t, p, withTriage(true))
	if got := p.ModelEgressScope(ctx); got != (egressscope.Scope{}) {
		t.Fatalf("a paused automation's run kept scope %+v", got)
	}
	replaceGitHubClient(t, p, homedClient(func(c *clients.Client) { c.GitHub.Askers = []string{"maintainer"} }))
	if got := p.ModelEgressScope(ctx); got != (egressscope.Scope{}) {
		t.Fatalf("a removed automation's run kept scope %+v", got)
	}
}

// An automatic review the client's owner switched on reaches the guard
// under the client's home, and loses its scope once review is switched off.
func TestAnAutomaticReviewReachesTheGuardWhileReviewIsOn(t *testing.T) {
	f := &fakes{}
	p, m := guardedStage(t, f)
	reviewing := func(on bool) platform.ClientInput {
		return homedClient(func(c *clients.Client) { c.GitHub.AutoReview = &clients.AutoReview{Enabled: &on} })
	}
	create(t, p, tenant, reviewing(true))
	sha := strings.Repeat("c", 40)
	deliverGitHub(t, p, "pull_request", "d1", `{"action":"opened","number":7,"installation":{"id":101},"repository":{"full_name":"acme/repo","name":"repo","owner":{"login":"acme"}},"sender":{"login":"human","type":"User"},"pull_request":{"number":7,"state":"open","draft":false,"title":"Fix","user":{"login":"human"},"author_association":"MEMBER","head":{"sha":"`+sha+`"}}}`)
	run := awaitEnded(t, p, runtime.RunID(tenant, "autoreview/gh/acme%2Frepo/7/"+sha))
	_, decisions, _ := m.Snapshot()
	want := egressscope.Scope{Tenant: tenant, Project: "site"}
	if run.Actor.User != "" || len(decisions) == 0 || decisions[0].Scope != want {
		t.Fatalf("automatic review %s (%s) for %q; guard decisions %+v, want %+v", run.Status, run.Error, run.Actor.User, decisions, want)
	}
	ctx := claimOf(t, run)
	replaceGitHubClient(t, p, reviewing(false))
	if got := p.ModelEgressScope(ctx); got != (egressscope.Scope{}) {
		t.Fatalf("a review switched off kept scope %+v", got)
	}
}

// A console session is named by a small model in the background. That call
// is the session's: its tenant and project, while the person who started it
// is still active, never an empty scope the transport withholds.
func TestASessionTitleRequestCarriesTheSessionsProject(t *testing.T) {
	f := &fakes{}
	p, m := guardedStage(t, f)
	owner, err := p.People.SignIn(t.Context(), tenant, "https://primary.example", "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: owner}, platform.ProjectInput{Name: "launch"}); err != nil {
		t.Fatal(err)
	}
	who := auth.Principal{Tenant: tenant, Subject: owner, Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	view, err := p.StartSession(t.Context(), who, platform.SessionInput{Project: "launch", Text: "Plan the launch checklist for the new billing page"})
	if err != nil {
		t.Fatal(err)
	}
	titled := func() (guardtest.Decision, bool) {
		_, decisions, _ := m.Snapshot()
		for _, d := range decisions {
			if d.Model == "claude-haiku-5-5" {
				return d, true
			}
		}
		return guardtest.Decision{}, false
	}
	deadline := time.Now().Add(20 * time.Second)
	for _, ok := titled(); !ok && time.Now().Before(deadline); _, ok = titled() {
		time.Sleep(20 * time.Millisecond)
	}
	scopes, decisions, sent := m.Snapshot()
	t.Logf("session %s; scope function returned %v; guard decisions %+v; provider requests %v", view.ID, scopes, decisions, sent)
	d, ok := titled()
	if !ok {
		t.Fatal("the title request never reached the guard")
	}
	if want := (egressscope.Scope{Tenant: tenant, Project: "launch"}); d.Scope != want {
		t.Fatalf("the title request reached the guard as %+v, want %+v", d.Scope, want)
	}
}
