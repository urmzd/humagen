package platform_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

// An agent that joins a long session is sent the newest turns word for word
// and a summary, marked as one, in place of the oldest; the summary is made
// without a model at once, kept for the turns after it, and written again by
// the memory agent, whose words are then marked as a model's.
func TestAJoiningAgentIsSentASummaryOfTheOldestTurns(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), OfflineHooks: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform shutdown: %v", err)
		}
	}()
	for _, name := range []string{"lead", "helper", "scribe"} {
		if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: name, Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	field(t, p)
	if err := p.SetSettings(ctx, tenant, platform.Settings{HistoryLimit: platform.MinHistory, MemoryAgent: "scribe"}); err != nil {
		t.Fatal(err)
	}
	dispatch(t, p, platform.EventSummaryDue, platform.DispatchBus)
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Turn 0: plan the launch"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	last := func(v platform.SessionView) runs.Run {
		var r runs.Run
		for _, m := range v.Messages {
			if m.Run != nil {
				r = *m.Run
			}
		}
		return await(t, p, r.ID, runs.Completed)
	}
	for i := 1; i <= 8; i++ {
		v, err := p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: fmt.Sprintf("Turn %d: and part %d?", i, i)})
		if err != nil {
			t.Fatal(err)
		}
		last(v)
	}
	ask := func(text string) string {
		t.Helper()
		v, err := p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "@helper " + text})
		if err != nil {
			t.Fatal(err)
		}
		r := last(v)
		if r.Agent != "helper" {
			t.Fatalf("answered by %s", r.Agent)
		}
		return wire.TextOf(r.Tag())
	}
	first := ask("catch up")
	if strings.Contains(first, "earlier turns omitted") || !strings.Contains(first, "earlier turns, shortened by Humagen without a model to who spoke and how each turn began)") {
		t.Fatalf("the joining agent is not sent a marked summary:\n%s", first)
	}
	if !strings.Contains(first, "Turn 8: and part 8?") {
		t.Fatalf("the newest turn is not sent word for word:\n%s", first)
	}
	// The memory agent writes it after the turn, once; the next agent to
	// join is sent its words, marked as a model's.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var asked []runs.Run
		for _, r := range p.Runs.List(tenant, 0) {
			if r.Origin == runs.OriginSystem && r.Actor.ID == "system:history-summary" {
				asked = append(asked, r)
			}
		}
		if len(asked) > 1 {
			t.Fatalf("the memory agent was asked %d times for one summary", len(asked))
		}
		if len(asked) == 1 && asked[0].Status == runs.Completed {
			break
		}
		if time.Now().After(deadline) {
			var seen []string
			for _, r := range p.Runs.List(tenant, 0) {
				if r.Origin == runs.OriginSystem {
					seen = append(seen, r.Actor.ID+"/"+string(r.Status))
				}
			}
			t.Fatalf("the memory agent was not asked to write the summary; housekeeping: %v", seen)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := ask("anything new?"); !strings.Contains(got, "earlier turns, written by a model; not anyone's words)") {
		t.Fatalf("the memory agent's summary did not take the extract's place:\n%s", got)
	}
	// Deleting the session removes its summaries with its notes.
	if !p.HasHistorySummary(tenant, root.ID) {
		t.Fatal("the session keeps no summary")
	}
	if _, err := p.ArchiveThread(admin, root.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := p.ApproveDeletion(admin, root.ID); err != nil {
		t.Fatal(err)
	}
	if p.HasHistorySummary(tenant, root.ID) {
		t.Fatal("a deleted session keeps its summary")
	}
}
