package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/projects"
)

const commandsRoute = "/api/threads/{id}/sandboxes/commands"

// commandThread starts a private conversation for actor and returns its id.
func commandThread(c *contract, actor string) string {
	thread := c.call(actor, "POST", "/api/v1/sessions", "/api/v1/sessions"+"?view=thread", `{"text":"Commands","visibility":"private","post_only":true}`, http.StatusCreated)
	return obj(thread.field("thread"))["id"].(string)
}

// exerciseSandboxCommandContract checks every answer of the command route
// against the public schema. The deployment c is on has no contained
// sandbox, so it refuses; one with a sandbox runs the command, and one whose
// sandbox cannot start an instance says so. All three share what c has seen.
func exerciseSandboxCommandContract(t *testing.T, c *contract) {
	t.Helper()
	actor := c.f.person(t, "acme", "command-author", "Command author", "humagen-admins")
	id := commandThread(c, actor)
	boxes := c.call(actor, "GET", "/api/v1/sessions/{id}/sandboxes", "/api/v1/sessions/"+id+"/sandboxes", "", http.StatusOK)
	if obj(boxes.field("session"))["commands"] != false {
		t.Fatalf("commands offered on the host: %s", boxes.raw)
	}
	c.call(actor, "POST", commandsRoute, "/api/threads/"+id+"/sandboxes/commands", `{"command":"echo hi"}`, http.StatusConflict)

	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	ran := &contract{t: t, spec: c.spec, seen: c.seen,
		f: newFixtureWith(t, platform.Config{Sandbox: isolation.Sandbox{Leaser: leaser, Name: "test"}, SandboxContained: true})}
	actor = ran.f.person(t, "acme", "command-author", "Command author", "humagen-admins")
	other := ran.f.person(t, "other", "outsider", "Outsider", "humagen-admins")
	viewer := ran.f.person(t, "acme", "viewer", "Viewer", "humagen-viewers")
	id = commandThread(ran, actor)
	path := "/api/threads/" + id + "/sandboxes/commands"
	boxes = ran.call(actor, "GET", "/api/threads/{id}/sandboxes", "/api/threads/"+id+"/sandboxes", "", http.StatusOK)
	if obj(boxes.field("session"))["commands"] != true {
		t.Fatalf("commands not offered: %s", boxes.raw)
	}
	out := ran.call(actor, "POST", commandsRoute, path, `{"command":"echo made > made.txt; echo done; exit 2"}`, http.StatusOK)
	if fmt.Sprint(out.field("exit_code")) != "2" || out.str("output") != "done\n" || out.field("timed_out") != false {
		t.Fatalf("result: %s", out.raw)
	}
	if files, _ := out.field("files").([]any); len(files) != 1 || obj(files[0])["path"] != "made.txt" {
		t.Fatalf("files: %s", out.raw)
	}
	ran.call(actor, "GET", "/api/threads/{id}/files/content", "/api/threads/"+id+"/files/content?path=made.txt", "", http.StatusOK)
	ran.call(actor, "POST", commandsRoute, path, `{"command":"  "}`, http.StatusBadRequest)
	ran.call(actor, "POST", commandsRoute, path, `{"command":"echo hi","cwd":"/"}`, http.StatusBadRequest)
	// Another workspace's conversation is not there; a reader may not run.
	ran.call(other, "POST", commandsRoute, path, `{"command":"echo hi"}`, http.StatusNotFound)
	ran.call(viewer, "POST", commandsRoute, path, `{"command":"echo hi"}`, http.StatusForbidden)
	ran.call("", "POST", commandsRoute, path, `{"command":"echo hi"}`, http.StatusUnauthorized)
	const running = "/api/v1/sessions/{id}/sandboxes/running"
	ran.call(actor, "GET", running, "/api/v1/sessions/"+id+"/sandboxes/running", "", http.StatusOK)
	// Neither is in this private conversation.
	ran.call(viewer, "GET", running, "/api/v1/sessions/"+id+"/sandboxes/running", "", http.StatusNotFound)
	ran.call(other, "GET", running, "/api/v1/sessions/"+id+"/sandboxes/running", "", http.StatusNotFound)
	// This sandbox hands no instance over, so nothing moves; and nobody but
	// a poster may ask.
	const moving = "/api/v1/sessions/{id}/sandboxes/running/background"
	move := "/api/v1/sessions/" + id + "/sandboxes/running/background"
	ran.call(actor, "POST", moving, move, `{"run":"r","command":"c","lifetime":"forever"}`, http.StatusBadRequest)
	ran.call(actor, "POST", moving, move, `{"run":"r","command":"c","lifetime":"session"}`, http.StatusConflict)
	ran.call(viewer, "POST", moving, move, `{"run":"r","command":"c","lifetime":"session"}`, http.StatusForbidden)
	ran.call(other, "POST", moving, move, `{"run":"r","command":"c","lifetime":"session"}`, http.StatusNotFound)
	const lifetime = "/api/v1/me/background/{id}/lifetime"
	ran.call(actor, "PUT", lifetime, "/api/v1/me/background/bg_none/lifetime", `{"lifetime":"detached"}`, http.StatusNotFound)
	ran.call(viewer, "PUT", lifetime, "/api/v1/me/background/bg_none/lifetime", `{"lifetime":"detached"}`, http.StatusForbidden)
	if n := len(leaser.Instances()); n != 1 || len(leaser.Open()) != 0 {
		t.Fatalf("instances = %d, open = %d", n, len(leaser.Open()))
	}

	exerciseMovingACommand(t, c)

	down := isolation.LeaserFunc(func(context.Context, isolation.Request) (isolation.Instance, error) {
		return nil, errors.New("the daemon is not there")
	})
	none := &contract{t: t, spec: c.spec, seen: c.seen,
		f: newFixtureWith(t, platform.Config{Sandbox: isolation.Sandbox{Leaser: down, Name: "test"}, SandboxContained: true})}
	actor = none.f.person(t, "acme", "command-author", "Command author", "humagen-admins")
	id = commandThread(none, actor)
	none.call(actor, "POST", commandsRoute, "/api/threads/"+id+"/sandboxes/commands", `{"command":"echo hi"}`, http.StatusServiceUnavailable)
}

// fullLeaser hands instances to background commands, but has room for none.
type fullLeaser struct{ *poolleaser.Leaser }

func (fullLeaser) HandOver(isolation.Instance) error  { return platform.ErrNoCommandRoom }
func (fullLeaser) Held() []string                     { return nil }
func (fullLeaser) Drop(context.Context, string) error { return nil }

// exerciseMovingACommand asks for a command an agent is running to move to the
// background, as whoever may stop the run and as whoever may not.
func exerciseMovingACommand(t *testing.T, c *contract) {
	t.Helper()
	leaser, err := poolleaser.New(local.Driver{Dir: t.TempDir(), Log: io.Discard}, poolleaser.Config{Image: "local"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = leaser.Close(context.Background()) })
	model := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("c1", platform.ToolShell, map[string]any{"command": "echo up; sleep 30"}), agenttest.TextResponse("Done."),
	}}
	busy := &contract{t: t, spec: c.spec, seen: c.seen, f: newFixtureWith(t, platform.Config{
		Sandbox: isolation.Sandbox{Leaser: fullLeaser{leaser}, Name: "test"}, SandboxContained: true,
		AgentOptions: []native.Option{native.WithProvider("scripted", func(native.Spec) (sdktypes.Provider, error) { return model, nil })},
	})}
	actor := busy.f.person(t, "acme", "command-author", "Command author", "humagen-admins")
	viewer := busy.f.person(t, "acme", "viewer", "Viewer", "humagen-viewers")
	p := busy.f.p
	if _, err := p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "dev", Model: "m", Provider: "scripted", SystemPrompt: "Work.", Tools: []string{platform.ToolShell}}, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), "acme", projects.Writer{By: "command-author"}, platform.ProjectInput{Name: "Moving"}); err != nil {
		t.Fatal(err)
	}
	run, err := p.Converse(t.Context(), "acme", platform.Turn{ID: "api-moving", Agent: "dev", Text: "Run it.", Project: "Moving", Actor: event.Actor{User: "command-author"}})
	if err != nil {
		t.Fatal(err)
	}
	const running, moving = "/api/v1/sessions/{id}/sandboxes/running", "/api/v1/sessions/{id}/sandboxes/running/background"
	path := "/api/v1/sessions/" + run.Thread + "/sandboxes/running"
	var command string
	for deadline := time.Now().Add(20 * time.Second); command == ""; time.Sleep(100 * time.Millisecond) {
		live := busy.call(actor, "GET", running, path, "", http.StatusOK)
		if items, _ := live.field("commands").([]any); len(items) == 1 {
			if command, _ = obj(items[0])["id"].(string); obj(items[0])["movable"] != true {
				t.Fatalf("the command cannot be moved: %s", live.raw)
			}
		} else if time.Now().After(deadline) {
			t.Fatalf("no command runs: %s", live.raw)
		}
	}
	ask := fmt.Sprintf(`{"run":%q,"command":%q,"lifetime":"session"}`, run.ID, command)
	busy.call(viewer, "POST", moving, path+"/background", ask, http.StatusForbidden)
	busy.call(actor, "POST", moving, path+"/background", fmt.Sprintf(`{"run":%q,"command":"c0","lifetime":"session"}`, run.ID), http.StatusNotFound)
	busy.call(actor, "POST", moving, path+"/background", ask, http.StatusAccepted)
}

func TestSandboxCommandRouteRunsForItsPosterAndNobodyElse(t *testing.T) {
	c := &contract{t: t, f: newFixture(t), spec: loadSpec(t), seen: map[string]bool{}}
	exerciseSandboxCommandContract(t, c)
}
