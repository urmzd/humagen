package platform_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// posted posts text in a session as who, and waits for whatever it started
// to end, so the next message is no follow-up.
func postedIn(t *testing.T, p *platform.Platform, id, text string, postOnly bool) platform.Posted {
	t.Helper()
	got, err := p.PostMessage(t.Context(), admin, id, platform.MessageInput{Text: text, PostOnly: postOnly})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Runs {
		await(t, p, r.ID, runs.Completed)
	}
	return got
}

// Who answers a session's untagged messages is the session's to choose: its
// agent, the agents, or only an agent a message names; a tag always wins.
func TestWhoAnswersASessionsUntaggedMessages(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	if root.WhoAnswers.Mode != threads.AnswersAgent || root.WhoAnswers.Chosen || !root.WhoAnswers.Router {
		t.Fatalf("a one-to-one session's default = %+v", root.WhoAnswers)
	}
	if got := postedIn(t, p, root.ID, "what next", false); got.Rule != threads.RuleRouted || len(got.Runs) != 1 || got.Runs[0].Agent != "lead" {
		t.Fatalf("its agent answers: %+v", got)
	}
	if got := postedIn(t, p, root.ID, "just a note", true); got.Rule != threads.RulePostOnly || len(got.Runs) != 0 {
		t.Fatalf("posted only: %+v", got)
	}

	th, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersNamed)
	if err != nil || th.WhoAnswers != threads.AnswersNamed {
		t.Fatalf("SetWhoAnswers = %+v, %v", th, err)
	}
	if got := postedIn(t, p, root.ID, "talking among ourselves", false); got.Rule != threads.RuleNamed || len(got.Runs) != 0 || got.Reason == "" {
		t.Fatalf("only when named, untagged: %+v", got)
	}
	if got := postedIn(t, p, root.ID, "@helper look at this", false); got.Rule != threads.RuleTagged || len(got.Runs) != 1 || got.Runs[0].Agent != "helper" {
		t.Fatalf("only when named, a tag: %+v", got)
	}
	if got := postedIn(t, p, root.ID, "@lead and you", false); len(got.Runs) != 1 || got.Runs[0].Agent != "lead" {
		t.Fatalf("only when named, the session's own agent tagged: %+v", got)
	}

	if _, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersDecide); err != nil {
		t.Fatal(err)
	}
	// The router (join.Words in tests) asks the agents: helper takes "help".
	if got := postedIn(t, p, root.ID, "help with the field report", false); got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "helper" {
		t.Fatalf("agents decide: %+v", got)
	}
	// None takes it: the session's agent answers, and the poster is told.
	if got := postedIn(t, p, root.ID, "zzz qqq", false); got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "lead" || !strings.Contains(got.Reason, "No agent took it") {
		t.Fatalf("agents decide, none takes it: %+v", got)
	}

	if _, err := p.SetWhoAnswers(admin, root.ID, "everyone"); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("an unknown mode = %v", err)
	}
	if _, err := p.SetWhoAnswers(viewer, root.ID, threads.AnswersAgent); err == nil {
		t.Fatal("someone who cannot post changed who answers")
	}
	view, err := p.ReadSession(ctx, admin, root.ID, "", "", false)
	if err != nil || view.WhoAnswers.Mode != threads.AnswersDecide || !view.WhoAnswers.Chosen {
		t.Fatalf("the view says = %+v, %v", view.WhoAnswers, err)
	}
}

// A session with two people answers only when an agent is named, until
// someone chooses otherwise.
func TestASessionWithTwoPeopleAnswersOnlyWhenNamed(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	if _, err := p.Threads.Join(tenant, root.ID, []threads.Participant{{Kind: threads.Person, Name: "grace"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	view, err := p.ReadSession(ctx, admin, root.ID, "", "", false)
	if err != nil || view.WhoAnswers.Mode != threads.AnswersNamed || view.WhoAnswers.Chosen {
		t.Fatalf("two people's default = %+v, %v", view.WhoAnswers, err)
	}
	if got := postedIn(t, p, root.ID, "grace, have a look", false); got.Rule != threads.RuleNamed || len(got.Runs) != 0 {
		t.Fatalf("people talk freely: %+v", got)
	}
	if _, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersAgent); err != nil {
		t.Fatal(err)
	}
	if got := postedIn(t, p, root.ID, "and now the agent", false); len(got.Runs) != 1 || got.Runs[0].Agent != "lead" {
		t.Fatalf("chosen back to the agent: %+v", got)
	}
}

// Where no router asks the agents, they decide by search, and the poster is
// told so.
func TestAgentsDecideBySearchWithoutARouter(t *testing.T) {
	p := startWith(t, platform.Config{Router: func(string) join.Asker { return nil }})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	th, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersDecide)
	if err != nil {
		t.Fatal(err)
	}
	if w := p.WhoAnswersIn(tenant, th); w.Router {
		t.Fatalf("no router, yet %+v", w)
	}
	got := postedIn(t, p, root.ID, "help please", false)
	if got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "helper" || !strings.Contains(got.Reason, "search picked @helper") {
		t.Fatalf("decided by search: %+v", got)
	}
}

// A session is handed to another agent from then on: the handoff is in its
// transcript, past turns keep their agent, the new agent is sent the room,
// and only whoever may change the session hands it off.
func TestASessionIsHandedToAnotherAgent(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin the inspection"})
	if err != nil {
		t.Fatal(err)
	}
	first := sessionRun(t, root)
	await(t, p, first.ID, runs.Completed)

	for _, bad := range []string{"", "lead", "*", "nobody-here"} {
		if _, err := p.HandOff(ctx, admin, root.ID, bad); !errors.Is(err, threads.ErrInvalid) && !errors.Is(err, projects.ErrInvalid) {
			t.Fatalf("handing off to %q = %v", bad, err)
		}
	}
	if _, err := p.Threads.Join(tenant, root.ID, []threads.Participant{{Kind: threads.Person, Name: grace.Subject}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.HandOff(ctx, grace, root.ID, "helper"); !errors.Is(err, projects.ErrForbidden) {
		t.Fatalf("handed off by someone who did not start it = %v", err)
	}

	view, err := p.HandOff(ctx, admin, root.ID, "@helper")
	if err != nil {
		t.Fatal(err)
	}
	if view.Agent != "helper" || view.Thread.Session.Agent != "lead" || view.Thread.Handoffs != 1 {
		t.Fatalf("handed off: agent %q, thread %+v", view.Agent, view.Thread)
	}
	var handoff *threads.Message
	for _, m := range view.Messages {
		if m.Message != nil && m.Message.Handoff != nil {
			handoff = m.Message
		}
	}
	if handoff == nil || handoff.Handoff.From != "lead" || handoff.Handoff.To != "helper" || handoff.By != admin.Subject {
		t.Fatalf("the transcript's handoff = %+v", handoff)
	}

	// Two people are in it now, so it answers only when named until someone
	// chooses its agent: then the new agent answers, sent the conversation.
	if got := postedIn(t, p, root.ID, "between us", false); got.Rule != threads.RuleNamed {
		t.Fatalf("two people after the handoff: %+v", got)
	}
	if _, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersAgent); err != nil {
		t.Fatal(err)
	}
	got := postedIn(t, p, root.ID, "carry on", false)
	if len(got.Runs) != 1 || got.Runs[0].Agent != "helper" {
		t.Fatalf("after the handoff: %+v", got)
	}
	answer, err := p.Runs.Get(tenant, got.Runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if bound, err := p.Sessions.Runs(ctx, tenant, root.ID, 50); err != nil || slicesContain(bound, answer.ID) {
		t.Fatalf("the new agent's run took the first agent's transcript: %v, %v", bound, err)
	}
	past, err := p.Runs.Get(tenant, first.ID)
	if err != nil || past.Agent != "lead" {
		t.Fatalf("a past turn changed agent: %+v, %v", past, err)
	}
	if _, err := p.Threads.Update(tenant, root.ID, view.Thread.Version, time.Now(), func(th *threads.Thread) error {
		th.Default, th.Agents = "lead", []string{"lead"}
		return nil
	}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("a session's agent changed without a handoff = %v", err)
	}
}

func slicesContain(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
