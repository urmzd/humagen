package journal

import (
	"encoding/json"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/event"
)

// The journal holds rows written before the Humagen rename: types such as
// fiber.turn.agent.v2, agents such as fiber-github-reviewer-v3, and errors
// that name the old Go packages. They are never rewritten. Such a row still
// reads, by run, by query and as a trace, with its type and data as stored.
func TestAJournalRowFromBeforeTheRenameStillLoads(t *testing.T) {
	data := `{"error":"github.com/urmzd/fiber/pkg/runtime: turn failed"}`
	raw := []byte(`{"id":"e1","source":"github:acme","type":"fiber.turn.agent.v2","channel":"github://urmzd/humagen","time":"2026-11-01T00:00:00Z","hops":0,"tenant":"acme","run":"r1","seq":1,"agent":"fiber-github-reviewer-v3","version":"3.0.0","data":` + data + `}`)
	var e event.Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	j := New(0)
	byTime, byRun := keys(e, raw)
	if err := j.append("acme", byTime, byRun, stored{Event: raw, Origin: "github"}); err != nil {
		t.Fatal(err)
	}

	got := events(t, j, "acme", "r1")
	if len(got) != 1 || got[0].Type != "fiber.turn.agent.v2" || got[0].Agent != "fiber-github-reviewer-v3" {
		t.Fatalf("events = %+v", got)
	}
	if u, ok := got[0].Data.(event.Unknown); !ok || string(u.Raw) != data {
		t.Fatalf("data = %#v, want the stored bytes", got[0].Data)
	}

	entries := query(t, j, Query{Tenant: "acme", Type: "fiber.turn"})
	if len(entries) != 1 || entries[0].Type != "fiber.turn.agent.v2" || entries[0].Origin != "github" || entries[0].Rev != 3 {
		t.Fatalf("query = %+v", entries)
	}
	traced(t, j, "acme", "r1")
}
