package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/ready"
	"github.com/urmzd/humagen/pkg/integrations/github"
)

// readyz reads the readiness probe.
func readyz(t *testing.T, addr string) (int, ready.Report) {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r ready.Report
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, r
}

// A server is ready once it has started, and on SIGTERM drains and stops
// without being cancelled.
func TestServeIsReadyAndStopsOnSIGTERM(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	sigs := make(chan os.Signal, 2)
	addrs, done := make(chan string, 1), make(chan error, 1)
	ran := make(chan *platform.Platform, 1)
	o := Options{ctx: context.Background(), ready: func(a string) { addrs <- a }, signals: sigs, running: func(p *platform.Platform) { ran <- p }}
	go func() {
		done <- serve(o, []string{"-auth=dev", "-addr=127.0.0.1:0", "-drain-grace=5s", "-shutdown-timeout=2s"}, serveDefaults{})
	}()
	var addr string
	select {
	case addr = <-addrs:
	case err := <-done:
		t.Fatalf("serve returned before listening: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not listen")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, r := readyz(t, addr)
		if code == http.StatusOK && r.Status == ready.Ready {
			break
		}
		if code != http.StatusServiceUnavailable || r.Status != ready.Starting || time.Now().After(deadline) {
			t.Fatalf("readyz = %d %+v", code, r)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Ready means webhooks too: there is nothing left to wait for.
	now, cancel := context.WithCancel(t.Context())
	cancel()
	if err := (<-ran).WaitWebhooks(now); err != nil {
		t.Errorf("readyz answered 200 too soon: %v", err)
	}
	sigs <- syscall.SIGTERM
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve after SIGTERM: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop after SIGTERM with nothing in flight")
	}
}

// A process is ready only once the clients it seated at start take
// deliveries: GitHub does not send one again that was answered 503.
func TestAProcessIsNotReadyUntilItTakesWebhooks(t *testing.T) {
	vars := githubEnv("")
	refs, err := secretRefs("", guardTenant, envOf(vars))
	if err != nil {
		t.Fatal(err)
	}
	p, err := platform.New(platform.Config{
		Workspace: t.TempDir(), ClientInterval: -1, SecretRefs: refs,
		Env:       func(name string) (string, bool) { v, ok := vars[name]; return v, ok },
		GitHubAPI: func(string) github.API { return github.NewFake() },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedClients(t.Context(), p, guardTenant, envOf(vars), true); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	gate, started := ready.New(log), make(chan struct{})
	go func() { defer close(started); startWhenAccepting(ctx, p, gate, time.Minute, log) }()
	select {
	case <-started:
		t.Fatal("ready before the platform ran")
	case <-time.After(50 * time.Millisecond):
	}
	if r, ok := gate.Check(t.Context()); ok || r.Status != ready.Starting {
		t.Fatalf("readiness before the platform runs = %+v", r)
	}

	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform shutdown: %v", err)
		}
	})
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("not ready though the platform runs")
	}
	if r, ok := gate.Check(t.Context()); !ok {
		t.Fatalf("readiness once the platform runs = %+v", r)
	}
	w := httptest.NewRecorder()
	p.IngressHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("ready while the ingress answers %d %s", w.Code, w.Body)
	}
}

// The webhook and metrics listeners are bound before the server serves
// anything, so it never says it is ready while either refuses a connection.
// One whose address is taken stops the start.
func TestEveryListenerIsBoundBeforeTheServerServes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	for _, flag := range []string{"-webhook-addr", "-metrics-addr"} {
		t.Run(flag, func(t *testing.T) {
			o := Options{ctx: t.Context(), ready: func(string) { t.Error("the server serves without the listener") }}
			err := serve(o, []string{"-auth=dev", "-addr=127.0.0.1:0", flag + "=" + taken.Addr().String()}, serveDefaults{})
			if !errors.Is(err, syscall.EADDRINUSE) {
				t.Fatalf("a taken address = %v", err)
			}
		})
	}
}

// A connector that does not come up holds the start back for the limit and
// no longer, and the log names it. A process stopped while it waits is
// never ready.
func TestAConnectorThatIsNotUpHoldsTheStartBackOnlySoLong(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	var said strings.Builder
	log := slog.New(slog.NewTextHandler(&said, nil))

	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	gate := ready.New(log)
	startWhenAccepting(stopped, p, gate, time.Minute, log)
	if r, ok := gate.Check(t.Context()); ok || r.Status != ready.Starting || said.Len() != 0 {
		t.Fatalf("a stopped process is %+v and said %q", r, said.String())
	}

	startWhenAccepting(t.Context(), p, gate, 10*time.Millisecond, log)
	if r, ok := gate.Check(t.Context()); !ok || !strings.Contains(said.String(), "takes no deliveries yet") {
		t.Fatalf("past the limit the process is %+v and said %q", r, said.String())
	}
}

// A drain takes the process out of rotation, stops new turns, and returns
// at once when nothing is in flight.
func TestDrainPlatformTakesTheProcessOutOfRotation(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	gate := ready.New(slog.New(slog.DiscardHandler))
	gate.Started()
	start := time.Now()
	drainPlatform(t.Context(), p, gate, time.Minute, slog.New(slog.DiscardHandler))
	if time.Since(start) > 5*time.Second {
		t.Errorf("an idle drain took %v", time.Since(start))
	}
	if !p.Draining() || !gate.Draining() {
		t.Fatalf("draining: platform %v, gate %v", p.Draining(), gate.Draining())
	}
	if r, ok := gate.Check(t.Context()); ok || r.Status != ready.Draining {
		t.Errorf("readiness while draining = %+v", r)
	}
}
