package runs

import (
	"slices"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
)

// MaxCompactions is the most compactions one run's record keeps, the newest.
const MaxCompactions = 20

// Compaction is one time older messages were summarized while a run worked,
// so its session can mark where that happened. The summary is not here: it
// is for the model, and people keep every message.
type Compaction struct {
	At time.Time `json:"at"`
	// Trigger is why: "requested" when a person asked for it.
	Trigger string `json:"trigger,omitempty"`
	// By is what the person who asked is called, never the subject they
	// sign in with.
	By           string `json:"by,omitempty"`
	TokensBefore int    `json:"tokens_before,omitempty"`
	TokensAfter  int    `json:"tokens_after,omitempty"`
}

// ObserveCompaction keeps a compaction event on the run that published it.
// An event is told apart by when it was published, so folding it again, in
// this process or another, changes nothing. It returns the run as it now
// stands, and false for any other kind or a run this index does not hold.
func (x *Index) ObserveCompaction(e event.Envelope) (Run, bool) {
	c, ok := e.Data.(event.Compaction)
	if !ok {
		return Run{}, false
	}
	return x.update("compaction", e.Tenant, e.Run, func(t *txn, r *Run) (Run, bool) {
		if !slices.ContainsFunc(r.Compactions, func(o Compaction) bool { return o.At.Equal(e.Time) }) {
			next := append(slices.Clone(r.Compactions), Compaction{
				At: e.Time, Trigger: c.Trigger, By: c.By, TokensBefore: c.TokensBefore, TokensAfter: c.TokensAfter,
			})
			r.Compactions = next[max(0, len(next)-MaxCompactions):]
			// A session's changes are read by when each run last changed. A run
			// that has ended keeps the time it ended.
			if !r.Status.Terminal() && e.Time.After(r.UpdatedAt) {
				r.UpdatedAt = e.Time
			}
			t.touch(r)
		}
		return citationSnapshot(r), true
	})
}
