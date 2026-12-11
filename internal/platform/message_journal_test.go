package platform_test

import (
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestPlatformKeepsSDKMessagesForJournalReaders(t *testing.T) {
	p := start(t, call.Limits{})
	run, err := p.Invoke(t.Context(), tag("typed-answer", "helper"))
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, run.ID, runs.Completed)

	within(t, "typed deltas reach the journal", func() bool {
		events, err := p.Journal.Events(tenant, []string{run.ID})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Type == event.TypeMessageDelta {
				return true
			}
		}
		return false
	})
	events, err := p.Journal.Events(tenant, []string{run.ID})
	if err != nil {
		t.Fatal(err)
	}
	modern, classic := false, false
	for _, e := range events {
		if wire.IsJournalMessage(e.Type) {
			if _, visible := p.ShownAPI(admin, e); visible {
				t.Fatalf("public API returned a raw journal message: %s", e.Type)
			}
			modern = modern || e.Type == event.TypeMessageDelta
		}
		if e.Type == event.TypeCompleted {
			_, classic = p.ShownAPI(admin, e)
		}
	}
	if !modern || !classic {
		t.Fatalf("typed deltas in journal = %v, completed on public API = %v", modern, classic)
	}
	got, err := p.Journal.RunAnswer(tenant, run.ID)
	if err != nil || got == "" || strings.TrimSpace(got) != strings.TrimSpace(done.Answer) {
		t.Fatalf("journal answer = %q, %v, want %q", got, err, done.Answer)
	}
}
