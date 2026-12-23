package httpapi

import (
	"net/http"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
)

func TestAgentScopeAPI(t *testing.T) {
	f := newFixtureWith(t, platform.Config{})
	admin := f.machineAs(t, "admin", "acme", everything...)
	want(t, f, admin, "POST", "/api/projects", `{"name":"Field"}`, http.StatusCreated)
	want(t, f, admin, "POST", "/api/agents", helperSpec, http.StatusCreated)
	const path = "/api/agents/helper/home"
	got := want(t, f, admin, "PUT", path, `{"scope":"project","project":"Field"}`, http.StatusOK)
	if got["scope"] != "project" || got["home"] != "Field" {
		t.Fatal(got)
	}
	want(t, f, admin, "PUT", path, `{"scope":"workspace"}`, http.StatusForbidden)
	want(t, f, admin, "PUT", path, `{"scope":"session","project":"Field","session":"missing"}`, http.StatusNotFound)
	want(t, f, admin, "PUT", path, `{"scope":"workspace","approve_expansion":true}`, http.StatusOK)
	list := want(t, f, admin, "GET", "/api/agents", "", http.StatusOK)
	if list["scopes"].(map[string]any)["helper"] != "workspace" {
		t.Fatal(list["scopes"])
	}
}
