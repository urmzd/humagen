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

// A signed-in browser's report lands in the server's metrics by page name,
// a report with no page or an unknown field is refused, and nobody signed
// out may report.
func TestABrowserReportsItsMeasurements(t *testing.T) {
	f := newFixture(t)
	counted := metrics.New()
	srv := httptest.NewServer((&Server{P: f.p, Authn: f.authn, Log: slog.New(slog.DiscardHandler), Metrics: counted}).Handler())
	defer srv.Close()
	tok := f.person(t, "acme", "ana", "Ana", "humagen-viewers")
	post := func(bearer, body string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/vitals", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		return res.StatusCode
	}
	if code := post(tok, `{"page":"message","lcp_ms":900,"screen_change_ms":340,"interactions":4,"slow_interactions_ms":[120],"api_requests":58,"api_ms":4800,"api_server_ms":1200}`); code != http.StatusNoContent {
		t.Fatalf("a report = %d, want 204", code)
	}
	for body, want := range map[string]int{
		`{"interactions":4}`:                    http.StatusBadRequest,
		`{"page":"/messages/s_1"}`:              http.StatusBadRequest,
		`{"page":"message","subject":"ana"}`:    http.StatusBadRequest,
		`{"page":"message","interactions":"4"}`: http.StatusBadRequest,
	} {
		if code := post(tok, body); code != want {
			t.Errorf("%s = %d, want %d", body, code, want)
		}
	}
	if code := post("", `{"page":"message"}`); code != http.StatusUnauthorized {
		t.Errorf("signed out = %d, want 401", code)
	}
	w := httptest.NewRecorder()
	counted.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	text, _ := io.ReadAll(w.Body)
	for _, want := range []string{
		"humagen_web_reports_total 1",
		`humagen_web_interactions_total{page="message"} 4`,
		`humagen_web_screen_change_seconds_count{page="message"} 1`,
		`humagen_web_load_seconds_count{mark="lcp",page="message"} 1`,
		"humagen_web_api_requests_total 58",
		"humagen_web_api_server_seconds_total 1.2",
		`humagen_http_requests_total{code="204",route="POST /api/vitals"} 1`,
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("metrics lack %s", want)
		}
	}
	if strings.Contains(string(text), "ana") || strings.Contains(string(text), "acme") {
		t.Error("a person or a tenant is in the metrics")
	}
}
