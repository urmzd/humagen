package state_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// A write's join runs once the write holds, in its transaction where the
// store has one, and a write that loses its condition runs no join.
func TestAJoinRunsWithItsWriteAndNotWithoutIt(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(t *testing.T) state.Store) {
		st := open(t)
		ctx := context.Background()
		var joined int
		join := func(context.Context, pgx.Tx) error { joined++; return nil }
		if err := state.WriteJoined(ctx, st, "docs", join, state.Op{Tenant: "acme", Key: "a", Value: []byte(`1`), If: state.Missing}); err != nil {
			t.Fatal(err)
		}
		if joined != 1 {
			t.Fatalf("joined %d times, want once", joined)
		}
		err := state.WriteJoined(ctx, st, "docs", join, state.Op{Tenant: "acme", Key: "a", Value: []byte(`2`), If: state.Missing})
		if !errors.Is(err, state.ErrConflict) {
			t.Fatalf("a write that lost its condition = %v, want state.ErrConflict", err)
		}
		if joined != 1 {
			t.Errorf("a write that lost its condition joined, want no join")
		}
	})
}

// On a store with transactions a join that fails rolls its write back:
// the outbox never holds an event for a change that did not happen, nor a
// change without its event.
func TestAFailedJoinRollsItsWriteBackOnPostgres(t *testing.T) {
	st, _ := statetest.OpenPostgres(t)
	ctx := context.Background()
	failed := errors.New("publish failed")
	err := state.WriteJoined(ctx, st, "docs", func(context.Context, pgx.Tx) error { return failed }, state.Put("acme", "a", []byte(`1`)))
	if !errors.Is(err, failed) {
		t.Fatalf("WriteJoined = %v, want the join's error", err)
	}
	if _, err := st.Get(ctx, "docs", "acme", "a"); !errors.Is(err, state.ErrNotFound) {
		t.Fatalf("the write stayed after its join failed: %v", err)
	}
}
