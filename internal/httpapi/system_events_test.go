package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The Events page reads every system event with the workspace's choice for
// it, a settings write changes one through events, and an agent that does
// not meet its event's contract is refused with why.
func TestSystemEventsAreReadAndChosenThroughTheSettings(t *testing.T) {
	f := newFixture(t)
	owner := f.machine(t, "acme", everything...)
	want(t, f, owner, "POST", "/api/agents", helperSpec, http.StatusCreated)

	out := want(t, f, owner, "GET", "/api/settings/events", "", http.StatusOK)
	events, _ := out["events"].([]any)
	if len(events) < 6 {
		t.Fatalf("events = %v", out)
	}
	keys := map[string]map[string]any{}
	for _, e := range events {
		m := e.(map[string]any)
		keys[m["key"].(string)] = m
	}
	if keys["call.held"]["default"] != "approver" || keys["session.started"]["switch"] != true {
		t.Fatalf("events = %v", keys)
	}

	// helper answers in no approval schema: it may not hold a held call.
	refused := want(t, f, owner, "PUT", "/api/settings", `{"history":"recent","history_limit":12000,"events":{"call.held":{"agent":"helper"}}}`, http.StatusBadRequest)
	if msg, _ := refused["error"].(string); msg == "" {
		t.Fatalf("refusal = %v", refused)
	}
	saved := want(t, f, owner, "PUT", "/api/settings", `{"history":"recent","history_limit":12000,"events":{"session.started":{"rename":false,"max_length":80},"call.held":{"dispatch":"bus"}}}`, http.StatusOK)
	raw, _ := json.Marshal(saved["events"])
	var got map[string]map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["session.started"]["rename"] != false || got["session.started"]["max_length"] != float64(80) || got["call.held"]["dispatch"] != "bus" {
		t.Fatalf("saved events = %s", raw)
	}
	want(t, f, owner, "PUT", "/api/settings", `{"history":"recent","history_limit":12000,"events":{"session.started":{"max_length":500}}}`, http.StatusBadRequest)
	want(t, f, owner, "PUT", "/api/settings", `{"history":"recent","history_limit":12000,"events":{"maintenance":{"dispatch":"bus"}}}`, http.StatusBadRequest)
}

// Housekeeping lists each default handler and one job's runs, and a dead
// event that is not there answers 404.
func TestHousekeepingIsReadByJob(t *testing.T) {
	f := newFixture(t)
	owner := f.machine(t, "acme", everything...)
	out := want(t, f, owner, "GET", "/api/housekeeping/events", "", http.StatusOK)
	if rows, _ := out["events"].([]any); len(rows) != 5 {
		t.Fatalf("rows = %v", out)
	}
	runs := want(t, f, owner, "GET", "/api/housekeeping/runs?job=approval", "", http.StatusOK)
	if _, ok := runs["runs"].([]any); !ok || runs["next"] != "" {
		t.Fatalf("runs = %v", runs)
	}
	want(t, f, owner, "GET", "/api/housekeeping/runs?job=nothing", "", http.StatusBadRequest)
	want(t, f, owner, "POST", "/api/housekeeping/events/event:call-held~9/retry", "", http.StatusNotFound)
	want(t, f, owner, "POST", "/api/housekeeping/events/not-a-dead-event/retry", "", http.StatusNotFound)
}
