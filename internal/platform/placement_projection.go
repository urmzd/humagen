package platform

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	sdkjournal "github.com/urmzd/humagen-sdk/orchestration/journal"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/journal"
	"github.com/urmzd/humagen/pkg/runs"
)

// ShownEvent removes historical private placement and input provenance from a
// moved conversation's operational event view. Durable journal bytes are never
// rewritten. The publication preview names this exclusion explicitly.
func (p *Platform) ShownEvent(who auth.Principal, e event.Envelope) event.Envelope {
	e = p.shownSideRead(who, p.reviewEvent(context.Background(), e, &who))
	hidden, moved := p.movedContext(who.Tenant, e.Run)
	if !moved || e.Data == nil {
		return e
	}
	raw, err := json.Marshal(e.Data)
	if err == nil {
		raw = scrubPayload(raw, hidden)
	}
	if err != nil || raw == nil {
		// What cannot be scrubbed is not shown: an empty body of its type.
		raw = []byte("{}")
	}
	e.Data = wire.BodyOf(e.Type, raw)
	return e
}

// APIEvent is an event as the API sends it: the envelope, with data as the
// JSON the reader is shown.
type APIEvent struct {
	Session string          `json:"session,omitempty"`
	ID      string          `json:"id"`
	Source  string          `json:"source"`
	Type    string          `json:"type"`
	Subject string          `json:"subject,omitempty"`
	Channel string          `json:"channel"`
	Time    time.Time       `json:"time"`
	Hops    int             `json:"hops"`
	Tenant  string          `json:"tenant,omitempty"`
	Run     string          `json:"run,omitempty"`
	Seq     uint64          `json:"seq,omitempty"`
	Agent   string          `json:"agent,omitempty"`
	Version string          `json:"version,omitempty"`
	Digest  string          `json:"digest,omitempty"`
	Data    json.RawMessage `json:"data"`
}

// ShownAPI is ShownEvent as the API sends it: a citation carries the
// evidence the platform recorded for it, and a moved conversation's private
// context is scrubbed from the data. ok is false for an event the API never
// sends: one outside the run family, or one whose data cannot be shown.
func (p *Platform) ShownAPI(who auth.Principal, e event.Envelope) (APIEvent, bool) {
	// Raw message records can carry tool and citation parts that require
	// the reader-specific projections on the legacy stream.
	if event.Family(e.Type) != "run" || e.Tenant != who.Tenant || wire.IsJournalMessage(e.Type) {
		return APIEvent{}, false
	}
	e = p.shownSideRead(who, p.reviewEvent(context.Background(), e, &who))
	var raw []byte
	switch {
	case e.Type == event.TypeCitation:
		if raw = p.citationPayload(e); raw == nil {
			return APIEvent{}, false
		}
	case e.Data != nil:
		b, err := json.Marshal(e.Data)
		if err != nil {
			return APIEvent{}, false
		}
		raw = b
	}
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	if hidden, moved := p.movedContext(who.Tenant, e.Run); moved {
		if raw = scrubPayload(raw, hidden); raw == nil {
			return APIEvent{}, false
		}
	}
	return APIEvent{
		Session: e.Session, ID: e.ID, Source: e.Source, Type: e.Type, Subject: e.Subject, Channel: e.Channel, Time: e.Time, Hops: e.Hops,
		Tenant: e.Tenant, Run: e.Run, Seq: e.Seq, Agent: e.Agent, Version: e.Version, Digest: e.Digest, Data: raw,
	}, true
}

// ShownAPIHistory projects one run's retained events in journal order. A
// top-level assistant text delta can use the existing public text event
// shape. In dual histories the Humagen SDK emits the legacy text one sequence before
// its typed twin, so keep that original public event and its cursor.
// spliceLive bounds replay by the legacy observer's visible position or a
// proven message-only attempt. The client uses the highest replayed sequence
// to discard overlapping live events, and the two journal observers can lag
// independently.
func (p *Platform) ShownAPIHistory(who auth.Principal, events []event.Envelope, spliceLive bool) []APIEvent {
	out := make([]APIEvent, 0, len(events))
	var replayThrough uint64
	for i, e := range events {
		if e.Tenant != who.Tenant {
			continue
		}
		if spliceLive && e.Type == event.TypeMessage {
			replayThrough = extendTextReplay(e, replayThrough)
			continue
		}
		typedDelta := e.Type == event.TypeMessageDelta
		if typedDelta {
			b, _ := e.Data.(event.MessageDelta)
			if b.TextProvenance == event.TextTwin || b.LegacyTextSeq != 0 {
				continue
			}
			text := assistantTextDelta(e)
			if text == "" || b.TextProvenance != event.TextSole && i > 0 && legacyTextTwin(events[i-1], e, text) {
				continue
			}
			e.Type, e.Data = event.TypeText, event.Text{Text: text}
		}
		if !p.CitationEventVisible(who, e) {
			continue
		}
		if shown, ok := p.ShownAPI(who, e); ok {
			out = append(out, shown)
			if !typedDelta {
				replayThrough = max(replayThrough, e.Seq)
			}
		}
	}
	if spliceLive {
		out = slices.DeleteFunc(out, func(e APIEvent) bool { return e.Seq > replayThrough })
	}
	return out
}

// extendTextReplay recognizes an own typed lifecycle opening in the slot
// occupied by legacy lifecycle events under dual writing. It must follow
// verified history so it cannot overtake an earlier, lagging legacy attempt.
func extendTextReplay(e event.Envelope, through uint64) uint64 {
	if e.Seq < runtime.SeqAccepted {
		return through
	}
	offset := e.Seq - runtime.SeqAccepted
	if offset%runtime.DefaultStride != 0 {
		return through
	}
	if offset > 0 && through != e.Seq-1 && (offset != runtime.DefaultStride || through != runtime.SeqAccepted) {
		return through
	}
	b, ok := e.Data.(event.Message)
	if !ok || len(b.Parent) != 0 || !b.Internal() || b.Role != string(sdktypes.RoleSystem) {
		return through
	}
	m, err := sdkjournal.DecodeMessage(b)
	if err != nil {
		return through
	}
	for _, v := range sdktypes.PartsOf(m) {
		part, ok := v.(sdktypes.StatusPart)
		if !ok || part.Run != "" || part.Agent != "" || part.Attempt < 0 || uint64(part.Attempt) != offset/runtime.DefaultStride {
			continue
		}
		if offset == 0 && part.Phase == sdktypes.RunAccepted {
			return max(through, e.Seq)
		}
		if offset > 0 && (part.Phase == sdktypes.RunStarted || part.Phase == sdktypes.RunResumed) {
			return e.Seq + runtime.DefaultStride - 1
		}
	}
	return through
}

func assistantTextDelta(e event.Envelope) string {
	b, ok := e.Data.(event.MessageDelta)
	if !ok || len(b.Parent) != 0 || b.Kind != sdktypes.WirePartDelta || b.V < 1 || b.V > sdktypes.WireVersion {
		return ""
	}
	d, _, err := sdkjournal.DecodeDelta(b)
	if part, ok := d.(sdktypes.PartDelta); err == nil && ok && part.Validate() == nil {
		return part.Text
	}
	return ""
}

func legacyTextTwin(prior, current event.Envelope, text string) bool {
	b, ok := prior.Data.(event.Text)
	return ok && prior.Type == event.TypeText && len(b.Parent) == 0 &&
		prior.Tenant == current.Tenant && prior.Run == current.Run &&
		current.Seq > 1 && prior.Seq == current.Seq-1 && sdkjournal.Clip(b.Text) == text
}

// movedContext is what a moved conversation's run hides: its old project,
// what it counted toward and the sources it was pinned with. moved is false
// for a run whose conversation never moved.
func (p *Platform) movedContext(tenant, runID string) (hidden []string, moved bool) {
	run, err := p.Runs.Get(tenant, runID)
	if err != nil {
		return nil, false
	}
	th, err := p.Threads.Get(tenant, run.Thread)
	if err != nil || th.Moves == 0 {
		return nil, false
	}
	hidden = append([]string{run.Project}, run.Within...)
	return append(hidden, runs.SourcesOf(wire.Meta(run.Tag()))...), true
}

// scrubPayload removes provenance keys from a JSON body and replaces every
// hidden name in its strings. A body that is not JSON is dropped: nil.
func scrubPayload(raw []byte, hidden []string) []byte {
	var body any
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	var scrub func(any) any
	scrub = func(value any) any {
		switch v := value.(type) {
		case map[string]any:
			for key, child := range v {
				switch key {
				case "meta", "input", "context", "citations", "sources", "source", "within":
					delete(v, key)
					continue
				}
				v[key] = scrub(child)
			}
		case []any:
			for i, child := range v {
				v[i] = scrub(child)
			}
		case string:
			for _, old := range hidden {
				if old != "" {
					v = strings.ReplaceAll(v, old, "[Private context]")
				}
			}
			return v
		}
		return value
	}
	out, err := json.Marshal(scrub(body))
	if err != nil {
		return nil
	}
	return out
}

// ShownSpans keeps activity timing and fixed operation labels while omitting
// private execution provenance from historical error details after a move.
func (p *Platform) ShownSpans(who auth.Principal, spans []journal.Span) []journal.Span {
	out := make([]journal.Span, len(spans))
	copy(out, spans)
	for i, span := range out {
		run, err := p.Runs.Get(who.Tenant, span.RunID)
		if err != nil {
			continue
		}
		th, err := p.Threads.Get(who.Tenant, run.Thread)
		if err != nil || th.Moves == 0 {
			continue
		}
		hidden := append([]string{run.Project}, run.Within...)
		hidden = append(hidden, runs.SourcesOf(wire.Meta(run.Tag()))...)
		for _, old := range hidden {
			if old != "" {
				out[i].Name = strings.ReplaceAll(out[i].Name, old, "[Private context]")
				out[i].Error = strings.ReplaceAll(out[i].Error, old, "[Private context]")
			}
		}
	}
	return out
}
