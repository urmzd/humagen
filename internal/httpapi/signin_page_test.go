package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/branding"
	"github.com/urmzd/humagen/pkg/spec"
)

func TestTheSignInPagesWearTheDeploymentsBranding(t *testing.T) {
	show := func(set *branding.Set, dir string) string {
		w := httptest.NewRecorder()
		(&Authn{look: newSignInLook(set, dir)}).showSignInPage(w, 200, signInPage{Title: "Enter your code", Email: &emailPage{To: "ada@acme.com"}})
		return w.Body.String()
	}
	web := t.TempDir()
	font := filepath.Join(web, "assets", "ibm-plex-sans-latin-wght-normal-Ivp_-1.woff2")
	if err := os.MkdirAll(filepath.Dir(font), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(font, []byte("font"), 0o600); err != nil {
		t.Fatal(err)
	}
	ours := show(nil, web)
	for _, want := range []string{"<title>Enter your code | Humagen</title>", `<svg class="mark"`, `src: url("/assets/ibm-plex-sans-latin-wght-normal-Ivp_-1.woff2")`} {
		if !strings.Contains(ours, want) {
			t.Errorf("Humagen's own page lacks %s:\n%s", want, ours)
		}
	}
	if strings.Contains(ours, "/branding/logo") || strings.Contains(show(nil, ""), "@font-face") {
		t.Error("a page names a logo or a font the server does not serve")
	}

	b := branding.Default()
	b.Name, b.LogoAlt, b.Logo, b.LogoDark = `Acme <AI>`, "Acme", &branding.Asset{}, &branding.Asset{}
	b.CSS = `:root:root { --font-aui-sans: "Acme Sans"; }`
	b.Spec.Palette = &spec.Palette{Surface: &spec.Pair{Light: "#fffbf5", Dark: "#101418"}, Text: &spec.Pair{Light: "#221100"}}
	acme := show(&branding.Set{System: b}, "")
	for _, want := range []string{
		"| Acme &lt;AI&gt;</title>", `src="/branding/logo" alt="Acme"`, `srcset="/branding/logo/dark"`,
		`--font-aui-sans: "Acme Sans"`, "--bg:#fffbf5;", "--fg:#221100;", "{:root{--bg:#101418;}}",
	} {
		if !strings.Contains(acme, want) {
			t.Errorf("Acme's page lacks %s:\n%s", want, acme)
		}
	}
	if strings.Contains(acme, "<svg") {
		t.Error("Humagen's mark is drawn for a deployment with a logo of its own")
	}
}
