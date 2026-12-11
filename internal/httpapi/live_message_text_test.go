package httpapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/bus"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	sdkjournal "github.com/urmzd/humagen-sdk/orchestration/journal"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestLiveSSEProjectsOnlyCertifiedOwnTextAndKeepsResumeCursor(t *testing.T) {
	broker := bus.NewMemory()
	f := newFixtureWith(t, platform.Config{Bus: broker})
	actor := f.machine(t, "acme", everything...)
	now := time.Now().UTC()
	tag := wire.NewEvent(wire.Raise{ID: "typed-stream", Tenant: "acme", Agent: "helper", Origin: runs.OriginAPI, At: now})
	run := runtime.RunID(tag.Tenant, tag.ID)
	if err := f.p.Runs.Record(run, tag, 1); err != nil {
		t.Fatal(err)
	}
	publish := func(seq uint64, body event.Body) {
		t.Helper()
		e := event.Envelope{
			ID: fmt.Sprintf("%s:%d", run, seq), Source: "orchestration://run/" + run, Channel: tag.Channel, Type: body.Type(),
			Time: now.Add(time.Duration(seq)), Tenant: tag.Tenant, Run: run, Agent: tag.Agent, Seq: seq, Data: body,
		}
		if err := broker.Publish(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	delta := func(d sdktypes.Delta, proof event.TextProvenance, twin uint64) event.MessageDelta {
		t.Helper()
		b, err := sdkjournal.EncodeDelta(d)
		if err != nil {
			t.Fatal(err)
		}
		b.TextProvenance, b.LegacyTextSeq = proof, twin
		return b
	}
	path := "?" + url.Values{"run": {run}, "type": {event.TypeText}}.Encode()
	_, next := openStream(t, f, actor, path, 6*time.Second)
	publish(10, event.Text{Text: "same words"})
	publish(11, delta(sdktypes.PartDelta{Index: 0, Text: "same words"}, event.TextTwin, 10))
	publish(12, delta(sdktypes.PartDelta{Index: 0, Text: "unknown producer"}, "", 0))
	bad := delta(sdktypes.PartDelta{Index: 0, Text: "unvalidated"}, event.TextSole, 0)
	bad.Data = json.RawMessage(`{"index":0,"text":"unvalidated","args":"private"}`)
	publish(13, bad)
	publish(14, delta(sdktypes.ToolExecDelta{ToolCallID: "nested", Inner: sdktypes.PartDelta{Index: 0, Text: "nested"}}, event.TextSole, 0))
	publish(15, delta(sdktypes.PartDelta{Index: 0, Text: "same words"}, event.TextSole, 0))
	assertText := func(next func() (map[string]any, bool), seq int) {
		t.Helper()
		e, open := next()
		if !open || e["seq"] != float64(seq) || e["id"] != fmt.Sprintf("%s:%d", run, seq) || e["type"] != event.TypeText {
			t.Fatalf("event %d = %v", seq, e)
		}
		data := obj(e["data"])
		if len(data) != 1 || data["text"] != "same words" {
			t.Fatalf("text public projection = %v", data)
		}
	}
	assertText(next, 10)
	assertText(next, 15)
	_, resumed := openStream(t, f, actor, path+"&from=10", 6*time.Second)
	assertText(resumed, 15)

	// Asking for a raw message family does not grant access to it.
	rawPath := "?" + url.Values{"run": {run}, "type": {"run.message", event.TypeCompleted}}.Encode()
	_, raw := openStream(t, f, actor, rawPath, 6*time.Second)
	publish(16, event.Completed{Text: "done"})
	if e, open := raw(); !open || e["type"] != event.TypeCompleted {
		t.Fatalf("raw message filter returned %v", e)
	}
}
