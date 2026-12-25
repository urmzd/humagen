package platform

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestBuilderScorecardRequiresExplicitRegressionOverrideAndRejectsStaleCard(t *testing.T) {
	engine := turn.Func(func(_ context.Context, d turn.Pinned, _ turn.Input, _ func(context.Context, event.Body) error) (turn.Result, error) {
		if strings.Contains(d.Spec.SystemPrompt, "omit") {
			return turn.Result{Text: "bad"}, nil
		}
		return turn.Result{Text: "evidence"}, nil
	})
	p, err := New(Config{Workspace: t.TempDir(), Runtime: engine, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	_, err = p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "writer", Provider: "offline", Model: "offline", SystemPrompt: "cite evidence"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{Tenant: "acme", Definition: turn.Pinned{Spec: turn.Spec{Name: BuiltinBuilder}}}
	suite := evals.Suite{Name: "evidence", Target: evals.Agent, Subject: "writer", Cases: []evals.Case{{ID: "1", Input: "question", Checks: []evals.Check{{Kind: evals.Contains, Value: "evidence"}}}}}
	raw, _ := json.Marshal(suite)
	write := p.builderWriteEvalTool(req)
	if _, needed := declaredApproval(req, p.toolDeclaration(ToolWriteEval), sdktypes.ToolCallPart{}); !needed {
		t.Fatal("suite save lost approval")
	}
	if _, err = write.Execute(t.Context(), map[string]any{"suite": string(raw)}); err != nil {
		t.Fatalf("new suite could not be written: %v", err)
	}
	cardRaw, err := p.builderPreviewChangeTool(req).Execute(t.Context(), map[string]any{"name": "writer", "system_prompt": "omit evidence"})
	if err != nil {
		t.Fatal(err)
	}
	var card struct {
		Change evals.Change `json:"change"`
	}
	if err = json.Unmarshal([]byte(cardRaw), &card); err != nil {
		t.Fatal(err)
	}
	if card.Change.Passed || !card.Change.Evaluated {
		t.Fatalf("missing measured regression: %+v", card)
	}
	apply := p.builderApplyChangeTool(req)
	if _, needed := declaredApproval(req, p.toolDeclaration(ToolApplyChange), sdktypes.ToolCallPart{}); !needed {
		t.Fatal("apply lost approval")
	}
	args := map[string]any{"name": "writer", "change": card.Change.ID}
	if _, err = apply.Execute(t.Context(), args); err == nil {
		t.Fatal("regression saved without reason")
	}
	args["override_reason"] = "Accepted for the rollout experiment"
	if _, err = apply.Execute(t.Context(), args); err != nil {
		t.Fatalf("approved override refused: %v", err)
	}
	if _, err = apply.Execute(t.Context(), args); err == nil {
		t.Fatal("stale card applied again")
	}
	kept, err := p.Evals.Change("acme", "writer", card.Change.ID)
	if err != nil || kept.OverrideReason == "" {
		t.Fatalf("override missing: %+v %v", kept, err)
	}
}

// recordEvalFixture holds a run that no one can see and a run that the
// tests' callers can see. Each has three recorded calls.
func recordEvalFixture(t *testing.T) (*Platform, func(person, run string, extra map[string]any) (string, error)) {
	t.Helper()
	policy, err := auth.ParsePolicy("record", `role reader { allow read on * } grant reader to subject "ana"`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Workspace: t.TempDir(), Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if _, err := p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "writer", Provider: "offline", Model: "offline", SystemPrompt: "Write"}, "test"); err != nil {
		t.Fatal(err)
	}
	// The suite's project still takes a run from a shared conversation that
	// was deleted, but no one can see that run now.
	now := time.Now()
	th, err := p.Threads.Create("acme", threads.Thread{ID: "th-1234567890abcdef", Channel: "general", Visibility: threads.Shared, CreatedBy: "ana", Archive: &threads.Archive{By: "ana", At: now, Deleted: &now, DeletedBy: "ana"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for run, meta := range map[string]map[string]string{"hidden": {runs.MetaThread: th.ID}, "open": nil} {
		tag := wire.NewEvent(wire.Raise{ID: run, Origin: runs.OriginAPI, Tenant: "acme", Agent: "writer", Text: "question", Actor: event.Actor{ID: "ana", User: "ana"}, At: now, Context: meta})
		if err := p.Runs.Record(run, tag, 1); err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			done := event.ToolDone{ID: string(rune('a' + i)), Name: "lookup", Arguments: json.RawMessage(`{"q":"x"}`), Result: "SECRET"}
			e := event.Envelope{ID: run + ":tool:" + done.ID, Tenant: "acme", Run: run, Agent: "writer", Seq: uint64(100 + i), Time: now, Type: done.Type(), Data: done}
			if err := p.Journal.Append(e, runs.OriginAPI); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := p.Evals.Put("acme", evals.Suite{Name: "suite", Target: evals.Agent, Subject: "writer", Cases: []evals.Case{{ID: "seed", Input: "hi", Checks: []evals.Check{{Kind: evals.Contains, Value: "hi"}}}}}, false); err != nil {
		t.Fatal(err)
	}
	return p, func(person, run string, extra map[string]any) (string, error) {
		id := "builder-" + person
		if _, err := p.Runs.Get("acme", id); err != nil {
			tag := wire.NewEvent(wire.Raise{ID: id, Origin: runs.OriginAPI, Tenant: "acme", Agent: BuiltinBuilder, Actor: event.Actor{ID: person, User: person}, At: now})
			if err := p.Runs.Record(id, tag, 1); err != nil {
				t.Fatal(err)
			}
		}
		req := runtime.Request{Tenant: "acme", RunID: id, Definition: turn.Pinned{Spec: turn.Spec{Name: BuiltinBuilder}}}
		args := map[string]any{"suite": "suite", "run": run, "case": "c", "checks": []any{map[string]any{"kind": "contains", "value": "x"}}}
		for k, v := range extra {
			args[k] = v
		}
		return p.builderRecordEvalTool(req).Execute(t.Context(), args)
	}
}

func TestRecordEvalGivesOneRefusalForEveryCallOfAnUnseenRun(t *testing.T) {
	_, record := recordEvalFixture(t)
	// A person who can see the run learns where its calls end, so the
	// refusals below hide something.
	if _, err := record("ana", "open", map[string]any{"fork": map[string]any{"at": float64(4), "result": "edited"}}); err == nil || errors.Is(err, ErrForbidden) {
		t.Fatalf("a fork past the last call: %v", err)
	}
	for _, unseen := range []struct{ person, run string }{{"eve", "hidden"}, {"ana", "hidden"}} {
		got := map[string]bool{}
		for at := range 6 {
			for _, extra := range []map[string]any{nil, {"fork": map[string]any{"at": float64(at), "result": "edited"}}, {"inspect_at": float64(at)}} {
				out, err := record(unseen.person, unseen.run, extra)
				if out != "" || !errors.Is(err, ErrForbidden) {
					t.Fatalf("%s on %s with %v: %q, %v", unseen.person, unseen.run, extra, out, err)
				}
				got[err.Error()] = true
			}
		}
		if len(got) != 1 || !got[ErrForbidden.Error()] {
			t.Fatalf("%s on %s: refusals differ: %v", unseen.person, unseen.run, got)
		}
	}
}

func TestRecordEvalTreatsNullInspectAtAsAbsent(t *testing.T) {
	p, record := recordEvalFixture(t)
	snapshot, err := record("ana", "open", map[string]any{"inspect_at": float64(1)})
	if err != nil || !strings.HasPrefix(snapshot, "{") {
		t.Fatalf("inspect: %q, %v", snapshot, err)
	}
	if out, err := record("ana", "open", map[string]any{"inspect_at": nil}); err != nil || out != "Recorded case added to suite." {
		t.Fatalf("null inspect_at: %q, %v", out, err)
	}
	suite, err := p.Evals.Get("acme", "suite")
	if err != nil || len(suite.Cases) != 2 || suite.Cases[1].ID != "c" {
		t.Fatalf("suite = %+v, %v", suite, err)
	}
}
