package runs

import (
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/saige/orchestration/event"
)

// A run whose answer was forced at its step limit completed, and is counted
// apart: it is not a run completed without help, since it did not finish
// its work, and the summary counts it as stopped at its step limit.
func TestARunForcedAtItsStepLimitIsCountedApart(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		x, err := Open(st)
		if err != nil {
			t.Fatal(err)
		}
		record(t, x, "acme", "whole", "reviewer", "api", 0, nil)
		end(t, x, "acme", "whole", time.Second, event.TypeCompleted, wire.Lifecycle{Text: "Done."})
		record(t, x, "acme", "part", "reviewer", "api", 0, nil)
		end(t, x, "acme", "part", time.Second, event.TypeCompleted, wire.Lifecycle{Text: "Part.", Forced: true, ForcedReason: "agent: max iterations reached"})
		if x, err = Open(st); err != nil {
			t.Fatal(err)
		}
		if r, err := x.Get("acme", "part"); err != nil || !r.Forced {
			t.Fatalf("the forced run reads back as %+v, %v", r, err)
		}
		s := x.Summarize("acme", t0, t0.Add(time.Hour), time.Hour)
		if s.Total.Completed != 2 || s.Total.CompletedAlone != 1 || s.Total.StepLimited != 1 {
			t.Fatalf("total = %+v", s.Total)
		}
		var stepLimited int
		for _, b := range s.Buckets {
			stepLimited += b.StepLimited
		}
		if stepLimited != 1 {
			t.Fatalf("buckets count %d runs stopped at their step limit, want 1", stepLimited)
		}
	})
}
