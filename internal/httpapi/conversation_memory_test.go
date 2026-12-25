package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/threads"
)

// A session's memory is read by whoever reads the session and changed by
// whoever may post in it. Anyone else, in the tenant or out of it, is told
// it does not exist.
func TestASessionsMemoryIsItsReadersAlone(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "ana", "Ana", "humagen-operators")
	bob := f.person(t, "acme", "bob", "Bob", "humagen-operators")
	stranger := f.person(t, "other", "ana", "Ana", "humagen-admins")
	id := "s_" + strings.Repeat("b", 32)
	if _, err := f.p.Threads.Create("acme", threads.Thread{ID: id, Channel: "general", Title: "Private", CreatedBy: "ana", Visibility: threads.Private,
		Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true}},
		Default:      "helper", Agents: []string{"helper"}, Session: &threads.SessionIdentity{Agent: "helper", Parent: "console://private"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	path := "/api/sessions/" + id + "/memory"
	for _, tok := range []string{bob, stranger} {
		want(t, f, tok, "GET", path, "", http.StatusNotFound)
		want(t, f, tok, "POST", path, `{"text":"Leaked."}`, http.StatusNotFound)
	}
	empty := want(t, f, ana, "GET", path, "", http.StatusOK)
	if notes := empty["notes"].([]any); len(notes) != 0 || empty["can_write"] != true {
		t.Fatalf("a new session's memory: %+v", empty)
	}
	want(t, f, ana, "POST", path, `{"text":""}`, http.StatusBadRequest)
	want(t, f, ana, "POST", path, `{"text":"`+strings.Repeat("x", 1001)+`"}`, http.StatusBadRequest)
	note := want(t, f, ana, "POST", path, `{"text":"We chose the blue design.","kind":"decision"}`, http.StatusCreated)
	if note["status"] != "approved" || note["kind"] != "decision" {
		t.Fatalf("a person's note: %+v", note)
	}
	listed := want(t, f, ana, "GET", path, "", http.StatusOK)
	if notes := listed["notes"].([]any); len(notes) != 1 {
		t.Fatalf("the session's notes: %+v", listed)
	}
	nid := note["id"].(string)
	// Corrected by whoever may post there, on the same route as any note: what
	// it is and who wrote it stay.
	want(t, f, bob, "PUT", "/api/v1/sessions/"+id+"/memory/"+nid, `{"text":"Leaked."}`, http.StatusNotFound)
	want(t, f, stranger, "PUT", "/api/v1/sessions/"+id+"/memory/"+nid, `{"text":"Leaked."}`, http.StatusNotFound)
	want(t, f, ana, "PUT", "/api/v1/sessions/"+id+"/memory/"+nid, `{"text":" "}`, http.StatusBadRequest)
	edited := want(t, f, ana, "PUT", "/api/v1/sessions/"+id+"/memory/"+nid, `{"text":"We chose the green design."}`, http.StatusOK)
	if edited["text"] != "We chose the green design." || edited["kind"] != "decision" || edited["status"] != "approved" || edited["id"] != nid || edited["edited_by"] != "ana" {
		t.Fatalf("a corrected note: %+v", edited)
	}
	want(t, f, bob, "DELETE", path+"/"+nid, "", http.StatusNotFound)
	want(t, f, ana, "POST", path+"/approve", `{"ids":["`+nid+`"]}`, http.StatusOK)
	want(t, f, ana, "DELETE", path+"/"+nid, "", http.StatusNoContent)
	want(t, f, ana, "DELETE", path+"/"+nid, "", http.StatusNotFound)
	// The workspace's proposals never list a session's.
	pending := want(t, f, ana, "GET", "/api/memory/pending", "", http.StatusOK)
	if got := pending["proposals"].([]any); len(got) != 0 {
		t.Fatalf("the workspace's proposals: %+v", got)
	}
}
