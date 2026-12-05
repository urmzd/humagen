package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	flowjournal "github.com/urmzd/saige/orchestration/journal"

	"github.com/urmzd/humagen/internal/wire"
)

func TestRunRequestIsJournaledOnceWithoutPublishingTheRawMessage(t *testing.T) {
	f := newFixture(t)
	const tenant = "acme"
	const text = "Please check the ingress journal"
	tok := f.machine(t, tenant, "humagen:agents:write", "humagen:runs:read", "humagen:runs:write")
	if res, body := f.do(t, nil, "POST", "/api/agents", tok, helperSpec); res.StatusCode != http.StatusCreated {
		t.Fatalf("create agent = %d %v", res.StatusCode, body)
	}
	res, next := openStream(t, f, tok, "", 10*time.Second)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("run stream = %d", res.StatusCode)
	}
	res, run := f.do(t, nil, "POST", "/api/runs", tok, `{"agent":"helper","text":"`+text+`"}`)
	id, _ := run["id"].(string)
	if res.StatusCode != http.StatusAccepted || id == "" {
		t.Fatalf("create run = %d %v", res.StatusCode, run)
	}

	var finished bool
	for e, ok := next(); ok; e, ok = next() {
		kind, _ := e["type"].(string)
		if e["run"] != id || wire.IsJournalMessage(kind) {
			t.Fatalf("unexpected public stream event: %v", e)
		}
		if kind == event.TypeCompleted {
			finished = true
			break
		}
	}
	if !finished {
		t.Fatal("the public stream did not send the legacy completion")
	}

	var held []event.Envelope
	var legacy event.Completed
	var typedCompleted bool
	deadline := time.Now().Add(10 * time.Second)
	for (legacy.Text == "" || !typedCompleted) && time.Now().Before(deadline) {
		var err error
		held, err = f.p.Journal.Events(tenant, []string{id})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range held {
			switch b := e.Data.(type) {
			case event.Completed:
				legacy = b
			case event.Message:
				phase, _ := b.Status()
				typedCompleted = typedCompleted || phase == string(types.RunCompleted)
			}
		}
		if legacy.Text == "" || !typedCompleted {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if legacy.Text == "" || !typedCompleted {
		t.Fatalf("journal completion: legacy=%v, typed=%v", legacy.Text != "", typedCompleted)
	}
	requests := 0
	for _, e := range held {
		b, ok := e.Data.(event.Message)
		if !ok || b.Role != string(types.RoleUser) || len(b.Parent) > 0 {
			continue
		}
		m, err := flowjournal.DecodeMessage(b)
		if err != nil || types.VisibilityOf(m) != types.VisibilityExternal || types.TextOf(m) != text {
			t.Fatalf("journal request = %+v, %v", m, err)
		}
		requests++
	}
	if requests != 1 {
		t.Fatalf("journal holds %d root user messages, want one", requests)
	}
	if answer, err := f.p.Journal.RunAnswer(tenant, id); err != nil || strings.TrimSpace(answer) != strings.TrimSpace(legacy.Text) {
		t.Fatalf("journal answer = %q, %v, want %q", answer, err, legacy.Text)
	}

	res, replay := f.do(t, nil, "GET", "/api/runs/"+id+"/events", tok, "")
	events, _ := replay["events"].([]any)
	if res.StatusCode != http.StatusOK || replay["complete"] != true || len(events) < 2 ||
		events[0].(map[string]any)["type"] != event.TypeAccepted ||
		events[len(events)-1].(map[string]any)["type"] != event.TypeCompleted {
		t.Fatalf("public replay = %d %v", res.StatusCode, replay)
	}
	for _, raw := range events {
		if kind, _ := raw.(map[string]any)["type"].(string); wire.IsJournalMessage(kind) {
			t.Fatalf("public replay included %s", kind)
		}
	}
	res, search := f.do(t, nil, "GET", "/api/journal?run="+id+"&type="+event.TypeMessage, tok, "")
	entries, ok := search["entries"].([]any)
	if res.StatusCode != http.StatusOK || !ok || len(entries) != 0 {
		t.Fatalf("public journal filter exposed raw messages: %d %v", res.StatusCode, search)
	}
}
