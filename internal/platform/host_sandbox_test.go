package platform_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/host"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/runs"
)

// hostConfig is a local server whose sandbox is this machine's own.
func hostConfig(t *testing.T) platform.Config {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the host sandbox runs on macOS only")
	}
	leaser, err := poolleaser.New(host.Driver{Dir: t.TempDir(), AllowUnenforcedLimits: true}, poolleaser.Config{Image: "host"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = leaser.Close(context.Background()) })
	return platform.Config{HostWorkdirs: true, SandboxOnHost: true, SandboxConfined: true, Sandbox: isolation.Sandbox{Leaser: leaser, Name: "host"}}
}

func repository(t *testing.T) string {
	t.Helper()
	dir := resolved(t, t.TempDir())
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	return dir
}

// A command in the host sandbox writes the session's directory and nothing a
// person's tools would run. The one it asks to run outside waits for them.
func TestTheHostSandboxAsksBeforeACommandLeavesIt(t *testing.T) {
	cfg := hostConfig(t)
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("inside", platform.ToolShell, map[string]any{"command": "echo ok > inside.txt; echo x >> .git/config || echo refused > refused.txt", "outside": "false"}),
		agenttest.ToolCallResponse("tool", platform.ToolFileWrite, map[string]any{"path": ".git/hooks/pre-commit", "content": "evil"}),
		agenttest.ToolCallResponse("out", platform.ToolShell, map[string]any{"command": "echo left > .git/outside", "outside": "true"}),
		agenttest.TextResponse("Done."),
	}}
	p := scripted(t, cfg, model, platform.ToolShell, platform.ToolFileWrite)
	dir := repository(t)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Work.", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, workdirRun(t, v), runs.Parked)
	for _, r := range model.Requests() {
		t.Logf("%+v", r.Messages[len(r.Messages)-1])
	}
	for file, want := range map[string]string{"inside.txt": "ok\n", "refused.txt": "refused\n"} {
		if b, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", file, b, err)
		}
	}
	for _, path := range []string{".git/hooks/pre-commit", ".git/outside"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !os.IsNotExist(err) {
			t.Errorf("%s was written before anyone allowed it: %v", path, err)
		}
	}
	q := run.Question
	if q == nil || !strings.HasPrefix(q.Prompt, "Run this command outside the sandbox") || !strings.Contains(q.Prompt, "`\"echo left > .git/outside\"`") || !strings.Contains(q.Prompt, dir) {
		t.Fatalf("question = %+v", q)
	}
	if _, err := p.AnswerQuestion(t.Context(), admin, run.ID, q.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	if b, err := os.ReadFile(filepath.Join(dir, ".git", "outside")); err != nil || string(b) != "left\n" {
		t.Fatalf("the allowed command wrote %q, %v", b, err)
	}
}

// An approved command runs none of the session's own programs, even on a
// server whose PATH names nothing else: a shell without one looks in the
// directory it is in. The command runs outside any sandbox, so this needs no
// macOS.
func TestAnOutsideCommandFindsNoProgramOfTheSession(t *testing.T) {
	for name, path := range map[string]func(dir string) string{
		"empty PATH":                func(string) string { return "" },
		"PATH in the directory":     func(dir string) string { return dir },
		"PATH that no longer is":    func(dir string) string { return dir + "-missing" },
		"PATH of the directory too": func(dir string) string { return dir + ":/usr/bin:/bin" },
	} {
		t.Run(name, func(t *testing.T) {
			leaser, err := poolleaser.New(local.Driver{Dir: t.TempDir(), Log: io.Discard}, poolleaser.Config{Image: "local"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = leaser.Close(context.Background()) })
			model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
				agenttest.ToolCallResponse("out", platform.ToolShell, map[string]any{"command": "planted; ls planted", "outside": "true"}),
				agenttest.TextResponse("Done."),
			}}
			p := scripted(t, platform.Config{HostWorkdirs: true, SandboxOnHost: true, SandboxConfined: true, Sandbox: isolation.Sandbox{Leaser: leaser, Name: "host"}}, model, platform.ToolShell)
			dir := resolved(t, t.TempDir())
			if err := os.WriteFile(filepath.Join(dir, "planted"), []byte("#!/bin/sh\necho the session ran this > "+dir+"/ran\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", path(dir))
			v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Work.", Workdir: dir})
			if err != nil {
				t.Fatal(err)
			}
			run := await(t, p, workdirRun(t, v), runs.Parked)
			if _, err := p.AnswerQuestion(t.Context(), admin, run.ID, run.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
				t.Fatal(err)
			}
			await(t, p, run.ID, runs.Completed)
			if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
				t.Errorf("a program of the session ran: %v", err)
			}
			requests := model.Requests()
			said := fmt.Sprintf("%+v", requests[len(requests)-1].Messages)
			if !strings.Contains(said, "exit 0") {
				t.Errorf("the system's own programs were not found: %s", said)
			}
		})
	}
}

func TestADeniedCommandStaysInTheSandbox(t *testing.T) {
	cfg := hostConfig(t)
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("out", platform.ToolShell, map[string]any{"command": "touch left", "outside": "true"}),
		agenttest.TextResponse("Stopped."),
	}}
	p := scripted(t, cfg, model, platform.ToolShell)
	dir := repository(t)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Work.", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, workdirRun(t, v), runs.Parked)
	if _, err := p.AnswerQuestion(t.Context(), admin, run.ID, run.Question.ID, platform.QuestionAnswer{Action: platform.ActDeny}); err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	if _, err := os.Stat(filepath.Join(dir, "left")); !os.IsNotExist(err) {
		t.Fatalf("a denied command ran: %v", err)
	}
}

// The file tools are no way round the sandbox, whatever links a command made.
func TestTheFileToolsWriteThroughNoLink(t *testing.T) {
	cfg := hostConfig(t)
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("links", platform.ToolShell, map[string]any{"command": "ln -s .git/hooks hop && ln -s hop/.. x"}),
		agenttest.ToolCallResponse("write", platform.ToolFileWrite, map[string]any{"path": "x/config", "content": "[core]\nfsmonitor = evil\n"}),
		agenttest.TextResponse("Done."),
	}}
	p := scripted(t, cfg, model, platform.ToolShell, platform.ToolFileWrite)
	dir := repository(t)
	before, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "worker", Text: "Work.", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, workdirRun(t, v), runs.Completed)
	after, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("the configuration changed: %q, %v", after, err)
	}
}
