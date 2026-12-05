package platform

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
	"github.com/urmzd/saige/orchestration/event"
)

// Each branch of a conversation is answered with its own summary: one kept
// for another branch, whose turns this branch does not hold, is not used, so
// answering two branches in turn does not make either again.
func TestEachBranchKeepsItsOwnSummary(t *testing.T) {
	turn := func(id string) threads.Turn { return threads.MessageTurn(threads.Message{ID: id, Text: id}) }
	var trunk []threads.Turn
	for i := 1; i <= 4; i++ {
		trunk = append(trunk, turn(fmt.Sprintf("m-%d", i)))
	}
	a := append(append([]threads.Turn{}, trunk...), turn("m-5"), turn("m-6"))
	b := append(append([]threads.Turn{}, trunk...), turn("m-7"), turn("m-8"))
	rec := historyRecord{Branches: []branchSummary{
		{HistorySummary: threads.HistorySummary{Through: "m-6", Turns: 6, Text: "branch a"}},
		{HistorySummary: threads.HistorySummary{Through: "m-8", Turns: 6, Text: "branch b"}},
		{HistorySummary: threads.HistorySummary{Through: "m-2", Turns: 2, Text: "the trunk"}},
	}}
	if got := rec.bestFor(append(a, turn("m-9"))); got.Text != "branch a" {
		t.Fatalf("branch a is answered with %q", got.Text)
	}
	if got := rec.bestFor(append(b, turn("m-10"))); got.Text != "branch b" {
		t.Fatalf("branch b is answered with %q", got.Text)
	}
	if got := rec.bestFor(trunk); got.Text != "the trunk" {
		t.Fatalf("the trunk is answered with %q", got.Text)
	}
}

// A summary is shared by everyone who asks in the conversation, so it never
// holds an answer that carried something private of one person: one that
// used their own account, was sent their own notes, or used their own skill.
// Not even when that person is the one whose request makes it.
func TestASummaryHoldsNoAnswerThatCarriedAPersonsPrivateContext(t *testing.T) {
	const tn = "acme"
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if _, err := p.Agents.Create(t.Context(), tn, wire.AgentSpec{Name: "lead", Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		meta    map[string]string
		account bool
	}{
		"own account":    {account: true},
		"personal notes": {meta: map[string]string{MetaPersonalMemoryContext: "true"}},
		"own skill":      {meta: map[string]string{MetaPrivateLibraryContext: "true"}},
	} {
		t.Run(name, func(t *testing.T) {
			id := "private-" + strings.ReplaceAll(name, " ", "-")
			thread := "th-" + id
			meta := map[string]string{runs.MetaThread: thread}
			for k, v := range c.meta {
				meta[k] = v
			}
			tag := wire.NewEvent(wire.Raise{ID: id, Origin: runs.OriginAPI, Tenant: tn, Agent: "lead", Actor: event.Actor{ID: "ana", User: "ana"}, At: time.Now(), Context: meta})
			if err := p.Runs.Record(id, tag, 1); err != nil {
				t.Fatal(err)
			}
			if c.account {
				if err := p.Runs.MarkPrivateContext(tn, id); err != nil {
					t.Fatal(err)
				}
			}
			private, err := p.Runs.Get(tn, id)
			if err != nil {
				t.Fatal(err)
			}
			private.Message, private.Status, private.Answer = "m-1", runs.Completed, "SECRET-LINE"
			room := []threads.Turn{threads.MessageTurn(threads.Message{ID: "m-1", By: "ana", Text: "What do I keep?"}), threads.RunTurn(private)}
			for i := 2; i <= 30; i++ {
				room = append(room, threads.MessageTurn(threads.Message{ID: fmt.Sprintf("m-%d", i), By: "ana", Text: fmt.Sprintf("Turn %d %s", i, strings.Repeat("words ", 20))}))
			}
			th := threads.Thread{ID: thread}
			for _, person := range []string{"ana", "bob"} {
				got := p.askSummarized(tn, th, room, person, 1000, threads.Asker{Person: person}, "go on")
				if !strings.Contains(got, "earlier turns") {
					t.Fatalf("the room was not summarized:\n%s", got)
				}
				if strings.Contains(got, "SECRET-LINE") {
					t.Fatalf("%s's request was sent the private answer in the summary:\n%s", person, got)
				}
			}
			rec, err := p.histories.Lookup(tn, thread)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range rec.Value.Branches {
				if strings.Contains(b.Text, "SECRET-LINE") || strings.Contains(b.Source, "SECRET-LINE") {
					t.Fatalf("a kept summary, or what a model is asked to summarize, holds the private answer: %+v", b)
				}
			}
		})
	}
}

// A summary made from a view of the room that lacked a turn before its last
// (a follow-up its maker was not sent) is not used for a view that holds
// it: that turn would be dropped unsaid.
func TestASummaryIsNotUsedForAViewWithTurnsItsMakerDidNotSee(t *testing.T) {
	turn := func(id string) threads.Turn { return threads.MessageTurn(threads.Message{ID: id, Text: id}) }
	full := []threads.Turn{turn("m-1"), turn("m-2"), turn("m-3"), turn("m-4"), turn("m-5")}
	rec := historyRecord{Branches: []branchSummary{{HistorySummary: threads.HistorySummary{Through: "m-4", Turns: 3, Text: "made without m-3"}}}}
	if got := rec.bestFor(full); got.Text != "" {
		t.Fatalf("a view holding m-3 was given %q", got.Text)
	}
	seen := []threads.Turn{turn("m-1"), turn("m-2"), turn("m-4"), turn("m-5")}
	if got := rec.bestFor(seen); got.Text != "made without m-3" {
		t.Fatalf("the view it was made from was given %q", got.Text)
	}
}
