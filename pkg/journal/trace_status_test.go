package journal

import (
	"testing"
	"time"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	saigejournal "github.com/urmzd/saige/orchestration/journal"
)

func TestTraceReadsOwnTypedStatusAcrossAttempts(t *testing.T) {
	j := New(0)
	status := func(at int, s saigetypes.StatusPart, parent []string) {
		t.Helper()
		b, err := saigejournal.EncodeMessage(saigetypes.InternalMsg(s), parent)
		if err != nil {
			t.Fatal(err)
		}
		appended(t, j, ev(t, "acme", "r1", at, b))
	}
	status(1, saigetypes.StatusPart{Phase: saigetypes.RunAccepted}, nil)
	appended(t, j, ev(t, "acme", "r1", 2, event.Started{Attempt: 1}))
	status(3, saigetypes.StatusPart{Phase: saigetypes.RunStarted, Attempt: 1}, nil)
	status(4, saigetypes.StatusPart{Phase: saigetypes.RunFailed, Error: "nested", Terminal: true}, []string{"nested"})
	status(5, saigetypes.StatusPart{Phase: saigetypes.RunParked, Run: "child"}, nil)
	status(6, saigetypes.StatusPart{Phase: saigetypes.RunFailed, Attempt: 1, Error: "temporary"}, nil)
	status(7, saigetypes.StatusPart{Phase: saigetypes.RunResumed, Attempt: 2}, nil)
	status(8, saigetypes.StatusPart{Phase: saigetypes.RunParked, Attempt: 2, Reason: "approval"}, nil)
	status(9, saigetypes.StatusPart{Phase: saigetypes.RunResumed, Attempt: 3}, nil)
	status(10, saigetypes.StatusPart{Phase: saigetypes.RunCompleted, Attempt: 3}, nil)
	appended(t, j, ev(t, "acme", "r1", 11, event.Completed{Attempt: 3}))

	spans := traced(t, j, "acme", "r1")
	type span struct {
		kind SpanKind
		name string
		from int
		to   int
		err  string
	}
	want := []span{
		{SpanRun, "lead", 1, 11, ""},
		{SpanAttempt, "attempt 1", 2, 6, "temporary"},
		{SpanAttempt, "attempt 2", 7, 8, ""},
		{SpanParked, "waiting: approval", 8, 9, ""},
		{SpanAttempt, "attempt 3", 9, 11, ""},
	}
	if len(spans) != len(want) {
		t.Fatalf("spans = %+v", spans)
	}
	for i, s := range spans {
		got := span{s.Kind, s.Name, int(s.Start.Sub(t0) / time.Second), int(s.End.Sub(t0) / time.Second), s.Error}
		if got != want[i] {
			t.Errorf("span %d = %+v, want %+v", i, got, want[i])
		}
	}
}
