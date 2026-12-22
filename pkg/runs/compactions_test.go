package runs

import (
	"fmt"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func compacted(id string, at time.Time, by string) event.Envelope {
	return event.Envelope{Run: id, Tenant: "acme", Type: event.TypeCompacted, Time: at,
		Data: event.Compaction{Trigger: "requested", By: by, TokensBefore: 9_000, TokensAfter: 1_200}}
}

// A compaction is on its run once however many processes fold it, a working
// run changes with it so whoever reads its session is told, and an ended run
// keeps the time it ended.
func TestACompactionIsKeptOnItsRunOnce(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		one, other := two(t, a, b)
		record(t, one, "acme", "r1", "lead", "api", 0, map[string]string{MetaThread: "th"})
		one.Observe(lifecycle(t, "acme", "r1", event.TypeStarted, 1, wire.Lifecycle{Attempt: 1}))
		first := t0.Add(5 * time.Second)
		for _, x := range []*Index{one, other, one} {
			if r, ok := x.ObserveCompaction(compacted("r1", first, "Ana")); !ok || len(r.Compactions) != 1 {
				t.Fatalf("ObserveCompaction = %+v, %v", r.Compactions, ok)
			}
		}
		r, err := other.Get("acme", "r1")
		if err != nil || !r.UpdatedAt.Equal(first) {
			t.Fatalf("the run last changed at %v (%v), want %v", r.UpdatedAt, err, first)
		}
		if got, want := r.Compactions[0], (Compaction{At: first, Trigger: "requested", By: "Ana", TokensBefore: 9_000, TokensAfter: 1_200}); got != want {
			t.Fatalf("kept %+v, want %+v", got, want)
		}

		one.Observe(lifecycle(t, "acme", "r1", event.TypeCompleted, 9, wire.Lifecycle{Text: "done"}))
		ended, _ := other.Get("acme", "r1")
		if r, ok := other.ObserveCompaction(compacted("r1", t0.Add(time.Minute), "")); !ok || len(r.Compactions) != 2 || !r.UpdatedAt.Equal(ended.UpdatedAt) {
			t.Fatalf("after it ended: %+v at %v, %v", r.Compactions, r.UpdatedAt, ok)
		}

		if _, ok := one.ObserveCompaction(compacted("missing", first, "")); ok {
			t.Error("a run nobody recorded was compacted")
		}
		if _, ok := one.ObserveCompaction(event.Envelope{Run: "r1", Tenant: "acme", Type: event.TypeUsageCall, Data: event.UsageCall{}}); ok {
			t.Error("another kind of event was taken for a compaction")
		}
	})
}

// A run keeps its newest compactions, so a long one's record stays small.
func TestARunKeepsItsNewestCompactions(t *testing.T) {
	x := NewIndex()
	record(t, x, "acme", "r1", "lead", "api", 0, nil)
	for i := range MaxCompactions + 3 {
		x.ObserveCompaction(compacted("r1", t0.Add(time.Duration(i)*time.Second), fmt.Sprint(i)))
	}
	r, _ := x.Get("acme", "r1")
	if len(r.Compactions) != MaxCompactions || r.Compactions[0].By != "3" || r.Compactions[MaxCompactions-1].By != fmt.Sprint(MaxCompactions+2) {
		t.Fatalf("kept %d, from %+v", len(r.Compactions), r.Compactions[0])
	}
}
