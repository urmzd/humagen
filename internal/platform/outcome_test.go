package platform_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/artifacts"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestWriterProducesAnEditableDeliverableAndRecordsItsActualOutcome(t *testing.T) {
	p := stage(t, &cast{
		says: map[string][][]sdktypes.Delta{"writer": {
			agenttest.ToolCallResponse("native", platform.ToolFileWrite, map[string]any{"path": "launch.pptx", "format": "native", "content": `{"slides":[{"title":"Launch","body":["Tuesday"],"notes":"Confirm the owner","sources":["https://example.test/launch"]}]}`}),
			agenttest.ToolCallResponse("publish", platform.ToolPublish, map[string]any{"path": "launch.pptx"}),
			agenttest.ToolCallResponse("outcome", platform.ToolOutcome, map[string]any{"kind": "update", "summary": "Published launch.pptx.", "decisions": []any{"Keep the Tuesday launch"}, "next_action": "Confirm the launch owner"}),
			say("Published launch.pptx."),
		}}, tools: map[string][]string{"writer": platform.FileTools()},
	}, platform.Config{})
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "native-outcome", Agent: "writer", Text: "Make the launch deck"})
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, first.ID, runs.Completed)
	within(t, "the authored outcome reached the run", func() bool { done, _ = p.Runs.Get(tenant, first.ID); return done.Outcome != nil })
	if done.Outcome.Kind != "update" || done.Outcome.NextAction != "Confirm the launch owner" {
		t.Fatalf("outcome = %+v", done.Outcome)
	}
	files, _, err := p.Artifacts.Page(tenant, artifacts.Query{Thread: first.Thread})
	if err != nil || len(files) != 1 || files[0].Kind != artifacts.Presentation || !strings.Contains(files[0].Mime, "presentationml") {
		t.Fatalf("real published files: %+v,%v", files, err)
	}
}

// A model that sends decisions as the array the tool declares has its
// outcome recorded on the first call.
func TestAnOutcomeTakesItsDecisionsAsAnArray(t *testing.T) {
	p := stage(t, &cast{
		says: map[string][][]sdktypes.Delta{"writer": {
			agenttest.ToolCallResponse("outcome", platform.ToolOutcome, map[string]any{"kind": "decision", "summary": "Use the Tuesday plan.", "decisions": []any{"Keep the Tuesday launch", "Ship the deck"}}),
			say("Recorded."),
		}}, tools: map[string][]string{"writer": {platform.ToolOutcome}},
	}, platform.Config{})
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "array-outcome", Agent: "writer", Text: "Decide the launch"})
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, first.ID, runs.Completed)
	within(t, "the authored outcome reached the run", func() bool { done, _ = p.Runs.Get(tenant, first.ID); return done.Outcome != nil })
	if !slices.Equal(done.Outcome.Decisions, []string{"Keep the Tuesday launch", "Ship the deck"}) {
		t.Fatalf("decisions = %q", done.Outcome.Decisions)
	}
}
