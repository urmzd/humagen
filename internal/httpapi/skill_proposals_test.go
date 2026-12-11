package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
)

// shareFixture is a workspace where ada owns Field, which holds a published
// skill, bob is a member and vera only reads. root reviews for the
// workspace. It answers the skill's id.
func shareFixture(t *testing.T) (f *fixture, root, ada, bob, vera, skill string) {
	t.Helper()
	f = newFixture(t)
	root = f.person(t, "acme", "root", "Root", "humagen-admins")
	ada = f.person(t, "acme", "ada", "Ada", "humagen-operators")
	bob = f.person(t, "acme", "bob", "Bob", "humagen-operators")
	vera = f.person(t, "acme", "vera", "Vera", "humagen-viewers")
	in := platform.ProjectInput{Name: "Field", Members: []projects.Entry{{Who: projects.Everyone, Role: projects.Viewer}, {Who: "ada", Role: projects.Owner}, {Who: "bob", Role: projects.Member}}}
	if _, err := f.p.CreateProject(t.Context(), "acme", projects.Writer{By: "root", Govern: true}, in); err != nil {
		t.Fatal(err)
	}
	scope := library.Scope{Kind: "project", Project: "Field"}
	d := library.Definition{Skill: projects.Skill{Name: "launch-plan", Description: "Plan a launch", Instructions: "List the launch steps in order."}, Tools: []string{}}
	owner := auth.Principal{Kind: auth.User, Tenant: "acme", Subject: "ada", Roles: []auth.Role{auth.Operator}}
	r, err := f.p.DraftSkill(owner, scope, d, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.p.SkillLibrary.Tested("acme", scope, r.Name, 1, "run-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.SkillLibrary.Publish("acme", "ada", scope, r.Name, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	return f, root, ada, bob, vera, r.ID
}

func TestProposeNeedsProjectsWrite(t *testing.T) {
	f, _, ada, bob, vera, skill := shareFixture(t)
	at := "/api/library/skills/" + skill + "/versions/1/propose"
	if res, out := f.do(t, nil, "POST", at, vera, `{"preview":true}`); res.StatusCode != http.StatusForbidden || out["error"] != "you need projects:write" {
		t.Fatalf("a reader proposed: %d %v", res.StatusCode, out)
	}
	// A member holds projects:write and is refused by the project: only an
	// owner proposes.
	if res, out := f.do(t, nil, "POST", at, bob, `{}`); res.StatusCode != http.StatusForbidden || !strings.Contains(out["error"].(string), "own") {
		t.Fatalf("a member proposed: %d %v", res.StatusCode, out)
	}
	res, check := f.do(t, nil, "POST", at, ada, `{"preview":true}`)
	if res.StatusCode != http.StatusOK || check["blocked"] != false || check["evidence"].(map[string]any)["tested"] != true {
		t.Fatalf("preview = %d %v", res.StatusCode, check)
	}
	if res, out := f.do(t, nil, "POST", at, ada, `{}`); res.StatusCode != http.StatusCreated || out["state"] != "open" || out["by"] != "ada" {
		t.Fatalf("propose = %d %v", res.StatusCode, out)
	}
}

func TestOnlyWorkspaceWritersApprove(t *testing.T) {
	f, root, ada, bob, _, skill := shareFixture(t)
	res, proposal := f.do(t, nil, "POST", "/api/library/skills/"+skill+"/versions/1/propose", ada, `{}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("propose = %d %v", res.StatusCode, proposal)
	}
	at := "/api/library/proposals/" + proposal["id"].(string)
	// The proposer reads it and may not approve it; bob reads none of it.
	if res, out := f.do(t, nil, "GET", at, ada, ""); res.StatusCode != http.StatusOK || out["may_review"] != false {
		t.Fatalf("the proposer reads %d %v", res.StatusCode, out)
	}
	if res, out := f.do(t, nil, "POST", at+"/approve", ada, `{}`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("the proposer approved: %d %v", res.StatusCode, out)
	}
	if res, _ := f.do(t, nil, "POST", at+"/approve", bob, `{}`); res.StatusCode != http.StatusNotFound {
		t.Fatalf("bob approved: %d", res.StatusCode)
	}
	if res, list := f.do(t, nil, "GET", "/api/library/proposals", root, ""); res.StatusCode != http.StatusOK || list["may_review"] != true || len(list["proposals"].([]any)) != 1 {
		t.Fatalf("root lists %d %v", res.StatusCode, list)
	}
	res, approved := f.do(t, nil, "POST", at+"/approve", root, `{}`)
	if res.StatusCode != http.StatusOK || approved["state"] != "approved" {
		t.Fatalf("root approved: %d %v", res.StatusCode, approved)
	}
	draft := approved["draft"].(map[string]any)
	res, read := f.do(t, nil, "GET", "/api/library/skills/"+draft["id"].(string), root, "")
	revisions, _ := read["revisions"].([]any)
	if res.StatusCode != http.StatusOK || len(revisions) != 1 || revisions[0].(map[string]any)["published_at"] != nil {
		t.Fatalf("the workspace draft = %d %v", res.StatusCode, read)
	}
	if from := revisions[0].(map[string]any)["from"].(map[string]any); from["proposal"] != proposal["id"] || from["name"] != "launch-plan" {
		t.Fatalf("the draft is from %v", from)
	}
}

func TestDeclineTellsTheProposer(t *testing.T) {
	f, root, ada, _, _, skill := shareFixture(t)
	_, proposal := f.do(t, nil, "POST", "/api/library/skills/"+skill+"/versions/1/propose", ada, `{}`)
	at := "/api/library/proposals/" + proposal["id"].(string) + "/decline"
	if res, _ := f.do(t, nil, "POST", at, root, `{"reason":"`+strings.Repeat("x", 301)+`"}`); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("a reason past 300 characters = %d", res.StatusCode)
	}
	res, declined := f.do(t, nil, "POST", at, root, `{"reason":"It names one customer's process."}`)
	if res.StatusCode != http.StatusOK || declined["state"] != "declined" || declined["reason"] != "It names one customer's process." {
		t.Fatalf("decline = %d %v", res.StatusCode, declined)
	}
	res, inbox := f.do(t, nil, "GET", "/api/inbox", ada, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("inbox = %d", res.StatusCode)
	}
	var told []map[string]any
	for _, m := range inbox["messages"].([]any) {
		if msg := m.(map[string]any); strings.Contains(msg["subject"].(string), "launch-plan was not added to the workspace") {
			told = append(told, msg)
		}
	}
	if len(told) != 1 {
		t.Fatalf("ada was told %d times: %v", len(told), subjects(inbox))
	}
	parts := told[0]["parts"].([]any)
	if !slices.ContainsFunc(parts, func(p any) bool {
		return strings.Contains(p.(map[string]any)["text"].(string), "It names one customer's process.")
	}) {
		t.Fatalf("the message does not carry the reason: %v", parts)
	}
	// The workspace holds no revision of it.
	if res, list := f.do(t, nil, "GET", "/api/library/skills?scope=workspace", root, ""); res.StatusCode != http.StatusOK || len(list["skills"].([]any)) != 0 {
		t.Fatalf("workspace skills after a decline: %v", list)
	}
	// root's inbox holds none of it: it is ada's.
	_, theirs := f.do(t, nil, "GET", "/api/inbox", root, "")
	if slices.ContainsFunc(subjects(theirs), func(s string) bool { return strings.Contains(s, "launch-plan") }) {
		t.Fatalf("root was told: %v", subjects(theirs))
	}
}
