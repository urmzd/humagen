package platform_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/durable/ledger"
	"github.com/urmzd/humagen-sdk/durable/queue"
	"github.com/urmzd/humagen-sdk/orchestration/bus"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/humagen/pkg/threads"
)

type holdWorkingAnswer struct {
	*agenttest.ScriptedProvider
	calls   atomic.Int32
	written chan struct{}
	finish  chan struct{}
}

func (m *holdWorkingAnswer) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	if m.calls.Add(1) == 2 {
		close(m.written)
		select {
		case <-m.finish:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return m.ScriptedProvider.Stream(ctx, req)
}

func createWorkingWriter(t *testing.T, p *platform.Platform) {
	t.Helper()
	_, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{
		Name: "files-writer", Model: "scripted", Provider: "files-test", SystemPrompt: "Keep notes.",
		Tools: []string{platform.ToolFileWrite},
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
}

func startWorkingWriter(t *testing.T, p *platform.Platform) platform.Posted {
	t.Helper()
	posted, err := p.StartThread(t.Context(), operator, platform.ThreadInput{
		Visibility: threads.Private, Title: "Working files", Default: "files-writer", Text: "@files-writer Write a file",
	})
	if err != nil || len(posted.Runs) != 1 {
		t.Fatalf("start working turn = %+v, %v", posted, err)
	}
	return posted
}

func TestSharedWorkingFilesAreVisibleOnAnotherReplicaAfterRecordedOutcome(t *testing.T) {
	shared, blobs := state.NewMemory(), blob.NewMemory()
	model := &holdWorkingAnswer{
		ScriptedProvider: &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
			agenttest.ToolCallResponse("write", platform.ToolFileWrite, map[string]any{"path": "note.md", "content": "kept across hosts"}),
			agenttest.TextResponse("Wrote the note."),
		}}, written: make(chan struct{}), finish: make(chan struct{}),
	}
	var finish sync.Once
	t.Cleanup(func() { finish.Do(func() { close(model.finish) }) })
	cfg := platform.Config{Backends: platform.Backends{State: shared, Shared: shared, Ledger: ledger.NewMemory(), Queue: queue.NewMemory(), Bus: bus.NewMemory()}, Blobs: blobs,
		AgentOptions: []native.Option{native.WithProvider("files-test", func(native.Spec) (sdktypes.Provider, error) { return model, nil })},
	}
	writer := startWith(t, cfg)
	createWorkingWriter(t, writer)
	cfg.Workspace = t.TempDir()
	cfg.Backends.Agents = writer.Agents
	reader, err := platform.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	reader.DelayRecord(400 * time.Millisecond)
	// This server admits work; the other platform owns the only worker.
	posted := startWorkingWriter(t, reader)
	select {
	case <-model.written:
	case <-time.After(10 * time.Second):
		t.Fatal("the separate worker did not reach its post-write model call")
	}
	if _, err := reader.WorkspaceFile(t.Context(), operator, posted.Thread.ID, "note.md"); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("second replica: unrecorded file read returned %v", err)
	}
	finish.Do(func() { close(model.finish) })
	completed := await(t, writer, posted.Runs[0].ID, runs.Completed)
	if completed.Sandbox == nil || len(completed.Sandbox.Files) != 1 || completed.Sandbox.Files[0].Path != "note.md" {
		t.Fatalf("recorded working files = %+v", completed.Sandbox)
	}
	file, err := reader.WorkspaceFile(t.Context(), operator, posted.Thread.ID, "note.md")
	if err != nil || file.Content != "kept across hosts" {
		t.Fatalf("second replica read = %+v, %v", file, err)
	}
}

func TestSharedWorkingFilesSurvivePostgresReplicaRestart(t *testing.T) {
	pools := statetest.Pools(t, 3)
	model := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("write", platform.ToolFileWrite, map[string]any{"path": "note.md", "content": "kept after restart"}),
		agenttest.TextResponse("Wrote the note."),
	}}
	open := func(replica int) platform.Config {
		t.Helper()
		backends, release, err := platform.OpenPostgres(t.Context(), pools[replica], "files-test")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = release() })
		return platform.Config{
			Workspace:    t.TempDir(),
			Backends:     backends,
			Blobs:        blob.NewState(backends.Shared),
			AgentOptions: []native.Option{native.WithProvider("files-test", func(native.Spec) (sdktypes.Provider, error) { return model, nil })},
		}
	}
	writer, stopWriter := runningWith(t, open(0))
	createWorkingWriter(t, writer)
	reader, err := platform.New(open(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	posted := startWorkingWriter(t, reader)
	await(t, writer, posted.Runs[0].ID, runs.Completed)
	check := func(name string, p *platform.Platform) {
		t.Helper()
		file, err := p.WorkspaceFile(t.Context(), operator, posted.Thread.ID, "note.md")
		if err != nil || file.Content != "kept after restart" {
			t.Fatalf("%s read = %+v, %v", name, file, err)
		}
	}
	check("second replica", reader)
	stopWriter()
	if err := errors.Join(writer.Close(), reader.Close()); err != nil {
		t.Fatal(err)
	}
	restarted, err := platform.New(open(2))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Close() })
	check("restarted replica", restarted)
}

type workingStageOnceFault struct {
	state.Store
	failed atomic.Bool
}

func (s *workingStageOnceFault) Write(ctx context.Context, ns string, ops ...state.Op) error {
	for _, op := range ops {
		if ns == "drive.trees" && strings.Contains(op.Key, "#stage/") && op.Value != nil && s.failed.CompareAndSwap(false, true) {
			return errors.New("staging was interrupted")
		}
	}
	return s.Store.Write(ctx, ns, ops...)
}

func TestSharedWorkingFilesRetriesAStageErrorAndPublishesOnlyTheRetry(t *testing.T) {
	shared := &workingStageOnceFault{Store: state.NewMemory()}
	model := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("write-lost", platform.ToolFileWrite, map[string]any{"path": "lost.md", "content": "lost attempt"}),
		agenttest.TextResponse("Drafted a file."),
		agenttest.ToolCallResponse("write-winner", platform.ToolFileWrite, map[string]any{"path": "winner.md", "content": "successful attempt"}),
		agenttest.TextResponse("Finished."),
	}}
	p := startWith(t, platform.Config{Backends: platform.Backends{State: shared, Shared: shared}, Blobs: blob.NewMemory(),
		AgentOptions: []native.Option{native.WithProvider("files-test", func(native.Spec) (sdktypes.Provider, error) { return model, nil })},
	})
	createWorkingWriter(t, p)
	posted := startWorkingWriter(t, p)
	await(t, p, posted.Runs[0].ID, runs.Completed)
	if !shared.failed.Load() || len(model.Requests()) != 4 {
		t.Fatalf("stage fault = %t, model calls = %d", shared.failed.Load(), len(model.Requests()))
	}
	if _, err := p.WorkspaceFile(t.Context(), operator, posted.Thread.ID, "lost.md"); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("the unrecorded attempt's file leaked: %v", err)
	}
	file, err := p.WorkspaceFile(t.Context(), operator, posted.Thread.ID, "winner.md")
	if err != nil || file.Content != "successful attempt" {
		t.Fatalf("published winner = %+v, %v", file, err)
	}
}
