package metrics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// served is a mux behind the middleware, as the API is.
func served(s *Set, log *slog.Logger, routes map[string]http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	for pattern, h := range routes {
		mux.HandleFunc(pattern, h)
	}
	return s.HTTP(log, mux)
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// A request is counted under the pattern that routed it, so the id in its
// path is never a label, and its caller is told how long the server took.
func TestARequestIsCountedByItsRouteNotItsPath(t *testing.T) {
	s := New()
	h := served(s, nil, map[string]http.HandlerFunc{
		"GET /api/runs/{id}": func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("id") == "missing" {
				http.Error(w, "no such run", http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, "twelve bytes")
		},
	})
	for _, id := range []string{"r1", "r2", "missing"} {
		w := get(t, h, "/api/runs/"+id)
		if timing := w.Header().Get("Server-Timing"); !strings.HasPrefix(timing, "app;dur=") {
			t.Fatalf("Server-Timing = %q, want app;dur=<milliseconds>", timing)
		}
	}
	const route = "GET /api/runs/{id}"
	if got := testutil.ToFloat64(s.requests.WithLabelValues(route, "200")); got != 2 {
		t.Errorf("200s = %v, want 2", got)
	}
	if got := testutil.ToFloat64(s.requests.WithLabelValues(route, "404")); got != 1 {
		t.Errorf("404s = %v, want 1", got)
	}
	if got := testutil.ToFloat64(s.sent.WithLabelValues(route)); got != 2*12+float64(len("no such run\n")) {
		t.Errorf("bytes = %v", got)
	}
	if n := testutil.CollectAndCount(s.duration); n != 1 {
		t.Errorf("duration has %d series, want the route's one", n)
	}
	if got := testutil.ToFloat64(s.inFlight); got != 0 {
		t.Errorf("in flight after every answer = %v", got)
	}
	// What no pattern matched has one name of its own.
	get(t, h, "/nowhere/"+strings.Repeat("x", 40))
	if got := testutil.ToFloat64(s.requests.WithLabelValues(unmatched, "404")); got != 1 {
		t.Errorf("unmatched 404s = %v, want 1", got)
	}
}

// A request that takes a second is counted as slow and logged by its route,
// never by its path.
func TestASlowRequestIsCountedAndLoggedByItsRoute(t *testing.T) {
	s := New()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	h := s.HTTP(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = "GET /api/inbox"
		// The clock is the response's: start it a second back.
		w.(*response).start = time.Now().Add(-SlowRequest)
		w.WriteHeader(http.StatusOK)
	}))
	get(t, h, "/api/inbox?secret=1")
	if got := testutil.ToFloat64(s.slow.WithLabelValues("GET /api/inbox")); got != 1 {
		t.Fatalf("slow = %v, want 1", got)
	}
	line := out.String()
	if !strings.Contains(line, "slow request") || !strings.Contains(line, `route="GET /api/inbox"`) || strings.Contains(line, "secret") {
		t.Fatalf("log = %q", line)
	}
}

// An event stream is open for as long as its reader stays, so it is counted
// as open, timed to its headers, and never as slow.
func TestAnEventStreamIsCountedOpenAndTimedToItsHeaders(t *testing.T) {
	s := New()
	opened, leave := make(chan struct{}), make(chan struct{})
	h := served(s, nil, map[string]http.HandlerFunc{
		"GET /api/events": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("flush through the middleware: %v", err)
			}
			w.(*response).start = time.Now().Add(-2 * SlowRequest)
			close(opened)
			<-leave
		},
	})
	done := make(chan struct{})
	go func() { defer close(done); get(t, h, "/api/events") }()
	<-opened
	if got := testutil.ToFloat64(s.streams); got != 1 {
		t.Errorf("open streams = %v, want 1", got)
	}
	close(leave)
	<-done
	if got := testutil.ToFloat64(s.streams); got != 0 {
		t.Errorf("open streams after it closed = %v", got)
	}
	if got := testutil.ToFloat64(s.slow.WithLabelValues("GET /api/events")); got != 0 {
		t.Errorf("a stream was counted as slow")
	}
}

// A nil Set is a server with no metrics: nothing is wrapped and nothing fails.
func TestANilSetCountsNothing(t *testing.T) {
	var s *Set
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	w := get(t, s.HTTP(nil, next), "/")
	if w.Code != http.StatusNoContent || w.Header().Get("Server-Timing") != "" {
		t.Fatalf("nil set changed the answer: %d %v", w.Code, w.Header())
	}
	if s.Tracer("t") != nil {
		t.Fatal("nil set made a tracer")
	}
	s.Pool(nil)
	if w := get(t, s.Handler(), "/metrics"); w.Code != http.StatusNotFound {
		t.Fatalf("nil set served metrics: %d", w.Code)
	}
}

// Statements are counted by verb and table, and those on a namespaced table
// by the namespace they are sent with.
func TestStatementsAreCountedByVerbTableAndNamespace(t *testing.T) {
	s := New()
	tr := s.Tracer("records")
	ctx := context.Background()
	run := func(sql string, err error, args ...any) {
		c := tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: sql, Args: args})
		tr.TraceQueryEnd(c, nil, pgx.TraceQueryEndData{Err: err})
	}
	const lookup = `SELECT value, version FROM records WHERE namespace = $1 AND tenant = $2 AND key = $3`
	run(lookup, nil, "threads", "acme", "t:1")
	run(lookup, pgx.ErrNoRows, "threads", "acme", "t:2")
	run(lookup, nil, "inbox", "acme", "u:1")
	run(`UPDATE "run_queue" AS t SET lease = $1`, errors.New("connection reset"), "not a namespace")
	run("-- ping", nil)

	for _, c := range []struct {
		op, table, namespace string
		want                 float64
	}{
		{"select", "records", "threads", 2},
		{"select", "records", "inbox", 1},
		{"update", "run_queue", "", 1},
		{other, "", "", 1},
	} {
		if got := testutil.ToFloat64(s.stmts.WithLabelValues(c.op, c.table, c.namespace)); got != c.want {
			t.Errorf("%s %s %q = %v, want %v", c.op, c.table, c.namespace, got, c.want)
		}
	}
	// A row that is not there is an answer, not a failure.
	if got := testutil.ToFloat64(s.stmtFails.WithLabelValues("select", "records")); got != 0 {
		t.Errorf("no rows counted as %v failures", got)
	}
	if got := testutil.ToFloat64(s.stmtFails.WithLabelValues("update", "run_queue")); got != 1 {
		t.Errorf("failures = %v, want 1", got)
	}

	// A batch is one round trip: its statements are counted, and it is timed once.
	c := tr.TraceBatchStart(ctx, nil, pgx.TraceBatchStartData{})
	tr.TraceBatchQuery(c, nil, pgx.TraceBatchQueryData{SQL: `INSERT INTO records (namespace) VALUES ($1)`, Args: []any{"threads"}})
	tr.TraceBatchQuery(c, nil, pgx.TraceBatchQueryData{SQL: `INSERT INTO records (namespace) VALUES ($1)`, Args: []any{"threads"}})
	tr.TraceBatchEnd(c, nil, pgx.TraceBatchEndData{})
	if got := testutil.ToFloat64(s.stmts.WithLabelValues("insert", "records", "threads")); got != 2 {
		t.Errorf("batched inserts = %v, want 2", got)
	}
}

// A label taken from data has a bound, so no caller can grow the series
// without limit.
func TestLabelsFromDataAreBounded(t *testing.T) {
	s := New()
	tr := s.Tracer("records")
	ctx := context.Background()
	for i := range maxLabelValues + 50 {
		// A new namespace each time, and a new statement text each time.
		tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{
			SQL:  fmt.Sprintf("SELECT 1 FROM built_%d", i),
			Args: []any{"n"},
		})
		tr.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{
			SQL:  "SELECT 1 FROM records",
			Args: []any{fmt.Sprintf("namespace-%d", i)},
		})
	}
	if got := testutil.ToFloat64(s.stmts.WithLabelValues("select", "records", other)); got != 50 {
		t.Errorf("namespaces past the bound = %v, want 50", got)
	}
	if n := testutil.CollectAndCount(s.stmts); n > 2*maxLabelValues+2 {
		t.Errorf("%d series from %d statements: the bound did not hold", n, 2*(maxLabelValues+50))
	}
}

// The handler serves what was counted in the Prometheus text format.
func TestTheHandlerServesTheTextFormat(t *testing.T) {
	s := New()
	get(t, served(s, nil, map[string]http.HandlerFunc{"GET /api/me": func(http.ResponseWriter, *http.Request) {}}), "/api/me")
	w := get(t, s.Handler(), "/metrics")
	body := w.Body.String()
	for _, want := range []string{
		`humagen_http_requests_total{code="200",route="GET /api/me"} 1`,
		`humagen_http_request_duration_seconds_count{route="GET /api/me"} 1`,
		"go_goroutines",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
}
