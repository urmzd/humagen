package platform_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/artifacts"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestInstalledCoderRunsTestsAndLeavesWorkForTheNextTurn(t *testing.T) {
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("write", platform.ToolFileWrite, map[string]any{
			"path": "check.sh", "content": "#!/bin/sh\ntest \"$(expr 19 \\* 37)\" = 703\n",
		}),
		agenttest.ToolCallResponse("test", platform.ToolShell, map[string]any{
			"command": "sh check.sh && printf 'passed\\n' > test-result.txt",
		}),
		agenttest.TextResponse("Tests passed."),
		agenttest.ToolCallResponse("resume", platform.ToolShell, map[string]any{
			"command": "test \"$(cat test-result.txt)\" = passed && sh check.sh && printf 'resumed\\n' >> test-result.txt",
		}),
		agenttest.ToolCallResponse("publish", platform.ToolPublish, map[string]any{
			"path": "test-result.txt",
		}),
		agenttest.TextResponse("Published the test result."),
	}}
	p := startWith(t, platform.Config{
		PreinstallBuiltins: true, TestBuiltinProvider: "coding-test", TestBuiltinModel: "coding-test",
		Sandbox: isolation.Sandbox{Leaser: leaser},
		AgentOptions: []native.Option{native.WithProvider("coding-test", func(native.Spec) (types.Provider, error) {
			return model, nil
		})},
	})
	t.Cleanup(func() { _ = p.Close() })
	install(t, p, tenant, platform.BuiltinPackage)

	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "coder-start", Agent: platform.BuiltinCoder, Text: "Write and run the test."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	filename := filepath.Join(p.SandboxDir(tenant, r.Thread), "test-result.txt")
	if body, err := os.ReadFile(filename); err != nil || string(body) != "passed\n" {
		t.Fatalf("first turn left %q, %v", body, err)
	}

	next, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "coder-resume", Agent: platform.BuiltinCoder, After: r.ID, Text: "Verify the saved files and publish the result."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, next.ID, runs.Completed)
	if body, err := os.ReadFile(filename); err != nil || string(body) != "passed\nresumed\n" {
		t.Fatalf("follow-up left %q, %v", body, err)
	}
	page, _, err := p.Artifacts.Page(tenant, artifacts.Query{})
	if err != nil || len(page) != 1 || page[0].Title != "test-result.txt" {
		t.Fatalf("test receipt was not published: %+v, %v", page, err)
	}
}

// A demo the code agent filmed (browser record, deploy/computer) is published
// as a picture, which the conversation and its card show moving.
func TestAFilmedDemoIsPublishedAsAPicture(t *testing.T) {
	model := &agenttest.ScriptedProvider{Responses: [][]types.Delta{
		agenttest.ToolCallResponse("film", platform.ToolShell, map[string]any{
			// The smallest GIF, in place of the recording.
			"command": `mkdir -p demo && printf 'GIF89a\001\000\001\000\200\000\000\000\000\000\377\377\377,\000\000\000\000\001\000\001\000\000\002\002D\001\000;' > demo/add-an-order.gif`,
		}),
		agenttest.ToolCallResponse("publish", platform.ToolPublish, map[string]any{"path": "demo/add-an-order.gif"}),
		agenttest.TextResponse("Here is the demo."),
	}}
	p := startWith(t, platform.Config{
		TestBuiltinProvider: "coding-test", TestBuiltinModel: "coding-test",
		Sandbox: isolation.Sandbox{Leaser: &isolationtest.Leaser{Dir: t.TempDir()}},
		AgentOptions: []native.Option{native.WithProvider("coding-test", func(native.Spec) (types.Provider, error) {
			return model, nil
		})},
	})
	t.Cleanup(func() { _ = p.Close() })
	install(t, p, tenant, "humagen/core")
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "demo", Agent: platform.BuiltinCoder, Text: "Show me a demo of adding an order."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	page, _, err := p.Artifacts.Page(tenant, artifacts.Query{})
	if err != nil || len(page) != 1 || page[0].Kind != artifacts.Image || page[0].Mime != "image/gif" {
		t.Fatalf("the demo was published as %+v, %v", page, err)
	}
}
