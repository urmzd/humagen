package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/prefs"
)

// Set up asks for a name only where the person has none of their own: under
// development sign-in, offering the name git gives on the server, or where
// sign-in gave none. A name from an identity provider is kept, and a display
// name once saved ends the question.
func TestMeAsksForANameOnlyWhereThePersonHasNone(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	dev := auth.Principal{Subject: "dev", Tenant: "acme", Kind: auth.User, Name: "Developer", Roles: []auth.Role{auth.Admin}}
	s := &Server{P: p, Authn: &Authn{Dev: &dev, DevName: "Rowan Vale"}, Log: slog.New(slog.DiscardHandler)}
	h := s.Handler()
	me := func(who auth.Principal) map[string]any {
		t.Helper()
		code, body := dispatch(t.Context(), h, who, "GET", "/api/me", nil, nil)
		if code != http.StatusOK {
			t.Fatalf("GET /api/me = %d %s", code, body)
		}
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := me(dev)
	if got["ask_name"] != true || got["suggested_name"] != "Rowan Vale" {
		t.Fatalf("development sign-in: ask_name %v, suggested_name %v", got["ask_name"], got["suggested_name"])
	}
	named := auth.Principal{Subject: "okta|00u-ada", Tenant: "acme", Kind: auth.User, Name: "Ada", Roles: []auth.Role{auth.Viewer}}
	if got := me(named); got["ask_name"] != nil || got["suggested_name"] != nil {
		t.Fatalf("a name from the identity provider was asked again: %v", got)
	}
	unnamed := auth.Principal{Subject: "okta|00u-kit", Tenant: "acme", Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	if got := me(unnamed); got["ask_name"] != true || got["suggested_name"] != nil {
		t.Fatalf("a sign-in with no name: ask_name %v, suggested_name %v; git's name is offered to the developer alone", got["ask_name"], got["suggested_name"])
	}

	keep := prefs.Defaults()
	keep.DisplayName = "Rowan"
	if _, err := p.SavePreferences(dev, keep); err != nil {
		t.Fatal(err)
	}
	if got := me(dev); got["ask_name"] != nil || got["suggested_name"] != nil {
		t.Fatalf("a saved display name was asked again: %v", got)
	}
}
