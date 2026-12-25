package platform

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// newCoordinatorBench is a followupBench whose thread is a session the
// coordinator answers, that Ana started and Bo was added to.
func newCoordinatorBench(t *testing.T, model string) *followupBench {
	t.Helper()
	b := newFollowupBenchWith(t, Config{
		Router:             func(string) join.Asker { return followupModel(model) },
		PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline",
	})
	if err := b.p.EnsureBuiltins(b.ctx, b.tenantID); err != nil {
		t.Fatal(err)
	}
	v, err := b.p.StartSession(b.ctx, b.ana, SessionInput{Project: "Field", Text: "build the report"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := b.p.Threads.Get(b.tenantID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.p.SetParticipants(b.ctx, b.ana, v.ID, ParticipantsUpdate{Version: th.Version, Add: []threads.Participant{{Kind: threads.Person, Name: "bo"}}}); err != nil {
		t.Fatal(err)
	}
	b.thread = v.ID
	rr := b.turns(t)
	if len(rr) != 1 || rr[0].Agent != BuiltinEntry || rr[0].Status.Terminal() {
		t.Fatalf("the coordinator's session started %+v", rr)
	}
	b.first = rr[0]
	return b
}

// Where the coordinator answers, somebody else's message starts beside the
// work going on, whatever a model would make of its words: it neither waits
// for that work nor stops it.
func TestTheCoordinatorAnswersPeopleSideBySide(t *testing.T) {
	for _, model := range []string{join.FollowupQueue, join.FollowupReplace, join.FollowupStop} {
		t.Run(model, func(t *testing.T) {
			b := newCoordinatorBench(t, model)
			posted := b.post(t, b.bo, "actually forget the report, what is on my plate?")
			if posted.Message.Followup != nil || len(posted.Runs) != 1 || posted.Runs[0].Agent != BuiltinEntry {
				t.Fatalf("posted = %+v", posted)
			}
			if stops := b.stopped(); len(stops) != 0 {
				t.Fatalf("Bo's words stopped Ana's work: %+v", stops)
			}
			if r, _ := b.p.Runs.Get(b.tenantID, b.first.ID); r.Status.Terminal() || r.Stopping {
				t.Fatalf("Ana's run is %+v", r)
			}
		})
	}
}

// A person's own message still follows up their own work, and one person's
// queue holds nobody else's.
func TestEachPersonsMessagesKeepTheirOwnOrder(t *testing.T) {
	b := newCoordinatorBench(t, join.FollowupQueue)
	anaNext := b.post(t, b.ana, "and add the appendix")
	if f := anaNext.Message.Followup; f == nil || !slices.Equal(f.Waiting, []string{b.first.ID}) {
		t.Fatalf("Ana's follow-up = %+v", f)
	}
	bo := b.post(t, b.bo, "what is on my plate?")
	if len(bo.Runs) != 1 {
		t.Fatalf("Bo's message = %+v", bo)
	}
	boNext := b.post(t, b.bo, "and tomorrow?")
	if f := boNext.Message.Followup; f == nil || !slices.Equal(f.Waiting, []string{bo.Runs[0].ID}) {
		t.Fatalf("Bo's follow-up = %+v", f)
	}
	// Bo's run ends first: his next starts though Ana's earlier one waits.
	b.end(t, bo.Runs[0].ID)
	if rr := b.turns(t); len(rr) != 3 || rr[2].Message != boNext.Message.ID {
		t.Fatalf("after Bo's run ended = %+v", rr)
	}
	if b.message(t, anaNext.Message.ID).Followup.Handled {
		t.Fatal("Ana's queued message started while her run works")
	}
	// Ana's starts as hers ends, though Bo's is still at work.
	b.end(t, b.first.ID)
	if rr := b.turns(t); len(rr) != 4 || !slices.ContainsFunc(rr, func(r runs.Run) bool { return r.Message == anaNext.Message.ID }) {
		t.Fatalf("after Ana's run ended = %+v", rr)
	}
}

// A verb written first still acts on someone else's work, when its poster
// has none of their own there to act on.
func TestAVerbStillStopsSomebodyElsesWork(t *testing.T) {
	b := newCoordinatorBench(t, join.FollowupQueue)
	if posted := b.post(t, b.bo, "stop: wrong quarter"); posted.Message.Followup == nil || len(posted.Runs) != 0 {
		t.Fatalf("posted = %+v", posted)
	}
	if stops := b.stopped(); len(stops) != 1 || stops[0].RunID != b.first.ID || stops[0].By != "bo" {
		t.Fatalf("stops = %+v", stops)
	}

	b = newCoordinatorBench(t, join.FollowupQueue)
	own := b.post(t, b.bo, "what is on my plate?").Runs[0]
	b.post(t, b.bo, "stop: never mind")
	if stops := b.stopped(); len(stops) != 1 || stops[0].RunID != own.ID {
		t.Fatalf("Bo's stop with work of his own = %+v", stops)
	}
}

// A turn beside others is told of them: who asked, what, and how it stands,
// but never of itself, of what ended, or of an agent its reader may not see.
func TestTheCoordinatorIsToldOfItsOtherWork(t *testing.T) {
	b := newCoordinatorBench(t, join.FollowupQueue)
	th, _ := b.p.Threads.Get(b.tenantID, b.thread)
	first := b.message(t, b.first.Message)
	all := func(string) bool { return true }
	if note := b.p.besideNote(b.ctx, b.tenantID, th, first, BuiltinEntry, all); note != "" {
		t.Fatalf("alone, it was told %q", note)
	}
	bo := b.post(t, b.bo, "what is on\nmy plate?")
	if note := b.p.besideNote(b.ctx, b.tenantID, th, bo.Message, BuiltinEntry, all); !strings.Contains(note, `- for Ana: "build the report", working`) || strings.Contains(note, "my plate") {
		t.Fatalf("Bo's turn was told %q", note)
	}
	if note := b.p.besideNote(b.ctx, b.tenantID, th, first, BuiltinEntry, all); !strings.Contains(note, `- for Bo: "what is on my plate?", working`) {
		t.Fatalf("Ana's turn was told %q", note)
	}
	if note := b.p.besideNote(b.ctx, b.tenantID, th, bo.Message, "helper", all); note != "" {
		t.Fatalf("another agent was told %q", note)
	}
	b.end(t, b.first.ID)
	if note := b.p.besideNote(b.ctx, b.tenantID, th, bo.Message, BuiltinEntry, all); note != "" {
		t.Fatalf("told of work that ended: %q", note)
	}
}

// The list is bounded, and says how many it left out. A long ask is cut.
func TestTheListOfOtherWorkIsBounded(t *testing.T) {
	b := newCoordinatorBench(t, join.FollowupQueue)
	names, people := []string{"ana", "bo"}, []threads.Participant(nil)
	for i := range maxBeside + 1 {
		name := fmt.Sprintf("p%d", i)
		names, people = append(names, name), append(people, threads.Participant{Kind: threads.Person, Name: name})
	}
	b.members(t, names...)
	for _, name := range names[2:] {
		b.p.SeePerson(auth.Principal{Tenant: b.tenantID, Subject: name, Name: name, Kind: auth.User, Roles: []auth.Role{auth.Operator}})
	}
	th, _ := b.p.Threads.Get(b.tenantID, b.thread)
	if _, err := b.p.SetParticipants(b.ctx, b.ana, b.thread, ParticipantsUpdate{Version: th.Version, Add: people}); err != nil {
		t.Fatal(err)
	}
	for _, name := range names[2:] {
		who := auth.Principal{Tenant: b.tenantID, Subject: name, Name: name, Kind: auth.User, Roles: []auth.Role{auth.Operator}}
		if posted := b.post(t, who, "help "+name+" "+strings.Repeat("please ", 100)); len(posted.Runs) != 1 {
			t.Fatalf("%s's message = %+v", name, posted)
		}
	}
	bo := b.post(t, b.bo, "how is everything going?")
	th, _ = b.p.Threads.Get(b.tenantID, b.thread)
	note := b.p.besideNote(b.ctx, b.tenantID, th, bo.Message, BuiltinEntry, nil)
	if n := strings.Count(note, "\n- for "); n != maxBeside || !strings.HasSuffix(note, "\n- and 2 more") {
		t.Fatalf("%d lines: %q", n, note)
	}
	if limit := len(besideOpen) + (maxBeside+1)*(maxBesideAsk+80); len(note) > limit {
		t.Fatalf("a note of %d bytes, over %d", len(note), limit)
	}
}
