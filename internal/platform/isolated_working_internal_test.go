package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/docker"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

func TestIsolatedWorkingSnapshotPreservesModeAndEnforcesBounds(t *testing.T) {
	ctx := t.Context()
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	inst, err := leaser.Lease(ctx, isolation.Request{Run: "snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inst.Close(context.Background()) }()
	target := isolatedWorkingTarget{ctx: ctx, inst: inst}
	content := []byte("#!/bin/sh\nprintf test\n")
	const file = "work/nested/run file.sh"
	if err := target.WriteWorkingFile(file, content, true); err != nil {
		t.Fatal(err)
	}
	got, executable, err := target.ReadWorkingFile(file, int64(len(content)))
	if err != nil || !executable || !bytes.Equal(got, content) {
		t.Fatalf("working file = %q, executable %t, %v", got, executable, err)
	}
	if err := target.WriteFile(file, content); err != nil {
		t.Fatal(err)
	}
	if _, executable, err := target.ReadWorkingFile(file, int64(len(content))); err != nil || !executable {
		t.Fatalf("rewritten file lost execute mode: %t, %v", executable, err)
	}
	if _, _, err := target.ReadWorkingFile(file, int64(len(content)-1)); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("working file overflow = %v", err)
	}
	status, err := inst.Exec(ctx, isolation.Command{Argv: []string{"sh", "-c", `printf outside > ../other.txt && ln -s ../other.txt shortcut`}}, isolation.Stdio{})
	if err != nil || status.Code != 0 {
		t.Fatalf("prepare symlink = %+v, %v", status, err)
	}
	if got, _, err := target.ReadWorkingFile("work/shortcut", 100); err == nil || len(got) != 0 {
		t.Fatalf("working snapshot accepted a symlink: %q, %v", got, err)
	}
	for i := range drive.MaxWorkingFiles {
		if err := inst.Files().Write(ctx, fmt.Sprintf("extra-%03d", i), strings.NewReader("")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := target.keys(); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("listing over the file limit = %v", err)
	}
}

type failedWorkingProbe struct {
	isolation.Instance
	err error
}

func (i failedWorkingProbe) Exec(context.Context, isolation.Command, isolation.Stdio) (isolation.ExitStatus, error) {
	return isolation.ExitStatus{}, i.err
}

func TestIsolatedWorkingProbeDoesNotReLeaseOnTransportFailureOrCancellation(t *testing.T) {
	ctx := t.Context()
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	transport := errors.New("daemon unavailable")
	claim := isolation.NewRun(isolation.LeaserFunc(func(ctx context.Context, req isolation.Request) (isolation.Instance, error) {
		inst, err := leaser.Lease(ctx, req)
		return failedWorkingProbe{Instance: inst, err: transport}, err
	}), isolation.Request{Run: "probe"}, nil)
	defer func() { _ = claim.Release(context.Background()) }()
	files := newIsolatedWorkingFiles(nil, drive.WorkingActivity{})
	for range 2 {
		if _, err := files.instance(ctx, claim); !errors.Is(err, transport) {
			t.Fatalf("probe error = %v", err)
		}
	}
	if got := len(leaser.Instances()); got != 1 {
		t.Fatalf("a transport error triggered %d leases", got)
	}
	unlock, err := files.lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := files.lock(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled tool waited for the snapshot lock: %v", err)
	}
}

type trackedWorkingLeaser struct {
	isolation.Leaser
	mu  sync.Mutex
	ids []string
}

func (l *trackedWorkingLeaser) Lease(ctx context.Context, req isolation.Request) (isolation.Instance, error) {
	inst, err := l.Leaser.Lease(ctx, req)
	if err == nil {
		l.mu.Lock()
		l.ids = append(l.ids, inst.ID())
		l.mu.Unlock()
	}
	return inst, err
}

func (l *trackedWorkingLeaser) leases() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.ids...)
}

type workingLeaseModel struct {
	*agenttest.ScriptedProvider
	mu   sync.Mutex
	once func(context.Context) error
	seen int
}

func (p *workingLeaseModel) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	p.mu.Lock()
	p.seen++
	second := p.seen == 2
	p.mu.Unlock()
	if second {
		if err := p.once(ctx); err != nil {
			return nil, err
		}
	}
	return p.ScriptedProvider.Stream(ctx, req)
}

func TestRemoteWorkingCheckpointSurvivesConfirmedDeathUnderGVisor(t *testing.T) {
	if testing.Short() {
		t.Skip("Docker integration")
	}
	const host, image = "unix:///var/run/docker.sock", "python:3.13-alpine"
	const label = "humagen.working-checkpoint-test"
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	info, err := exec.CommandContext(ctx, "docker", "--host", host, "info", "--format", "{{json .Runtimes}}").Output()
	if err != nil || !bytes.Contains(info, []byte(`"runsc"`)) {
		t.Skip("Docker with runsc is unavailable")
	}
	if err := exec.CommandContext(ctx, "docker", "--host", host, "image", "inspect", image).Run(); err != nil {
		t.Skip("the Docker integration image is unavailable")
	}
	driver, err := docker.New(docker.Config{Host: host})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := poolleaser.New(driver, poolleaser.Config{Image: image, Labels: map[string]string{label: "true"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close(context.Background()) })
	// The runtime can be registered on a daemon that cannot enforce sandbox limits.
	probe, err := pool.Lease(ctx, isolation.Request{Run: "checkpoint-preflight"})
	if errors.Is(err, isolate.ErrUnsupported) {
		t.Skipf("Docker cannot provide the required gVisor sandbox: %v", err)
	}
	if err != nil {
		t.Fatalf("lease gVisor sandbox: %v", err)
	}
	if err := probe.Close(ctx); err != nil {
		t.Fatalf("close gVisor sandbox probe: %v", err)
	}
	leaser := &trackedWorkingLeaser{Leaser: pool}
	model := &workingLeaseModel{ScriptedProvider: &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("write", ToolShell, map[string]any{"command": `printf '#!/bin/sh\nprintf checkpoint' > note.sh && chmod +x note.sh`}),
		agenttest.ToolCallResponse("read", ToolShell, map[string]any{"command": `./note.sh > verified.txt`}),
		agenttest.TextResponse("Recovered."),
	}}, once: func(ctx context.Context) error {
		ids := leaser.leases()
		if len(ids) != 1 {
			return fmt.Errorf("before failure leased %d instances", len(ids))
		}
		out, err := exec.CommandContext(ctx, "docker", "--host", host, "ps", "-q",
			"--filter", "label="+docker.InstanceLabel+"="+ids[0], "--filter", "label="+label+"=true").Output()
		if err != nil || len(strings.Fields(string(out))) != 1 {
			return fmt.Errorf("cannot identify the test's own Docker container: %s, %v", out, err)
		}
		out, err = exec.CommandContext(ctx, "docker", "--host", host, "kill", strings.TrimSpace(string(out))).CombinedOutput()
		if err != nil {
			return fmt.Errorf("could not stop the test instance: %s: %w", out, err)
		}
		return nil
	}}
	shared := state.NewMemory()
	p, err := New(Config{Workspace: t.TempDir(), Backends: Backends{State: shared, Shared: shared}, Blobs: blob.NewMemory(), IsolatedWorkingFiles: true,
		Sandbox:      isolation.Sandbox{Leaser: leaser, Name: "docker/runsc"},
		AgentOptions: []native.Option{native.WithProvider("files-test", func(native.Spec) (sdktypes.Provider, error) { return model, nil })},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Agents.Create(ctx, "acme", wire.AgentSpec{Name: "files-writer", Model: "scripted", Provider: "files-test", SystemPrompt: "Write a script.", Tools: []string{ToolShell}}, "test"); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- p.Run(workerCtx) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("working checkpoint worker: %v", err)
		}
		_ = p.Close()
	})
	r, err := p.Converse(ctx, "acme", Turn{ID: "remote-checkpoint", Agent: "files-writer", Text: "Keep a script"})
	if err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		latest, err := p.Runs.Get(r.Tenant, r.ID)
		if err == nil && latest.Status.Terminal() {
			if latest.Status != runs.Completed || latest.Sandbox == nil || !latest.Sandbox.Isolated {
				t.Fatalf("working checkpoint run = %+v", latest)
			}
			if len(latest.Sandbox.Conflicts) != 1 || !strings.Contains(latest.Sandbox.Conflicts[0], "latest saved state") {
				t.Fatalf("working checkpoint recovery was not reported: %+v", latest.Sandbox)
			}
			if got := len(leaser.leases()); got != 2 {
				t.Fatalf("leased %d instances, expected one replacement", got)
			}
			v := drive.Files(r.Thread)
			data, _, err := p.Drive.ReadFile(ctx, r.Tenant, drive.System, v, 0, "verified.txt")
			if err != nil || string(data) != "checkpoint" {
				t.Fatalf("replacement executed the restored file to %q, %v", data, err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("isolated checkpoint run did not complete")
}
