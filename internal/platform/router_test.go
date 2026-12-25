package platform_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/usage"
)

// routed is a platform whose deployment declares the stub as the provider
// "small", with no program router, so the workspace's router setting alone
// decides who asks.
func routed(t *testing.T, stub *platform.RouterStub) *platform.Platform {
	t.Helper()
	return startWith(t, platform.Config{
		Router: func(string) join.Asker { return nil },
		Ext:    platform.Extensions{Providers: map[string]native.ProviderFunc{"small": stub.Func()}},
	})
}

// routeOn turns the workspace's router on, on the stub.
func routeOn(t *testing.T, p *platform.Platform) {
	t.Helper()
	s := p.Settings(tenant)
	s.Router = platform.Router{Enabled: true, Provider: "small", Model: "tiny-1"}
	if err := p.SetSettings(t.Context(), tenant, s); err != nil {
		t.Fatal(err)
	}
}

// routerEntries are the usage ledger's lines for router calls.
func routerEntries(t *testing.T, p *platform.Platform) []usage.Entry {
	t.Helper()
	all, err := p.Usage.Entries(tenant)
	if err != nil {
		t.Fatal(err)
	}
	var out []usage.Entry
	for _, e := range all {
		if strings.HasPrefix(e.Key, "router:") {
			out = append(out, e)
		}
	}
	return out
}

// With the router on, a message that names no agent where the default is
// "*" asks the agents search found, and the one that says yes answers, saying
// why. Off, which is the default, nothing is asked and search picks. Every
// question is one bounded, low-effort call counted in the usage ledger.
func TestTheWorkspaceRouterAsksAndAYesJoins(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(agent, _ string) bool { return agent == "ops" }}
	p := routed(t, stub)
	specialists(t, p)
	if r := p.Settings(tenant).Router; r.Enabled {
		t.Fatalf("a new workspace's router is %+v, want off", r)
	}

	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "Why did the deploy fail last night?"})
	if err != nil {
		t.Fatal(err)
	}
	if r := sessionRun(t, v); stub.Calls() != 0 || !strings.HasPrefix(r.Picked, "Picked by search") {
		t.Fatalf("with the router off: %d questions, picked %q; want none, and search's pick", stub.Calls(), r.Picked)
	}

	routeOn(t, p)
	v, err = p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "Why did the deploy fail last night?"})
	if err != nil {
		t.Fatal(err)
	}
	if r := sessionRun(t, v); v.Agent != "ops" || r.Picked != "Joined on its own: It fits what ops is for." {
		t.Fatalf("with the router on, answered by %q, picked %q", v.Agent, r.Picked)
	}
	asked := stub.Calls()
	if asked == 0 || asked > join.Shortlist {
		t.Fatalf("the router was asked %d times, want 1 to %d", asked, join.Shortlist)
	}
	for _, s := range stub.Specs() {
		if s.Provider != "small" || s.Model != "tiny-1" || len(s.Tools) != 0 {
			t.Fatalf("the router's model was built as %+v", s)
		}
	}
	entries := routerEntries(t, p)
	if len(entries) != asked {
		t.Fatalf("%d router calls on record, want %d", len(entries), asked)
	}
	for _, e := range entries {
		if e.Kind != usage.Spent || e.Spend == nil || e.Spend.ModelCalls != 1 || e.Spend.Tokens != 60 || e.Agent == "" {
			t.Fatalf("a router call is on record as %+v", e)
		}
	}
	used, err := p.Usage.Usage(tenant, policy.Scope{Kind: policy.Tenant}, time.Now().Add(-time.Hour))
	if err != nil || used.Tokens < int64(60*asked) {
		t.Fatalf("the workspace's tokens are %d, want at least the router's %d, %v", used.Tokens, 60*asked, err)
	}

	// The preview asks the same router.
	ds, err := p.Route(t.Context(), tenant, "~", "why did the deploy fail")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Agent == "ops" && !d.Join {
			t.Fatalf("the preview says ops stays out: %+v", d)
		}
	}
}

// A workspace at its token limit asks the router nothing: every agent stays
// out, saying why, and nothing more is spent.
func TestTheRouterAsksNothingAtALimit(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(string, string) bool { return true }}
	p := routed(t, stub)
	specialists(t, p)
	routeOn(t, p)
	if _, err := p.Policies.Put(tenant, policy.Policy{Scope: policy.Scope{Kind: policy.Tenant}, Period: policy.Day, MaxTokens: 1, Action: policy.Block}, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	// The first question finds room; it spends past the limit.
	if _, err := p.Route(t.Context(), tenant, "~", "why did the deploy fail"); err != nil {
		t.Fatal(err)
	}
	spent := stub.Calls()
	ds, err := p.Route(t.Context(), tenant, "~", "why did the deploy fail")
	if err != nil {
		t.Fatal(err)
	}
	if stub.Calls() != spent {
		t.Fatalf("the router was asked %d more times at the limit", stub.Calls()-spent)
	}
	for _, d := range ds {
		if d.Join {
			t.Fatalf("%s joined at the limit: %+v", d.Agent, d)
		}
		if d.Agent == "ops" && !strings.Contains(d.Reason, "limit") {
			t.Fatalf("ops stayed out for %q, want the limit named", d.Reason)
		}
	}
}

// A reply in a listened Slack thread that mentions nobody is answered when
// the router says it calls for the thread's agent, and kept with no answer
// when it says not.
func TestTheRouterAnswersAListenedReply(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(_, message string) bool { return !strings.Contains(message, "thanks") }}
	p, machine := slackRoomOn(t, routed(t, stub), nil)
	routeOn(t, p)
	const root = "1700000000.000100"
	say := func(ts, text string, listen bool) platform.Posted {
		t.Helper()
		in := fromSlack("C01RENEW", root, ts, text)
		in.Listen = listen
		got, err := p.StartThread(t.Context(), machine, in)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range got.Runs {
			settle(t, p, r.ID)
		}
		return got
	}
	first := say("", "<@UAPP> @lead what changed in the renewal?", false)
	awaitListener(t, p, first.Thread.ID, "ana")

	if got := say("1700000000.000200", "and the terms?", true); len(got.Runs) != 1 || got.Runs[0].Agent != "lead" {
		t.Fatalf("a listened reply the router took started %+v", got.Runs)
	}
	if got := say("1700000000.000300", "thanks, that is all", true); len(got.Runs) != 0 {
		t.Fatalf("a listened reply the router passed on started %+v", got.Runs)
	}
}

// The router is off by default, and on only on a provider that is set up,
// with a model, changed only by someone who may manage the workspace's model
// providers. A settings write that leaves it unchanged needs nothing more.
func TestTheRouterSettingFailsClosed(t *testing.T) {
	p := routed(t, &platform.RouterStub{})
	s := p.Settings(tenant)
	for name, r := range map[string]platform.Router{
		"no model":          {Enabled: true, Provider: "small"},
		"no provider":       {Enabled: true, Model: "tiny-1"},
		"a policy":          {Enabled: true, Provider: platform.PolicyProvider, Model: "default"},
		"an unknown one":    {Enabled: true, Provider: "nowhere", Model: "tiny-1"},
		"a name over lines": {Provider: "small", Model: "tiny\n1"},
	} {
		s.Router = r
		if err := p.SetSettings(t.Context(), tenant, s); !errors.Is(err, platform.ErrSettings) {
			t.Errorf("%s: saved with %v", name, err)
		}
	}
	// Off, what it names is kept for when it is turned on.
	s.Router = platform.Router{Provider: " small ", Model: "tiny-1"}
	if err := p.SetSettings(t.Context(), tenant, s); err != nil {
		t.Fatal(err)
	}
	if r := p.Settings(tenant).Router; r != (platform.Router{Provider: "small", Model: "tiny-1"}) {
		t.Fatalf("kept %+v", r)
	}

	// A person's settings write never changes the router: it has a route
	// of its own (PUT /api/settings/router, clients:write).
	s = p.Settings(tenant)
	s.HistoryLimit = 9000
	s.Router = platform.Router{Enabled: true, Provider: "small", Model: "tiny-1"}
	if err := p.SetSettingsBy(t.Context(), admin, s); err != nil {
		t.Fatal(err)
	}
	if got := p.Settings(tenant); got.HistoryLimit != 9000 || got.Router != (platform.Router{Provider: "small", Model: "tiny-1"}) {
		t.Fatalf("a settings write left history %d and router %+v", got.HistoryLimit, got.Router)
	}
	r, err := p.SetRouter(tenant, platform.Router{Enabled: true, Provider: "small", Model: " tiny-2 "})
	if err != nil || r != (platform.Router{Enabled: true, Provider: "small", Model: "tiny-2"}) || p.Settings(tenant).Router != r {
		t.Fatalf("set router = %+v, %v", r, err)
	}
	if _, err := p.SetRouter(tenant, platform.Router{Enabled: true, Provider: "nowhere", Model: "m"}); !errors.Is(err, platform.ErrSettings) {
		t.Fatalf("a router on an unknown provider = %v", err)
	}
}

// The router's questions are held to spend and token limits only: a limit
// on runs started or in flight says nothing about a short call that starts
// no run, so it does not turn routing or the follow-up classifier off.
func TestTheRouterKeepsAskingAtARunLimit(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(string, string) bool { return true }}
	p := routed(t, stub)
	specialists(t, p)
	routeOn(t, p)
	if _, err := p.Policies.Put(tenant, policy.Policy{Scope: policy.Scope{Kind: policy.Tenant}, Period: policy.Day, MaxRuns: 1, MaxConcurrent: 1, Action: policy.Block}, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	// One run fills both limits.
	if _, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "@drafter draft the memo"}); err != nil {
		t.Fatal(err)
	}
	before := stub.Calls()
	if _, err := p.Route(t.Context(), tenant, "~", "why did the deploy fail"); err != nil {
		t.Fatal(err)
	}
	if stub.Calls() == before {
		t.Fatal("a run limit stopped the router asking")
	}
}

// A listened reply its poster may no longer post is refused before the
// router is asked, so it spends nothing.
func TestARefusedListenedReplyAsksNothing(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(string, string) bool { return true }}
	p, machine := slackRoomOn(t, routed(t, stub), nil)
	routeOn(t, p)
	const root = "1700000000.000100"
	first, err := p.StartThread(t.Context(), machine, fromSlack("C01RENEW", root, "", "<@UAPP> @lead what changed in the renewal?"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range first.Runs {
		settle(t, p, r.ID)
	}
	awaitListener(t, p, first.Thread.ID, "ana")
	// Field and its sub-projects narrow to viewers, sub-projects first.
	for _, name := range []string{"Initech", "Field"} {
		pr, _ := p.Projects.Tree(tenant).Get(name)
		if _, err := p.Projects.Update(tenant, name, pr.Version, ada, time.Now(), func(pr *projects.Project) error {
			pr.Members = []projects.Entry{{Who: projects.Everyone, Role: projects.Viewer}, {Who: "ada", Role: projects.Owner}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	before := stub.Calls()
	in := fromSlack("C01RENEW", root, "1700000000.000200", "and the terms?")
	in.Listen = true
	if _, err := p.StartThread(t.Context(), machine, in); err == nil {
		t.Fatal("a viewer's listened reply was taken")
	}
	if stub.Calls() != before {
		t.Fatalf("a refused reply asked the router %d times", stub.Calls()-before)
	}
}
