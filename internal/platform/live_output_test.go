package platform_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/runs"
)

// What a command has printed is read while it runs, by whoever may read its
// run, and is gone once its step holds the result.
func TestARunningCommandsOutputIsRead(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "go")
	command := "echo building; while [ ! -f " + gate + " ]; do sleep 0.05; done; echo built"
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("build", platform.ToolShell, map[string]any{"command": command}),
		agenttest.TextResponse("Built."),
	}}
	p := startWith(t, platform.Config{
		PreinstallBuiltins: true, TestBuiltinProvider: "coding-test", TestBuiltinModel: "coding-test",
		Sandbox: isolation.Sandbox{Leaser: &isolationtest.Leaser{Dir: t.TempDir()}},
		AgentOptions: []native.Option{native.WithProvider("coding-test", func(native.Spec) (types.Provider, error) {
			return model, nil
		})},
	})
	t.Cleanup(func() { _ = p.Close() })
	install(t, p, tenant, "humagen/code")
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "live", Agent: platform.BuiltinCoder, Text: "Build it."})
	if err != nil {
		t.Fatal(err)
	}
	var live []platform.LiveCommand
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if live, err = p.LiveCommands(operator, r.Thread); err != nil {
			t.Fatal(err)
		}
		if len(live) == 1 && live[0].Output != "" {
			break
		}
	}
	if len(live) != 1 || live[0].Output != "building\n" || live[0].Command != command || live[0].Run != r.ID || live[0].Cut || live[0].StartedAt.IsZero() {
		t.Fatalf("live = %+v", live)
	}
	stranger := operator
	stranger.Tenant = "globex"
	if got, err := p.LiveCommands(stranger, r.Thread); err != nil || len(got) != 0 {
		t.Fatalf("another workspace reads %+v, %v", got, err)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	if live, err = p.LiveCommands(operator, r.Thread); err != nil || len(live) != 0 {
		t.Fatalf("after it ended, live = %+v, %v", live, err)
	}
}
