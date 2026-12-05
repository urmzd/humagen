package journal

import (
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	saigejournal "github.com/urmzd/saige/orchestration/journal"

	"github.com/urmzd/humagen/internal/wire"
)

// traceStatus projects a run's own status into the shape the span builder
// already folds. A dual-written status sits immediately after the legacy
// opening event or before the legacy closing event. When both are present,
// keep the legacy timestamp so traces remain stable during rollout.
func traceStatus(e event.Envelope, legacy map[uint64]string) (event.Envelope, bool) {
	b, ok := e.Data.(event.Message)
	if !ok || len(b.Parent) > 0 || b.Role != string(saigetypes.RoleSystem) {
		return e, false
	}
	phase, ok := b.Status()
	if !ok {
		return e, false
	}
	typ := traceStatusType(saigetypes.RunPhase(phase))
	if typ == "" {
		return e, false
	}
	if wire.IsTerminal(typ) || typ == event.TypeParked {
		if legacy[e.Seq+1] == typ {
			return e, false
		}
	} else if e.Seq > 0 && legacy[e.Seq-1] == typ {
		return e, false
	}
	msg, err := saigejournal.DecodeMessage(b)
	if err != nil {
		return e, false
	}
	record, ok := msg.(saigetypes.SystemMessage)
	if !ok {
		return e, false
	}
	for _, part := range record.Parts {
		status, ok := part.(saigetypes.StatusPart)
		if !ok || status.Run != "" || string(status.Phase) != phase {
			continue
		}
		body, err := wire.LifecycleBody(typ, wire.Lifecycle{
			Attempt: status.Attempt, Error: status.Error, Terminal: status.Terminal, Reason: status.Reason,
		})
		if err != nil {
			return e, false
		}
		e.Type, e.Data = typ, body
		return e, true
	}
	return e, false
}

func traceStatusType(phase saigetypes.RunPhase) string {
	switch phase {
	case saigetypes.RunAccepted:
		return event.TypeAccepted
	case saigetypes.RunStarted:
		return event.TypeStarted
	case saigetypes.RunParked:
		return event.TypeParked
	case saigetypes.RunResumed:
		return event.TypeResumed
	case saigetypes.RunCompleted:
		return event.TypeCompleted
	case saigetypes.RunFailed:
		return event.TypeFailed
	case saigetypes.RunStopped:
		return event.TypeStopped
	default:
		return ""
	}
}
