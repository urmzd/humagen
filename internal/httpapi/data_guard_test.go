package httpapi

import (
	"net/http"
	"testing"

	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/guardtest"
	"github.com/urmzd/humagen/internal/platform"
)

// An administrator reads and sets the data guard's policy; a member does
// neither, and an address is approved apart from turning its provider on.
func TestAnAdministratorSetsTheDataGuardsPolicy(t *testing.T) {
	m := guardtest.Start(t)
	f := newFixtureWith(t, platform.Config{ProtectedChat: platform.NewProtectedChat(m.Guard, egressscope.For, nil, nil), GuardConsolePolicy: true})
	admin := f.person(t, "acme", "owner", "Owner", "humagen-admins")
	member := f.person(t, "acme", "member", "Member", "humagen-viewers")
	const guard, house = "/api/v1/data-guard", "/api/v1/model-providers/house"
	const open = `{"open_projects":true,"inspect":"secrets"}`
	if g := want(t, f, admin, "GET", "/api/v1/model-providers", "", http.StatusOK)["guard"].(map[string]any); g["configurable"] != true || g["open_projects"] != false || g["inspect"] != "model" {
		t.Fatalf("guard = %v", g)
	}
	if g, ok := want(t, f, member, "GET", "/api/v1/model-providers", "", http.StatusOK)["guard"]; ok {
		t.Fatalf("a member reads %v", g)
	}
	want(t, f, member, "PUT", guard, open, http.StatusForbidden)
	want(t, f, admin, "PUT", guard, `{"open_projects":true,"inspect":"off"}`, http.StatusBadRequest)
	if g := want(t, f, admin, "PUT", guard, open, http.StatusOK); g["open_projects"] != true || g["inspect"] != "secrets" || g["set_by"] == "" {
		t.Fatalf("guard = %v", g)
	}
	want(t, f, admin, "PUT", house, `{"kind":"openai","base_url":"https://models.example/v1"}`, http.StatusOK)
	want(t, f, member, "PATCH", house, `{"guard_approved":true}`, http.StatusForbidden)
	want(t, f, admin, "PATCH", house, `{"guard_approved":true,"enabled":true}`, http.StatusBadRequest)
	want(t, f, admin, "PATCH", house, `{}`, http.StatusBadRequest)
	if p := want(t, f, admin, "PATCH", house, `{"guard_approved":true}`, http.StatusOK); p["guard_approval"] == nil {
		t.Fatalf("provider = %v", p)
	}
	if p := want(t, f, admin, "PATCH", house, `{"guard_approved":false}`, http.StatusOK); p["guard_approval"] != nil {
		t.Fatalf("provider = %v", p)
	}
}
