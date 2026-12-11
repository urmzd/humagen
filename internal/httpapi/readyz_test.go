package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
)

// Clients tell a Humagen server from another process on the port by
// Humagen-Server, and warn about memory storage by Humagen-Storage.
func TestReadinessNamesTheServerAndItsStorage(t *testing.T) {
	for _, backend := range []string{"memory", "postgres"} {
		rec := httptest.NewRecorder()
		(&Server{StateBackend: backend}).readyz(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", backend, rec.Code)
		}
		if got := rec.Header().Get("Humagen-Server"); got != "1" {
			t.Fatalf("%s: Humagen-Server %q, want 1", backend, got)
		}
		if got := rec.Header().Get("Humagen-Storage"); got != backend {
			t.Fatalf("Humagen-Storage %q, want %q", got, backend)
		}
	}
}

func TestReadinessAdvertisesHostWorkdirsOnlyForAnEnabledHostSandbox(t *testing.T) {
	for _, tc := range []struct {
		name             string
		workdirs, onHost bool
		header           string
	}{
		{name: "enabled host sandbox", workdirs: true, onHost: true, header: "1"},
		{name: "disabled host sandbox", onHost: true},
		{name: "enabled container sandbox", workdirs: true},
		{name: "disabled container sandbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := platform.New(platform.Config{
				Workspace: t.TempDir(), HostWorkdirs: tc.workdirs, SandboxOnHost: tc.onHost,
			})
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			(&Server{P: p}).readyz(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if got := rec.Header().Get("Humagen-Host-Workdirs"); got != tc.header {
				t.Fatalf("Humagen-Host-Workdirs %q, want %q", got, tc.header)
			}
		})
	}
}
