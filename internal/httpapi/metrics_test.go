package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/metrics"
)

// Every request the server answers is counted by the pattern that routed
// it, refusals among them, and its caller is told the server's time. The
// cross-origin check and the header wrapper sit between the count and the
// routes, so this pins that the pattern still reaches the count.
func TestTheServerCountsEachRequestByItsRoute(t *testing.T) {
	f := newFixture(t)
	counted := metrics.New()
	h := (&Server{P: f.p, Authn: f.authn, Log: slog.New(slog.DiscardHandler), Metrics: counted}).Handler()
	for _, path := range []string{"/healthz", "/api/runs/r-one", "/api/runs/r-two", "/api/no-such-route"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if !strings.HasPrefix(w.Header().Get("Server-Timing"), "app;dur=") {
			t.Errorf("%s: Server-Timing = %q", path, w.Header().Get("Server-Timing"))
		}
	}
	w := httptest.NewRecorder()
	counted.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, _ := io.ReadAll(w.Body)
	for _, want := range []string{
		`humagen_http_requests_total{code="200",route="GET /healthz"} 1`,
		`humagen_http_requests_total{code="401",route="GET /api/runs/{id}"} 2`,
		`humagen_http_requests_total{code="404",route="/api/"} 1`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics lack %s", want)
		}
	}
	if strings.Contains(string(body), "r-one") {
		t.Error("a path's id became a label")
	}
}
