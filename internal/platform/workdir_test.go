package platform_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// scripted is a platform whose "worker" agent answers with model, holding
// tools, on cfg.
func scripted(t *testing.T, cfg platform.Config, model types.Provider, tools ...string) *platform.Platform {
	t.Helper()
	cfg.AgentOptions = append(cfg.AgentOptions, native.WithProvider("scripted", func(native.Spec) (types.Provider, error) { return model, nil }))
	p := startWith(t, cfg)
	if _, err := p.Agents.Create(context.Background(), tenant, wire.AgentSpec{Name: "worker", Model: "m", Provider: "scripted", SystemPrompt: "Work.", Tools: tools}, "test"); err != nil {
		t.Fatal(err)
	}
	return p
}

// workdirRun is the run a session view's latest agent turn is.
func workdirRun(t *testing.T, v platform.SessionView) string {
	t.Helper()
	for i := len(v.Messages) - 1; i >= 0; i-- {
		if r := v.Messages[i].Run; r != nil {
			return r.ID
		}
	}
	t.Fatalf("session %s has no run: %+v", v.ID, v.Messages)
	return ""
}

// resolved is dir with its links resolved, as a workdir is kept.
func resolved(t *testing.T, dir string) string {
	t.Helper()
	out, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestResolveWorkdirTakesOnlyAProjectDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "code", "app")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, "README.md")
	if err := os.WriteFile(file, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "app-link")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	for raw, why := range map[string]string{
		"":                                "workdir is empty",
		"code/app":                        `workdir "code/app" is not an absolute path`,
		filepath.Join(project, "missing"): "does not exist",
		file:                              "is not a directory",
		"/":                               "workdir cannot be the root directory",
		home:                              "workdir cannot be your home directory itself",
		"/" + strings.Repeat("a", 5000):   "longer than 4096 bytes",
		home + "/code/..":                 "workdir cannot be your home directory itself",
	} {
		_, err := platform.ResolveWorkdir(raw)
		if !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), why) {
			t.Errorf("ResolveWorkdir(%.40q) = %v, want %q", raw, err, why)
		}
	}
	// A directory inside home is taken, and a link to one is kept resolved.
	for _, raw := range []string{project, link, project + "/"} {
		got, err := platform.ResolveWorkdir(raw)
		if err != nil || got != resolved(t, project) {
			t.Errorf("ResolveWorkdir(%q) = %q, %v, want %q", raw, got, err, resolved(t, project))
		}
	}
}

func TestAWorkdirIsRefusedWhereItsAgentsCannotWorkInIt(t *testing.T) {
	dir := t.TempDir()
	in := platform.SessionInput{Project: "~", Agent: "helper", Text: "Look around.", Workdir: dir}
	t.Run("a server that is not local", func(t *testing.T) {
		p := startWith(t, platform.Config{SandboxOnHost: true})
		_, err := p.StartSession(t.Context(), admin, in)
		if !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), "this server does not run agents in your directory; it is not a local server") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a sandbox that runs no tools on this host", func(t *testing.T) {
		leaser := &isolationtest.Leaser{Dir: t.TempDir()}
		p := startWith(t, platform.Config{HostWorkdirs: true, Sandbox: isolation.Sandbox{Leaser: leaser, Name: "docker/runsc"}, SandboxContained: true})
		_, err := p.StartSession(t.Context(), admin, in)
		if !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), "this server's sandbox (docker/runsc) cannot reach your directory") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a path that is not a project directory", func(t *testing.T) {
		p := startWith(t, platform.Config{HostWorkdirs: true, SandboxOnHost: true})
		in := in
		in.Workdir = "relative/dir"
		if _, err := p.StartSession(t.Context(), admin, in); !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), "not an absolute path") {
			t.Fatalf("err = %v", err)
		}
	})
}

// A session's runs write in its workdir, and a run of the session resumed
// later still does: the directory is kept with the session.
func TestASessionsRunsWorkInItsWorkdirAndStillDoWhenResumed(t *testing.T) {
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("first", platform.ToolFileWrite, map[string]any{"path": "notes/first.md", "content": "one"}),
		agenttest.TextResponse("Wrote it."),
		agenttest.ToolCallResponse("second", platform.ToolFileWrite, map[string]any{"path": "second.md", "content": "two"}),
		agenttest.TextResponse("Wrote that too."),
	}}
	p := scripted(t, platform.Config{HostWorkdirs: true, SandboxOnHost: true}, model, platform.ToolFileWrite)
	dir := t.TempDir()
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Write a note.", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if v.Workdir != resolved(t, dir) || v.Thread.Session == nil || v.Thread.Session.Workdir != resolved(t, dir) {
		t.Fatalf("the session keeps workdir %q (identity %+v), want %q", v.Workdir, v.Thread.Session, resolved(t, dir))
	}
	first := await(t, p, workdirRun(t, v), runs.Completed)
	if b, err := os.ReadFile(filepath.Join(dir, "notes", "first.md")); err != nil || string(b) != "one" {
		t.Fatalf("the first run wrote %q, %v in the workdir", b, err)
	}
	if _, err := os.Stat(filepath.Join(p.SandboxDir(tenant, first.Thread), "notes", "first.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file also reached the conversation's own directory: %v", err)
	}

	again, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: "And another."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, workdirRun(t, again), runs.Completed)
	if b, err := os.ReadFile(filepath.Join(dir, "second.md")); err != nil || string(b) != "two" {
		t.Fatalf("the resumed run wrote %q, %v in the workdir", b, err)
	}
	read, err := p.ReadSession(t.Context(), admin, v.ID, "", "", false)
	if err != nil || read.Workdir != resolved(t, dir) {
		t.Fatalf("read back workdir %q, %v", read.Workdir, err)
	}

	// A child session started under it keeps the same directory, and one
	// that names another directory than its continued session is refused.
	child, err := p.StartSession(t.Context(), admin, platform.SessionInput{Parent: v.ID, Agent: "helper", Text: "Check it.", Label: "check"})
	if err != nil || child.Workdir != resolved(t, dir) {
		t.Fatalf("child workdir %q, %v", child.Workdir, err)
	}
	other := t.TempDir()
	if _, err := p.StartSession(t.Context(), admin, platform.SessionInput{Parent: v.ID, Agent: "helper", Text: "Again.", Label: "check", Workdir: other}); !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), "already works in another directory") {
		t.Fatalf("a continued child moved to another directory: %v", err)
	}
}

// On the local sandbox the shell starts in the session's workdir.
func TestTheShellStartsInTheWorkdirOnTheLocalSandbox(t *testing.T) {
	leaser, err := poolleaser.New(local.Driver{Dir: t.TempDir(), Log: io.Discard}, poolleaser.Config{Image: "local"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = leaser.Close(context.Background()) })
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("where", platform.ToolShell, map[string]any{"command": "pwd > where.txt && ls > seen.txt"}),
		agenttest.TextResponse("Looked."),
	}}
	p := scripted(t, platform.Config{HostWorkdirs: true, SandboxOnHost: true, Sandbox: isolation.Sandbox{Leaser: leaser, Name: "local (not isolated)"}}, model, platform.ToolShell)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("here"), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Where are you?", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, workdirRun(t, v), runs.Completed)
	where, err := os.ReadFile(filepath.Join(dir, "where.txt"))
	if err != nil || strings.TrimSpace(string(where)) != resolved(t, dir) {
		t.Fatalf("the shell ran in %q, %v; want %q", where, err, resolved(t, dir))
	}
	if seen, err := os.ReadFile(filepath.Join(dir, "seen.txt")); err != nil || !strings.Contains(string(seen), "existing.txt") {
		t.Fatalf("the shell saw %q, %v", seen, err)
	}
}
