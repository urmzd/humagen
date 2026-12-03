package runs

import (
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// A run's submitted review is claimed once across processes: of two claims
// at once exactly one wins, the other reads the winner's, and the record
// completes once it posted. A refused or failed claim, which posted
// nothing, is released so the run may submit again; a posted one never is.
func TestARunClaimsOneReviewAcrossProcesses(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		one, other := two(t, a, b)
		record(t, one, "acme", "r1", "lead", "github", 0, nil)
		first := Review{Head: "abc", Repo: "acme/site", Number: 7, Verdict: "approve", Summary: "Clean.", Findings: []ReviewFinding{}, Digest: "d1"}
		second := first
		second.Verdict, second.Digest = "comment", "d2"
		var wg sync.WaitGroup
		won := make([]bool, 2)
		held := make([]Review, 2)
		for i, x := range []*Index{one, other} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := first
				if i == 1 {
					r = second
				}
				var err error
				if held[i], won[i], err = x.ClaimReview("acme", "r1", r.Digest, t0, r); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if won[0] == won[1] || held[0].Digest != held[1].Digest {
			t.Fatalf("claims won %v and hold %q, %q: want one winner both read", won, held[0].Digest, held[1].Digest)
		}
		winner := held[0].Digest
		if err := other.ReleaseReview("acme", "r1", winner); err != nil {
			t.Fatal(err)
		}
		if r, _ := one.Get("acme", "r1"); r.Review != nil {
			t.Fatalf("a refused claim was kept: %+v", r.Review)
		}
		if _, claimed, err := one.ClaimReview("acme", "r1", "d1", t0, first); err != nil || !claimed {
			t.Fatalf("claim after a drop = %v, %v", claimed, err)
		}
		if err := other.RecordReview("acme", "r1", "d1", "REQUEST_CHANGES", 42, "https://github.com/acme/site/pull/7#pullrequestreview-42"); err != nil {
			t.Fatal(err)
		}
		if err := one.ReleaseReview("acme", "r1", "d1"); err != nil {
			t.Fatal(err)
		}
		r, _ := one.Get("acme", "r1")
		if r.Review == nil || !r.Review.Posted() || r.Review.ID != 42 || r.Review.Event != "REQUEST_CHANGES" {
			t.Fatalf("the posted review reads %+v", r.Review)
		}
		if err := one.RecordReview("acme", "r1", "other", "COMMENT", 1, "u"); err == nil {
			t.Fatal("a review was completed under another claim")
		}
		// A claim nothing completed is taken over once it is stale, and
		// held while it is not.
		record(t, one, "acme", "r2", "lead", "github", 0, nil)
		if _, claimed, _ := one.ClaimReview("acme", "r2", "a", t0, first); !claimed {
			t.Fatal("the first claim failed")
		}
		if held, claimed, _ := other.ClaimReview("acme", "r2", "b", t0.Add(time.Minute), first); claimed || held.Claim != "a" {
			t.Fatalf("a live claim was taken: %+v", held)
		}
		if _, claimed, _ := other.ClaimReview("acme", "r2", "b", t0.Add(ReviewClaimTTL+time.Second), first); !claimed {
			t.Fatal("a stale claim was not taken over")
		}
	})
}
