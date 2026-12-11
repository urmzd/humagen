package platform_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
)

// lookups is n calls to the lookup tool, each with new arguments, then the
// given answer: an agent that reads past its step limit.
func lookups(n int, answer string) [][]sdktypes.Delta {
	out := make([][]sdktypes.Delta, 0, n+1)
	for i := range n {
		out = append(out, agenttest.ToolCallResponse(fmt.Sprintf("read-%d", i), "lookup", map[string]any{"file": fmt.Sprintf("f%d.go", i)}))
	}
	return append(out, say(answer))
}

// withLookup gives every run a lookup tool that always answers.
func withLookup() platform.Config {
	tool := &agenttest.MockTool{Def: sdktypes.ToolDef{Name: "lookup", Description: "Read a file.", Parameters: sdktypes.ParameterSchema{Type: "object"}}, Result: "package main"}
	return platform.Config{
		Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4},
		Ext: platform.Extensions{Catalogs: []runtime.Catalog{func(runtime.Request, func(event.Action) error) (native.Tools, error) {
			return native.StaticTools(tool), nil
		}}},
	}
}

// completedOf is a run's completed event.
func completedOf(t *testing.T, p *platform.Platform, runID string) event.Completed {
	t.Helper()
	for _, e := range kept(p.Journal.Events(tenant, []string{runID})) {
		switch b := e.Data.(type) {
		case event.Completed:
			return b
		case *event.Completed:
			return *b
		}
	}
	logEvents(t, p, runID)
	t.Fatalf("run %s has no completed event", runID)
	return event.Completed{}
}

// An agent that reaches the platform's step limit answers from what it has
// instead of failing, and the run says its answer was forced.
func TestAnAgentAtThePlatformsStepLimitAnswersAndSaysSo(t *testing.T) {
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"reader": lookups(platform.DefaultMaxSteps, "I stopped at my step limit after reading 16 files.")},
		tools: map[string][]string{"reader": {"lookup"}},
	}
	p := stage(t, c, withLookup())
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "step-limit-default", Agent: "reader", Text: "Review every file."})
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, r.ID, runs.Completed)
	if done.Answer != "I stopped at my step limit after reading 16 files." {
		t.Fatalf("answer = %q", done.Answer)
	}
	if b := completedOf(t, p, r.ID); !b.Forced || !strings.Contains(b.ForcedReason, sdktypes.ErrMaxIterations.Error()) {
		t.Fatalf("the completed event = %+v, want it forced at the iteration limit", b)
	}
	sent := c.requests("reader")
	if len(sent) != platform.DefaultMaxSteps+1 {
		t.Fatalf("the model was asked %d times, want %d steps and the forced answer", len(sent), platform.DefaultMaxSteps)
	}
	if !strings.Contains(sent[len(sent)-1], "stopped at your step limit") {
		t.Errorf("the forced call did not tell the model to say it stopped at its step limit: %q", sent[len(sent)-1])
	}
}

// An agent's own max_steps replaces the platform's default.
func TestAnAgentsMaxStepsReplacesThePlatformsDefault(t *testing.T) {
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"reader": lookups(3, "Three files read.")},
		tools: map[string][]string{"reader": {"lookup"}},
		shape: map[string]func(*wire.AgentSpec){"reader": func(s *wire.AgentSpec) { s.MaxSteps = 3 }},
	}
	p := stage(t, c, withLookup())
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "step-limit-own", Agent: "reader", Text: "Review every file."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	if b := completedOf(t, p, r.ID); !b.Forced {
		t.Fatalf("the completed event = %+v, want it forced", b)
	}
	if sent := c.requests("reader"); len(sent) != 4 {
		t.Fatalf("the model was asked %d times, want 3 steps and the forced answer", len(sent))
	}
}

// A called agent that reaches its step limit answers its caller, and the
// caller's model reads, with the answer, that it stopped early. The called
// run completed, so the caller carries on rather than fail.
func TestACallerReadsThatTheAgentItCalledStoppedAtItsStepLimit(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"lead":   {calling("call-1", "reader", "Review every file"), say("The reader covered part of it.")},
			"reader": lookups(2, "Two files read; the rest is unread."),
		},
		spawn: map[string][]string{"lead": {"reader"}},
		tools: map[string][]string{"reader": {"lookup"}},
		shape: map[string]func(*wire.AgentSpec){"reader": func(s *wire.AgentSpec) { s.MaxSteps = 2 }},
	}
	p := stage(t, c, withLookup())
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "step-limit-called", Agent: "lead", Text: "Review the change."})
	if err != nil {
		t.Fatal(err)
	}
	lead := await(t, p, r.ID, runs.Completed)
	if lead.Answer != "The reader covered part of it." {
		t.Fatalf("lead = %q", lead.Answer)
	}
	reader := called(t, p, lead.ID, "reader", runs.Completed)
	if b := completedOf(t, p, reader.ID); !b.Forced {
		t.Fatalf("the called run's completed event = %+v, want it forced", b)
	}
	sent := c.requests("lead")
	if len(sent) < 2 || !strings.Contains(sent[len(sent)-1], "reached its step limit") || !strings.Contains(sent[len(sent)-1], "Two files read") {
		t.Fatalf("the caller's model read %q, want the answer after a note that the run stopped at its step limit", sent[len(sent)-1])
	}
}
