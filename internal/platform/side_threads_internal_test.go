package platform

import (
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/threads"
)

// A side thread opened from a long session shows its newest turns that fit a
// fork's bounds, never none.
func TestASideThreadShowsTheNewestHistoryThatFits(t *testing.T) {
	at := time.Now()
	many := make([]carriedTurn, threads.MaxForkTurns+50)
	for i := range many {
		many[i].ForkTurn = threads.ForkTurn{Kind: threads.Person, By: "ana", Text: "turn", At: at}
	}
	many[len(many)-1].Text = "newest"
	kept := newestFitting(many)
	if len(kept) != threads.MaxForkTurns || kept[len(kept)-1].Text != "newest" {
		t.Fatalf("kept %d turns ending %q", len(kept), kept[len(kept)-1].Text)
	}
	big := []carriedTurn{
		{ForkTurn: threads.ForkTurn{Kind: threads.Person, By: "ana", Text: strings.Repeat("a", threads.MaxForkBytes/2), At: at}},
		{ForkTurn: threads.ForkTurn{Kind: threads.Person, By: "ana", Text: strings.Repeat("b", threads.MaxForkBytes/2), At: at}},
		{ForkTurn: threads.ForkTurn{Kind: threads.Agent, By: "lead", Text: "last", At: at}},
	}
	kept = newestFitting(big)
	if len(kept) != 2 || kept[1].Text != "last" {
		t.Fatalf("kept %d turns by size", len(kept))
	}
	size := 0
	for _, turn := range kept {
		size += len(turn.Text) + len(turn.By) + len(turn.Name)
	}
	if size > threads.MaxForkBytes {
		t.Fatalf("what is kept is %d bytes", size)
	}
}
