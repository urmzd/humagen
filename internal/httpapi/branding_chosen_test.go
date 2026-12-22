package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/join"
)

// brandAs is a server on the fixture's branding whose caller holds role, and
// a call to it.
func brandAs(t *testing.T) func(role auth.Role, tenant, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	brand := fixtureBranding(t)
	p, err := platform.New(platform.Config{
		Workspace: t.TempDir(), Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4},
		Router: func(string) join.Asker { return join.Words },
	})
	if err != nil {
		t.Fatal(err)
	}
	return func(role auth.Role, tenant, method, path, body string) *httptest.ResponseRecorder {
		who := &auth.Principal{Subject: "ada", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{role}}
		s := &Server{P: p, Authn: &Authn{Dev: who}, Log: slog.New(slog.DiscardHandler), Branding: brand}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
}

func TestOnlyOwnersChangeBranding(t *testing.T) {
	do := brandAs(t)
	for _, role := range []auth.Role{auth.Viewer, auth.Operator, auth.Manager} {
		for _, c := range [][3]string{
			{"PUT", "/api/v1/branding", `{"name":"Mine","accent_light":"","accent_dark":""}`},
			{"PUT", "/api/v1/branding/logos/logo", brandingSVG},
			{"DELETE", "/api/v1/branding/logos/logo", ""},
		} {
			if w := do(role, "acme", c[0], c[1], c[2]); w.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", role, c[0], c[1], w.Code)
			}
		}
	}
}

func TestOwnersBrandTheirWorkspace(t *testing.T) {
	do := brandAs(t)
	read := func(tenant string) map[string]any {
		t.Helper()
		var v map[string]any
		if err := json.Unmarshal(do(auth.Viewer, tenant, "GET", "/api/v1/branding", "").Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if w := do(auth.Admin, "acme", "PUT", "/api/v1/branding", `{"name":"Acme Labs","accent_light":"#1a5fb4","accent_dark":""}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	v := read("acme")
	if v["name"] != "Acme Labs" || v["wordmark"] != "Acme Labs" || v["title"] != "Acme Labs" {
		t.Fatalf("the name: %v", v)
	}
	// The accent changes in the theme it was given for, and the file's
	// stands in the other, with the file's typeface.
	style, _ := v["style"].(string)
	css := do(auth.Viewer, "acme", "GET", style, "").Body.String()
	for _, want := range []string{"#1a5fb4", "#f06292", "/api/v1/branding/fonts/0.woff2"} {
		if !strings.Contains(css, want) {
			t.Errorf("the stylesheet lacks %s:\n%s", want, css)
		}
	}
	if strings.Contains(css, "#c2185b") {
		t.Error("the file's light accent is still there")
	}
	// Another workspace is not touched.
	if v := read("globex"); v["name"] == "Acme Labs" {
		t.Fatalf("another workspace: %v", v)
	}
	// Empty goes back to the file's own.
	do(auth.Admin, "acme", "PUT", "/api/v1/branding", `{"name":"","accent_light":"","accent_dark":""}`)
	if v := read("acme"); v["name"] != "Acme" {
		t.Fatalf("cleared: %v", v)
	}
}

func TestAnUploadedLogoReplacesTheFiles(t *testing.T) {
	do := brandAs(t)
	const png = "\x89PNG\r\n\x1a\n the new mark"
	view := func(w *httptest.ResponseRecorder) (v map[string]any) {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if w := do(auth.Admin, "acme", "PUT", "/api/v1/branding/logos/logo-dark", png); w.Code != http.StatusBadRequest {
		t.Fatalf("a dark variant with no logo uploaded: %d", w.Code)
	}
	v := view(do(auth.Admin, "acme", "PUT", "/api/v1/branding/logos/logo", png))
	// The file's dark logo is of the old mark, so it goes too.
	if v["logo_dark"] != nil || v["logo_vector"] != false {
		t.Fatalf("%v", v)
	}
	w := do(auth.Viewer, "acme", "GET", v["logo"].(string), "")
	if w.Body.String() != png || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%q %q", w.Header().Get("Content-Type"), w.Body)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("an uploaded logo opened as a page: %q", csp)
	}
	if v := view(do(auth.Admin, "acme", "PUT", "/api/v1/branding/logos/logo-dark", brandingDarkSVG)); v["logo_dark"] == nil || v["logo_dark_vector"] != true {
		t.Fatalf("%v", v)
	}
	// Removing the logo takes its dark variant, and the files' come back.
	v = view(do(auth.Admin, "acme", "DELETE", "/api/v1/branding/logos/logo", ""))
	if got := do(auth.Viewer, "acme", "GET", v["logo"].(string), "").Body.String(); got != brandingSVG {
		t.Fatalf("the file's logo: %q", got)
	}
	if got := do(auth.Viewer, "acme", "GET", v["logo_dark"].(string), "").Body.String(); got != brandingDarkSVG {
		t.Fatalf("the file's dark logo: %q", got)
	}
}

func TestALogoThatIsNotAnImageIsRefused(t *testing.T) {
	do := brandAs(t)
	for name, body := range map[string]string{
		"empty":            "",
		"text":             "hello",
		"a page":           "<!doctype html><svg></svg>",
		"an SVG's script":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"an SVG's handler": `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`,
		"too large":        "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 512<<10),
	} {
		if w := do(auth.Admin, "acme", "PUT", "/api/v1/branding/logos/logo", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	for _, name := range []string{"<b>", strings.Repeat("a", 81)} {
		b, _ := json.Marshal(map[string]string{"name": name, "accent_light": "", "accent_dark": ""})
		if w := do(auth.Admin, "acme", "PUT", "/api/v1/branding", string(b)); w.Code != http.StatusBadRequest {
			t.Errorf("the name %q: %d", name, w.Code)
		}
	}
}

func TestAnAccentNobodyCouldReadIsRefused(t *testing.T) {
	do := brandAs(t)
	for theme, body := range map[string]string{
		"light": `{"name":"","accent_light":"#fefefe","accent_dark":""}`,
		"dark":  `{"name":"","accent_light":"","accent_dark":"#141414"}`,
	} {
		w := do(auth.Admin, "acme", "PUT", "/api/v1/branding", body)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "contrast") {
			t.Errorf("%s: %d %s", theme, w.Code, w.Body)
		}
	}
}

func TestAnotherWorkspacesLogoIsNeverReached(t *testing.T) {
	do := brandAs(t)
	const png = "\x89PNG\r\n\x1a\n acme's mark"
	if w := do(auth.Admin, "acme", "PUT", "/api/v1/branding/logos/logo", png); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := do(auth.Admin, "globex", "GET", "/api/v1/branding/logo", ""); w.Code != http.StatusNotFound {
		t.Fatalf("another workspace reads it: %d", w.Code)
	}
	do(auth.Admin, "globex", "DELETE", "/api/v1/branding/logos/logo", "")
	do(auth.Admin, "globex", "PUT", "/api/v1/branding/logos/logo", brandingSVG)
	if got := do(auth.Viewer, "acme", "GET", "/api/v1/branding/logo", "").Body.String(); got != png {
		t.Fatalf("another workspace's owner changed it: %q", got)
	}
}
