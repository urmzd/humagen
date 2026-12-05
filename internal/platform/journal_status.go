package platform

import (
	"context"

	"github.com/urmzd/humagen/internal/wire"
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/journal"
	"github.com/urmzd/saige/orchestration/runtime"
)

func (p *Platform) observeJournalStatus(ctx context.Context, e event.Envelope, status saigetypes.StatusPart) {
	if !canonicalJournalStatus(e.Seq, status) {
		return
	}
	if status.Phase == saigetypes.RunCompleted || status.Phase == saigetypes.RunStopped ||
		status.Phase == saigetypes.RunFailed && status.Terminal {
		// The typed status carries no final answer or usage. The workflow
		// can still be writing its result after announcing the status, so
		// try the ledger without waiting on the observer. Reconciliation
		// will retry when the recorded result becomes available.
		p.settleFromLedger(ctx, e.Tenant, e.Run)
		return
	}
	body, err := lifecycleStatusBody(status)
	if err != nil || body == nil {
		return
	}
	e.Type, e.Data = body.Type(), body
	p.foldRunEvent(ctx, e)
}

// In dual mode the runtime's typed status is beside the opening or closing
// sequence. In messages mode it occupies the slot itself. The platform uses
// the runtime's default stride and only folds the canonical status.
func canonicalJournalStatus(seq uint64, status saigetypes.StatusPart) bool {
	if status.Run != "" {
		return false
	}
	if status.Phase == saigetypes.RunAccepted {
		return seq == runtime.SeqAccepted
	}
	if status.Attempt < 1 || seq <= runtime.SeqAccepted {
		return false
	}
	attempt, offset := (seq-1)/runtime.DefaultStride, (seq-1)%runtime.DefaultStride
	if uint64(status.Attempt) != attempt {
		return false
	}
	switch status.Phase {
	case saigetypes.RunStarted, saigetypes.RunResumed:
		return offset == 0
	case saigetypes.RunParked, saigetypes.RunCompleted, saigetypes.RunFailed, saigetypes.RunStopped:
		return offset == runtime.DefaultStride-1
	default:
		return false
	}
}

func lifecycleStatusBody(status saigetypes.StatusPart) (event.Body, error) {
	l := wire.Lifecycle{Attempt: status.Attempt, Reason: status.Reason, Error: status.Error}
	switch status.Phase {
	case saigetypes.RunAccepted:
		return wire.LifecycleBody(event.TypeAccepted, l)
	case saigetypes.RunStarted:
		return wire.LifecycleBody(event.TypeStarted, l)
	case saigetypes.RunParked:
		var err error
		if l.Questions, err = journal.Questions(status); err != nil {
			return nil, err
		}
		return wire.LifecycleBody(event.TypeParked, l)
	case saigetypes.RunResumed:
		var err error
		if l.Answers, err = journal.Answers(status); err != nil {
			return nil, err
		}
		return wire.LifecycleBody(event.TypeResumed, l)
	case saigetypes.RunFailed:
		return wire.LifecycleBody(event.TypeFailed, l)
	}
	return nil, nil
}
