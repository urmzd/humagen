package platform_test

import (
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// A Slack thread set to only when named asks the router nothing about a
// reply that mentions nobody, in a root session and in a thread alike; set
// back to its agent, the same reply is asked about.
func TestOnlyWhenNamedAsksTheRouterNothingAboutAHeardReply(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(string, string) bool { return true }}
	p, machine := slackRoomOn(t, routed(t, stub), nil)
	routeOn(t, p)

	// A root session.
	const root = "1700000000.000100"
	first, _, err := p.StartSurfaceSession(t.Context(), machine, withAudience(slackSession("C01RENEW", root, "", "<@UAPP> @lead what changed in the renewal?"), platform.ChannelPublic))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range first.Messages {
		if m.Run != nil {
			settle(t, p, m.Run.ID)
		}
	}
	awaitListener(t, p, first.ID, "ana")
	if _, err := p.SetWhoAnswers(admin, first.ID, threads.AnswersNamed); err != nil {
		t.Fatal(err)
	}
	before := stub.Calls()
	heard := withAudience(slackSession("C01RENEW", root, "1700000000.000200", "and the terms?"), platform.ChannelPublic)
	heard.Listen = true
	v, _, err := p.StartSurfaceSession(t.Context(), machine, heard)
	if err != nil {
		t.Fatal(err)
	}
	if stub.Calls() != before || v.Posted == nil || len(v.Posted.Runs) != 0 {
		t.Fatalf("only when named: the router was asked %d times, posted %+v", stub.Calls()-before, v.Posted)
	}
	if _, err := p.SetWhoAnswers(admin, first.ID, threads.AnswersAgent); err != nil {
		t.Fatal(err)
	}
	heard.Surface.Message = "1700000000.000300"
	if _, _, err := p.StartSurfaceSession(t.Context(), machine, heard); err != nil {
		t.Fatal(err)
	}
	if stub.Calls() == before {
		t.Fatal("back to its agent, the heard reply was not asked about")
	}

	// A thread, which only the store sets.
	const other = "1700000000.000900"
	th, err := p.StartThread(t.Context(), machine, fromSlack("C01RENEW", other, "", "<@UAPP> @lead plan the renewal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range th.Runs {
		settle(t, p, r.ID)
	}
	awaitListener(t, p, th.Thread.ID, "ana")
	if _, _, err := p.Threads.SetWhoAnswers(tenant, th.Thread.ID, threads.AnswersNamed, threads.Message{By: "ana"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	before = stub.Calls()
	in := fromSlack("C01RENEW", other, "1700000000.001000", "and the dates?")
	in.Listen = true
	got, err := p.StartThread(t.Context(), machine, in)
	if err != nil {
		t.Fatal(err)
	}
	if stub.Calls() != before || len(got.Runs) != 0 {
		t.Fatalf("only when named in a thread: the router was asked %d times, runs %+v", stub.Calls()-before, got.Runs)
	}
}

// Where the agents decide: with the router off, search picks and the poster
// is told; on, the router is asked within search's shortlist and the agent
// that takes it answers; with no match, the session's agent answers.
func TestAgentsDecideWithAndWithoutTheRouter(t *testing.T) {
	stub := &platform.RouterStub{Joins: func(agent, _ string) bool { return agent == "ops" }}
	p := routed(t, stub)
	specialists(t, p)
	root, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "drafter", Text: "Draft the memo."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	if _, err := p.SetWhoAnswers(admin, root.ID, threads.AnswersDecide); err != nil {
		t.Fatal(err)
	}

	got := postedIn(t, p, root.ID, "Why did the deploy fail last night?", false)
	if got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "ops" || stub.Calls() != 0 || !strings.Contains(got.Reason, "search picked @ops") {
		t.Fatalf("router off: %+v, %d questions", got, stub.Calls())
	}

	routeOn(t, p)
	got = postedIn(t, p, root.ID, "Why did the deploy fail again?", false)
	if got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "ops" || !strings.HasPrefix(got.Runs[0].Picked, "Joined on its own") {
		t.Fatalf("router on: %+v", got)
	}
	if n := stub.Calls(); n < 1 || n > join.Shortlist {
		t.Fatalf("the router was asked %d times, want 1 to %d", n, join.Shortlist)
	}

	got = postedIn(t, p, root.ID, "zzz qqq", false)
	if got.Rule != threads.RuleOpen || len(got.Runs) != 1 || got.Runs[0].Agent != "drafter" || !strings.Contains(got.Reason, "No agent took it") {
		t.Fatalf("no match: %+v", got)
	}
}
