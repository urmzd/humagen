package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// seedFailedTurn records a failed turn in a new thread of project, acting
// for person ("" for nobody).
func seedFailedTurn(t *testing.T, f *fixture, project, id, person string, visibility threads.Visibility) string {
	t.Helper()
	at := time.Now()
	th, _, err := f.p.Threads.Start("acme", threads.Thread{
		Project: project, Channel: "general", Title: id, Visibility: visibility,
	}, threads.Message{By: "owner", Text: id}, at)
	if err != nil {
		t.Fatal(err)
	}
	actor := event.Actor{ID: "app", Bot: true}
	if person != "" {
		actor = event.Actor{ID: person, User: person}
	}
	tag := wire.NewEvent(wire.Raise{
		ID: id, Tenant: "acme", Agent: "helper", Origin: runs.OriginAPI, At: at, Actor: actor,
		Text: id, Context: map[string]string{runs.MetaThread: th.ID, runs.MetaProject: project},
	})
	if err := f.p.Runs.Record(id, tag, 1); err != nil {
		t.Fatal(err)
	}
	f.p.Runs.End("acme", id, runs.Failed, "", "durable: max attempts exhausted: provider anthropic (model m, status 404): not found", at.Add(time.Second))
	return th.ID
}

func TestAFailedTurnIsReportedOnceAsABugInItsProjectsActionItems(t *testing.T) {
	f := newFixture(t)
	owner := f.machineAs(t, "owner", "acme", everything...)
	reader := f.machineAs(t, "reader", "acme", "humagen:projects:read", "humagen:runs:read")
	want(t, f, owner, "POST", "/api/agents", helperSpec, http.StatusCreated)
	want(t, f, owner, "POST", "/api/projects", `{"name":"Launch"}`, http.StatusCreated)
	shared := seedFailedTurn(t, f, "Launch", "failed-shared", "owner", threads.Shared)
	seedFailedTurn(t, f, "Launch", "failed-private", "owner", threads.Private)
	seedProjectAction(t, f, "Launch", "owner", "done-launch", threads.Shared, "Write the launch checklist.")

	body := `{"summary":"Anthropic has no model named m.","note":"Happens on every launch email.","details":"Run: failed-shared"}`
	first := want(t, f, reader, "POST", "/api/runs/failed-shared/report", body, http.StatusCreated)
	if first["kind"] != "bug" || first["thread"] != shared || first["note"] != "Happens on every launch email." || first["reported_by"] == "" {
		t.Fatalf("reported = %v", first)
	}
	// A second report is the first one: the run is one bug.
	again := want(t, f, owner, "POST", "/api/runs/failed-shared/report", `{"summary":"Again."}`, http.StatusOK)
	if again["id"] != first["id"] || again["text"] != "Anthropic has no model named m." {
		t.Fatalf("second report = %v, first = %v", again, first)
	}
	// Only a failed run is a bug, and a report keeps to its bounds.
	want(t, f, owner, "POST", "/api/runs/done-launch/report", `{"summary":"x"}`, http.StatusBadRequest)
	want(t, f, owner, "POST", "/api/runs/failed-private/report", `{"summary":""}`, http.StatusBadRequest)
	want(t, f, owner, "POST", "/api/runs/failed-private/report", `{"summary":"Private failure."}`, http.StatusCreated)

	// The reader sees the shared bug beside the next action, never the private one.
	items := want(t, f, reader, "GET", "/api/projects/Launch/action-items", "", http.StatusOK)["items"].([]any)
	kinds := map[string]string{}
	for _, it := range items {
		item := it.(map[string]any)
		kinds[item["source_run"].(string)] = item["kind"].(string)
	}
	if kinds["failed-shared"] != "bug" || kinds["done-launch"] != "next_action" || kinds["failed-private"] != "" {
		t.Fatalf("reader's action items = %v", kinds)
	}
	// Its record says it was reported, to anyone who may read the run.
	if r := want(t, f, reader, "GET", "/api/runs/failed-shared", "", http.StatusOK)["report"].(map[string]any); r["summary"] != "Anthropic has no model named m." {
		t.Fatalf("run report = %v", r)
	}
	closePath := "/api/projects/Launch/action-items/failed-shared/close"
	want(t, f, reader, "POST", closePath, "", http.StatusForbidden)
	want(t, f, owner, "POST", closePath, "", http.StatusNoContent)
	want(t, f, owner, "POST", closePath, "", http.StatusNoContent)
	closed := want(t, f, owner, "POST", "/api/runs/failed-shared/report", body, http.StatusOK)
	if closed["state"] != "result" || closed["text"] != first["text"] {
		t.Fatalf("report after closure = %v", closed)
	}
}

func TestAFailedTurnIsRetriedInItsConversationOnlyByWhomTheInboxAllows(t *testing.T) {
	f := newFixture(t)
	owner := f.machineAs(t, "owner", "acme", everything...)
	member := f.machineAs(t, "member", "acme", everything...)
	reader := f.machineAs(t, "reader", "acme", "humagen:projects:read", "humagen:runs:read")
	want(t, f, owner, "POST", "/api/agents", helperSpec, http.StatusCreated)
	want(t, f, owner, "POST", "/api/projects", `{"name":"Launch"}`, http.StatusCreated)
	seedFailedTurn(t, f, "Launch", "failed-owners", "owner", threads.Shared)
	seedProjectAction(t, f, "Launch", "owner", "done-launch", threads.Shared, "Write the launch checklist.")

	// Retry starts runs: runs:read alone is refused before anything is read.
	want(t, f, reader, "POST", "/api/runs/failed-owners/retry", "", http.StatusForbidden)
	// A turn that acted for a person is theirs alone to ask again.
	want(t, f, member, "POST", "/api/runs/failed-owners/retry", "", http.StatusForbidden)
	// Only a failed turn is asked again.
	want(t, f, owner, "POST", "/api/runs/done-launch/retry", "", http.StatusBadRequest)
	// Another workspace's run, or one that does not exist, is not found.
	want(t, f, owner, "POST", "/api/runs/nope/retry", "", http.StatusNotFound)
}
