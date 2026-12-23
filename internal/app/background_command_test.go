package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/docker"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/egress"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/background"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	settings "github.com/urmzd/humagen/pkg/settings"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
)

const commandPolicy = `
role viewer { allow read on * }
role operator extends viewer { allow write on runs }
grant operator to subject "ada"
`

// commandServer is one server process over what the others share: the state
// and the sandbox host's instances.
type commandServer struct {
	p    *platform.Platform
	stop func()
	who  auth.Principal
}

type commandHost struct {
	dir, sandboxes string
	// docker runs the sandboxes as containers of image, not as local
	// processes.
	docker isolate.Driver
	image  string
	// blobs is set where files are shared between processes, as in
	// production.
	blobs  blob.Store
	st     state.Store
	agents wire.AgentStore
	// gate is where every server's egress gate listens. Empty runs none.
	gate string
	// starts is how long a server takes from its gate listening to its
	// platform running, in which a command may ask.
	starts  time.Duration
	mu      sync.Mutex
	decided []string // what the gates decided, as "run host allowed"
}

func (h *commandHost) decisions() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.decided)
}

func (h *commandHost) serve(t *testing.T, answers ...[]types.Delta) commandServer {
	t.Helper()
	return h.serveWith(t, settings.Layer{}, answers...)
}

// serveWith starts a server whose workspace has run's settings from the start.
func (h *commandHost) serveWith(t *testing.T, run settings.Layer, answers ...[]types.Delta) commandServer {
	t.Helper()
	var driver isolate.Driver = local.Driver{Dir: h.sandboxes, Log: io.Discard}
	image := "local"
	if h.docker != nil {
		driver, image = h.docker, h.image
	}
	cfg := poolleaser.Config{Image: image, Pool: isolate.PoolConfig{Max: 4}}
	stopGate, decisions := func() {}, newEgressLog(slog.New(slog.DiscardHandler))
	if h.gate != "" {
		g, err := openEgress(context.Background(), spec.EgressGate{Listen: h.gate}, h.st, decisions, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		cfg.Egress, stopGate = g.egress, g.stop
		time.Sleep(h.starts)
	}
	leaser, err := newImageLeaser(driver, cfg)
	if err != nil {
		t.Fatal(err)
	}
	decisions.from(leaser)
	pol, err := auth.ParsePolicy("commands", commandPolicy)
	if err != nil {
		t.Fatal(err)
	}
	model := &agenttest.ScriptedProvider{Responses: answers}
	backends := platform.Backends{State: h.st, Agents: h.agents}
	if h.blobs != nil {
		backends.Shared = h.st
	}
	p, err := platform.New(platform.Config{
		Workspace: h.dir, Policy: pol, Backends: backends, Blobs: h.blobs, IsolatedWorkingFiles: h.blobs != nil,
		Sandbox:      isolation.Sandbox{Leaser: leaser, Name: "local", Egress: h.gate != ""},
		AgentOptions: []native.Option{native.WithProvider("scripted", func(native.Spec) (types.Provider, error) { return model, nil })},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetRunSettings("acme", run, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	go decisions.run(ctx, decisionsOnly(func(req isolation.Request, d egress.Decision) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.decided = append(h.decided, fmt.Sprintf("%s/%s %s %v", req.Tenant, req.Run, d.Host, d.Allowed))
		return nil
	}))
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform stopped with %v", err)
		}
		_ = p.Close()
		_ = leaser.Close(context.Background())
		stopGate()
	}
	t.Cleanup(stop)
	return commandServer{p: p, stop: stop, who: auth.Principal{Subject: "ada", Name: "ada", Tenant: "acme", Kind: auth.User, Roles: []auth.Role{"operator"}}.WithPolicy(pol)}
}

func newCommandHost(t *testing.T) *commandHost {
	return &commandHost{dir: t.TempDir(), sandboxes: t.TempDir(), st: state.NewMemory()}
}

func (s commandServer) setup(t *testing.T) {
	t.Helper()
	if _, err := s.p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "dev", Model: "m", Provider: "scripted", SystemPrompt: "Work.", Tools: []string{platform.ToolShell}}, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.p.CreateProject(t.Context(), "acme", projects.Writer{By: "ada"}, platform.ProjectInput{Name: "Field"}); err != nil {
		t.Fatal(err)
	}
}

func (s commandServer) ask(t *testing.T, id string) runs.Run {
	t.Helper()
	run, err := s.p.Converse(t.Context(), "acme", platform.Turn{ID: id, Agent: "dev", Text: "Run it.", Project: "Field", Actor: event.Actor{User: "ada"}})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(40 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (s commandServer) command(t *testing.T) (platform.BackgroundView, bool) {
	t.Helper()
	all, err := s.p.ListBackground(s.who)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		return platform.BackgroundView{}, false
	}
	return all[0], true
}

func (h *commandHost) instances(t *testing.T) int {
	t.Helper()
	if h.docker != nil {
		out, err := exec.Command("docker", "ps", "--all", "--quiet", "--filter", "ancestor="+h.image).Output()
		if err != nil {
			t.Fatal(err)
		}
		return len(strings.Fields(string(out)))
	}
	found, err := filepath.Glob(filepath.Join(h.sandboxes, "sandbox-*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func shell(args map[string]any) []types.Delta {
	return agenttest.ToolCallResponse("c1", platform.ToolShell, args)
}

// A command started in the background keeps running while its server is
// replaced: the next one reads the rest of its output, saves its files, tells
// its person and destroys its sandbox.
func TestABackgroundCommandRunsThroughARelease(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprintf("shared files %v", shared), func(t *testing.T) {
			h := newCommandHost(t)
			if shared {
				h.blobs = blob.NewMemory()
			}
			gate := filepath.Join(t.TempDir(), "go")
			commandThroughARelease(t, h, "[ ! -f "+gate+" ]", func() {
				if err := os.WriteFile(gate, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

// The same with real containers, on a daemon reached as a remote one is. Set
// HUMAGEN_TEST_DOCKER_IMAGE to an image the daemon holds that no container
// uses, and HUMAGEN_TEST_DOCKER_RUNTIME for another runtime than runsc.
func TestABackgroundCommandRunsThroughAReleaseInDocker(t *testing.T) {
	// The daemon shares no files with the test, so the command counts.
	commandThroughARelease(t, dockerCommandHost(t), "[ $((i=${i:-0}+1)) -lt 200 ]", func() {})
}

func dockerCommandHost(t *testing.T) *commandHost {
	t.Helper()
	image := os.Getenv("HUMAGEN_TEST_DOCKER_IMAGE")
	if image == "" {
		t.Skip("HUMAGEN_TEST_DOCKER_IMAGE is not set")
	}
	d, err := docker.New(docker.Config{Host: "unix:///var/run/docker.sock", Runtime: os.Getenv("HUMAGEN_TEST_DOCKER_RUNTIME"),
		InsecureDevelopmentRuntime: true, Log: io.Discard, WorkRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	h := newCommandHost(t)
	h.blobs, h.docker, h.image = blob.NewMemory(), d, image
	if n := h.instances(t); n != 0 {
		t.Fatalf("%d containers of %s are there already", n, image)
	}
	return h
}

// asks prints what the gate answers for a host the command may reach (502,
// since the name resolves to nothing) and for one it may not (403), again
// each time that changes, for long enough that its server is replaced
// meanwhile. No answer is 0, and a token the gate does not know 407.
const asks = `import time, urllib.error, urllib.request
def ask(host):
    try:
        return urllib.request.urlopen("http://" + host + "/", timeout=20).status
    except urllib.error.HTTPError as e:
        return e.code
    except Exception:
        return 0
last, end = None, time.time() + 20
while time.time() < end:
    now = (ask("api.invalid"), ask("other.invalid"))
    if now != last:
        print(*now, flush=True)
    last = now
    time.sleep(0.1)
`

// A background command keeps the network its turn had, and no more, when the
// next server takes it up, and what it does there is still recorded as its
// run's. HUMAGEN_TEST_DOCKER_IMAGE runs the same with real containers.
func TestABackgroundCommandKeepsItsNetworkThroughARelease(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	t.Run("local", func(t *testing.T) { networkThroughARelease(t, newCommandHost(t)) })
	t.Run("docker", func(t *testing.T) { networkThroughARelease(t, dockerCommandHost(t)) })
}

func networkThroughARelease(t *testing.T, h *commandHost) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h.gate = ln.Addr().String()
	_ = ln.Close()

	first := h.serve(t, shell(map[string]any{"command": "python3 -c '" + asks + "' 2>/dev/null", "background": "session"}), agenttest.TextResponse("Started."))
	h.agents = first.p.Agents
	first.setup(t)
	allow := settings.Layer{Ceilings: settings.Ceilings{Egress: []string{"api.invalid"}}}
	if err := first.p.SetRunSettings("acme", allow, nil); err != nil {
		t.Fatal(err)
	}
	run := first.ask(t, "api-net")
	until(t, "the turn to end", func() bool {
		r, err := first.p.Runs.Get("acme", run.ID)
		return err == nil && r.Status.Terminal()
	})
	var output string
	defer func() { t.Logf("the command printed %q", output) }()
	until(t, "its first answers", func() bool {
		if v, ok := first.command(t); ok && v.Command != nil {
			output = v.Command.Output
		}
		return output == "502 403\n"
	})
	first.stop()
	before := len(h.decisions())

	// The command asks several times before this server takes it up.
	h.starts = time.Second
	next := h.serveWith(t, allow)
	until(t, "the command to end", func() bool { v, _ := next.command(t); return v.State != "active" })
	v, _ := next.command(t)
	output = v.Command.Output
	if v.State != "done" || !strings.HasSuffix(output, "502 403\n") || strings.Contains(output, "407") {
		t.Fatalf("ended as %s: %q", v.State, v.Result)
	}
	for _, want := range []string{"acme/" + run.ID + " api.invalid true", "acme/" + run.ID + " other.invalid false"} {
		until(t, want, func() bool { return slices.Contains(h.decisions()[before:], want) })
	}
	if n := h.instances(t); n != 0 {
		t.Fatalf("%d sandboxes are left", n)
	}
}

// commandThroughARelease runs a command for as long as the shell test waits
// is true; release makes it false.
func commandThroughARelease(t *testing.T, h *commandHost, waits string, release func()) {
	t.Helper()
	line := "echo first; while " + waits + "; do sleep 0.1; done; echo second; echo made > made.txt"
	first := h.serve(t, shell(map[string]any{"command": line, "background": "session"}), agenttest.TextResponse("Started."))
	h.agents = first.p.Agents
	first.setup(t)
	run := first.ask(t, "api-cmd")
	until(t, "the turn to end", func() bool {
		r, err := first.p.Runs.Get("acme", run.ID)
		return err == nil && r.Status.Terminal()
	})
	if r, _ := first.p.Runs.Get("acme", run.ID); r.Status != runs.Completed {
		t.Fatalf("the turn is %s: %s", r.Status, r.Error)
	}
	until(t, "its output", func() bool {
		v, ok := first.command(t)
		return ok && v.Command != nil && v.Command.Output == "first\n"
	})
	first.stop()

	next := h.serve(t)
	if v, ok := next.command(t); !ok || v.State != "active" || v.Command.Lifetime != background.WithSession {
		t.Fatalf("after the release: %+v", v)
	}
	release()
	until(t, "the command to end", func() bool { v, _ := next.command(t); return v.State != "active" })
	v, _ := next.command(t)
	if v.State != "done" || !strings.Contains(v.Result, "first\nsecond") || !strings.Contains(v.Result, "Files changed: 1.") {
		t.Fatalf("ended as %s: %q", v.State, v.Result)
	}
	if n := h.instances(t); n != 0 {
		t.Fatalf("%d sandboxes are left", n)
	}
}

// A person moves a command the agent is waiting on; the turn goes on, and
// archiving the session ends the command unless it is detached.
func TestAPersonMovesACommandAndItEndsWithItsSession(t *testing.T) {
	for _, life := range []background.Lifetime{background.WithSession, background.Detached} {
		t.Run(string(life), func(t *testing.T) {
			h := newCommandHost(t)
			s := h.serve(t, shell(map[string]any{"command": "echo up; while :; do sleep 0.2; done"}), agenttest.TextResponse("Moved on."))
			s.setup(t)
			run := s.ask(t, "api-move")
			var live []platform.LiveCommand
			until(t, "the command to run", func() bool {
				live, _ = s.p.LiveCommands(s.who, run.Thread)
				return len(live) == 1
			})
			if err := s.p.MoveCommand(s.who, run.Thread, run.ID, live[0].ID, life); err != nil {
				t.Fatal(err)
			}
			until(t, "the turn to go on", func() bool {
				r, err := s.p.Runs.Get("acme", run.ID)
				return err == nil && r.Status == runs.Completed
			})
			if _, err := s.p.ArchiveThread(s.who, run.Thread, false); err != nil {
				t.Fatal(err)
			}
			if life == background.WithSession {
				until(t, "it to end with its session", func() bool { v, _ := s.command(t); return v.State == "stopped" })
			} else {
				time.Sleep(8 * time.Second) // two looks and more
				if v, _ := s.command(t); v.State != "active" {
					t.Fatalf("a detached command ended with its session: %+v", v)
				}
				v, _ := s.command(t)
				if _, err := s.p.StopBackground(s.who, v.ID); err != nil {
					t.Fatal(err)
				}
				until(t, "it to stop", func() bool { v, _ := s.command(t); return v.State == "stopped" })
			}
			if n := h.instances(t); n != 0 {
				t.Fatalf("%d sandboxes are left", n)
			}
		})
	}
}

// One that only waits is closed when the turn that started it ends.
func TestACommandThatOnlyWaitsClosesWithItsTurn(t *testing.T) {
	h := newCommandHost(t)
	s := h.serve(t, shell(map[string]any{"command": "while :; do sleep 0.2; done", "background": "session", "waits": "true"}), agenttest.TextResponse("Done."))
	s.setup(t)
	s.ask(t, "api-wait")
	until(t, "it to close", func() bool { v, ok := s.command(t); return ok && v.State == "stopped" })
	if v, _ := s.command(t); !strings.Contains(v.Result, "only waited") {
		t.Fatalf("result %q", v.Result)
	}
	if n := h.instances(t); n != 0 {
		t.Fatalf("%d sandboxes are left", n)
	}
}
