package httpapi

import (
	"fmt"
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

func TestAgentScopeAPIOnlyShowsReadableSessions(t *testing.T) {
	f := newFixtureWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	admin := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	want(t, f, admin, "POST", "/api/projects", `{"name":"Field"}`, 201)
	want(t, f, admin, "POST", "/api/agents", helperSpec, 201)
	root := want(t, f, admin, "POST", "/api/sessions", `{"agent":"humagen","project":"Field","text":"Plan release"}`, 201)["id"].(string)
	want(t, f, admin, "PUT", "/api/agents/helper/home", fmt.Sprintf(`{"scope":"session","project":"Field","session":%q}`, root), 200)
	reader := f.machineAs(t, "admin", "acme", "humagen:agents:read", "humagen:projects:read", "humagen:projects:govern")
	for token, expected := range map[string]string{admin: root, reader: ""} {
		list := want(t, f, token, "GET", "/api/agents", "", 200)
		if list["scopes"].(map[string]any)["helper"] != "session" {
			t.Fatal("expected a visible session-scoped agent")
		}
		got, _ := list["scope_sessions"].(map[string]any)["helper"].(string)
		if got != expected {
			t.Fatalf("got session %q, want %q", got, expected)
		}
	}
}
