package state

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Join is another table's change made with a write: the event that
// announces it, on the bus's outbox. On a store with transactions tx is the
// write's own, so the two commit together or not at all. On one without, tx
// is nil and the join runs right after the write commits.
type Join func(ctx context.Context, tx pgx.Tx) error

// Joiner is a Store whose write can carry a Join in its transaction.
// Postgres is one; Memory runs the join after the write.
type Joiner interface {
	WriteJoined(ctx context.Context, namespace string, join Join, ops ...Op) error
}

// WriteJoined writes ops to st with join: in one transaction on a Joiner,
// and on any other Store the write and then join, which leaves the write in
// place when join fails and returns join's error. A nil join is a Write.
func WriteJoined(ctx context.Context, st Store, namespace string, join Join, ops ...Op) error {
	if join == nil {
		return st.Write(ctx, namespace, ops...)
	}
	if j, ok := st.(Joiner); ok {
		return j.WriteJoined(ctx, namespace, join, ops...)
	}
	if err := st.Write(ctx, namespace, ops...); err != nil {
		return err
	}
	return join(ctx, nil)
}

// WriteJoined implements Joiner: ops and join in one transaction.
func (p *Postgres) WriteJoined(ctx context.Context, namespace string, join Join, ops ...Op) error {
	if err := checkNames(namespace, ops); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		if err := WriteTx(ctx, tx, namespace, ops...); err != nil {
			return err
		}
		if join == nil {
			return nil
		}
		return join(ctx, tx)
	})
	switch {
	case errors.Is(err, ErrConflict):
		return ErrConflict
	case err != nil:
		return fmt.Errorf("state: write: %w", err)
	}
	return nil
}

// CommitJoined writes the batch as Commit does, with join (WriteJoined).
func (b *Batch[T]) CommitJoined(join Join) error {
	if b.t == nil {
		return nil
	}
	if b.err != nil {
		return b.err
	}
	if len(b.ops) == 0 && join == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return WriteJoined(ctx, b.t.store, b.t.namespace, join, b.ops...)
}
