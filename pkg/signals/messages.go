package signals

import (
	"slices"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/journal"
)

// observations projects typed journal records onto the facts the signals fold
// already counts. Dual publishing puts each typed record next to its legacy
// twin in the run's sequence. Keep the legacy twin when present, including its
// timestamp and any final usage total. A run can change format between attempts.
func observations(events []event.Envelope) []event.Envelope {
	if !slices.ContainsFunc(events, func(e event.Envelope) bool {
		return e.Type == event.TypeMessage || e.Type == event.TypeMessageDelta
	}) {
		return events
	}
	legacy := make(map[uint64]event.Body)
	for _, e := range events {
		if e.Seq != 0 && journal.Legacy(e.Type) {
			legacy[e.Seq] = e.Data
		}
	}
	out := make([]event.Envelope, 0, len(events))
	for _, e := range events {
		if records, typed := typedObservations(e, legacy); typed {
			out = append(out, records...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

// typedObservations recognizes the message records that supply signal facts.
// Other events still mark time. A malformed message contributes no facts, and
// any legacy twin remains in the fold.
func typedObservations(e event.Envelope, legacy map[uint64]event.Body) ([]event.Envelope, bool) {
	switch b := e.Data.(type) {
	case event.Message:
		if !b.Internal() || len(b.Parent) != 0 {
			return nil, false
		}
		m, err := journal.DecodeMessage(b)
		system, ok := m.(sdktypes.SystemMessage)
		if err != nil || !ok {
			return nil, false
		}
		var out []event.Envelope
		var typed bool
		for _, p := range system.Parts {
			var body event.Body
			switch part := p.(type) {
			case sdktypes.StatusPart:
				body = statusObservation(part)
				if body != nil && e.Seq != 0 && (sameStatus(legacy[e.Seq-1], part) || sameStatus(legacy[e.Seq+1], part)) {
					typed = true
					continue
				}
			case sdktypes.UsagePart:
				// Child totals belong to the child. The journal writes one
				// UsagePart for each individual model call.
				if part.Child != "" || part.Calls > 1 {
					continue
				}
				call := usageObservation(part)
				if e.Seq != 0 && call.AccountingID == "" && sameUnkeyedCall(legacy[e.Seq-1], call) {
					typed = true
					continue
				}
				body = call
			}
			if body != nil {
				out = append(out, at(e, body))
				typed = true
			}
		}
		return out, typed
	case event.MessageDelta:
		if b.Kind != sdktypes.WireToolExecEnd {
			return nil, false
		}
		d, parent, err := journal.DecodeDelta(b)
		done, ok := d.(sdktypes.ToolExecEndDelta)
		if err != nil || !ok {
			return nil, false
		}
		if e.Seq != 0 {
			if old, ok := legacy[e.Seq-1].(event.ToolDone); ok && old.ID == done.ToolCallID && slices.Equal(old.Parent, parent) {
				return nil, true
			}
		}
		return []event.Envelope{at(e, event.ToolDone{ID: done.ToolCallID, Error: done.Error, Parent: parent})}, true
	}
	return nil, false
}

func at(e event.Envelope, body event.Body) event.Envelope {
	e.Type, e.Data = body.Type(), body
	return e
}

func statusObservation(s sdktypes.StatusPart) event.Body {
	if s.Run != "" {
		return nil
	}
	switch s.Phase {
	case sdktypes.RunAccepted:
		return event.Accepted{Attempt: s.Attempt}
	case sdktypes.RunStarted:
		return event.Started{Attempt: s.Attempt}
	case sdktypes.RunParked:
		return event.Parked{Attempt: s.Attempt}
	case sdktypes.RunResumed:
		return event.Resumed{Attempt: s.Attempt}
	case sdktypes.RunCompleted:
		return event.Completed{Attempt: s.Attempt}
	case sdktypes.RunStopped:
		return event.Stopped{Attempt: s.Attempt}
	case sdktypes.RunFailed:
		return event.Failed{Attempt: s.Attempt, Terminal: s.Terminal}
	}
	return nil
}

func sameStatus(body event.Body, s sdktypes.StatusPart) bool {
	if body == nil {
		return false
	}
	m, ok, err := journal.Record(body)
	if !ok || err != nil {
		return false
	}
	for _, p := range m.Parts {
		if old, ok := p.(sdktypes.StatusPart); ok && old.Run == "" {
			return old.Phase == s.Phase && old.Attempt == s.Attempt && old.Terminal == s.Terminal
		}
	}
	return false
}

func usageObservation(p sdktypes.UsagePart) event.UsageCall {
	c := event.UsageCall{AccountingID: p.AccountingID, Depth: p.Depth, PromptTokens: p.PromptTokens,
		CompletionTokens: p.CompletionTokens, ResponseCacheHit: p.CacheHit}
	if p.Cost != nil {
		c.Cost = &event.Cost{Micros: p.Cost.Micros, Currency: p.Cost.Currency}
	}
	return c
}

func sameUnkeyedCall(body event.Body, c event.UsageCall) bool {
	old, ok := body.(event.UsageCall)
	if !ok || old.AccountingID != "" || old.Depth != c.Depth || old.PromptTokens != c.PromptTokens ||
		old.CompletionTokens != c.CompletionTokens || old.ResponseCacheHit != c.ResponseCacheHit {
		return false
	}
	if old.Cost == nil || c.Cost == nil {
		return old.Cost == c.Cost
	}
	return old.Cost.Micros == c.Cost.Micros && old.Cost.Currency == c.Cost.Currency
}
