package platform_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/callpolicy"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/orchestration"
	"github.com/urmzd/humagen/pkg/runs"
)

func workflowCast(plan orchestration.Workflow, workers map[string][][]sdktypes.Delta, members ...string) *cast {
	workers["lead"] = [][]sdktypes.Delta{
		agenttest.ToolCallResponse("workflow-call", orchestration.ToolName, map[string]any{"name": plan.Name, "input": "Prepare the rollout brief."}),
		say("Workflow finished."),
	}
	return &cast{
		says: workers, spawn: map[string][]string{"lead": members},
		tools: map[string][]string{"lead": {orchestration.ToolName}},
		shape: map[string]func(*wire.AgentSpec){"lead": func(s *wire.AgentSpec) { s.Workflows = []orchestration.Workflow{plan} }},
	}
}

func workflowResult(t *testing.T, p *platform.Platform, run string) event.ToolDone {
	t.Helper()
	all, err := p.Journal.Events(tenant, []string{run})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if done, ok := e.Data.(event.ToolDone); ok && done.Name == orchestration.ToolName {
			return done
		}
	}
	t.Fatal("workflow tool did not produce a result")
	return event.ToolDone{}
}

func startWorkflow(t *testing.T, p *platform.Platform, id string) runs.Run {
	t.Helper()
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: id, Agent: "lead", Text: "Go", Actor: event.Actor{ID: admin.Subject}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConfiguredAgentWorkflowRunsParallelGraphAndConditionalJoin(t *testing.T) {
	c := workflowCast(orchestration.Workflow{Name: "brief", Graph: []orchestration.Node{
		{ID: "review", Agent: "reviewer", Brief: "Return ready when the facts check out."},
		{ID: "risks", Agent: "analyst", Brief: "Identify the remaining risk."},
		{ID: "brief", Agent: "writer", Brief: "Write the brief.", After: []string{"review", "risks"}, When: &orchestration.Condition{Node: "review", Equals: "ready"}},
		{ID: "skip", Agent: "writer", Brief: "Do not run this branch.", After: []string{"review"}, When: &orchestration.Condition{Node: "review", Equals: "blocked"}},
	}}, map[string][][]sdktypes.Delta{
		"reviewer": {say("ready")}, "analyst": {say("Known risk: translation coverage.")}, "writer": {say("The brief is ready.")},
	}, "reviewer", "analyst", "writer")
	c.gates = map[string]chan struct{}{"reviewer": make(chan struct{}), "analyst": make(chan struct{})}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 5}})
	root := startWorkflow(t, p, "graph-run")
	a := called(t, p, root.ID, "reviewer", runs.Running)
	b := called(t, p, root.ID, "analyst", runs.Running)
	if a.CallID == "" || b.CallID != a.CallID {
		t.Fatalf("parallel child runs are not attached to the workflow tool: %q and %q", a.CallID, b.CallID)
	}
	c.release("reviewer")
	c.release("analyst")
	await(t, p, root.ID, runs.Completed)
	wrote := called(t, p, root.ID, "writer", runs.Completed)
	if wrote.CallID != a.CallID {
		t.Fatalf("the join is not attached to its tool call: %q", wrote.CallID)
	}
	if got := c.requests("writer"); len(got) != 1 || !strings.Contains(got[0], "Known risk: translation coverage.") || !strings.Contains(got[0], "ready") {
		t.Fatalf("writer received %v", got)
	}
	done := workflowResult(t, p, root.ID)
	var results []struct{ Node, Status string }
	if err := json.Unmarshal([]byte(done.Result), &results); err != nil || len(results) != 4 || results[2].Status != "completed" || results[3].Status != "skipped" {
		t.Fatalf("graph results = %+v, tool result = %+v", results, done)
	}
	if !slices.Contains(c.offered("lead"), orchestration.ToolName) {
		t.Fatal("workflow tool was not offered on the configured run")
	}
}

func TestConfiguredAgentWorkflowCapsSwarmHandoffs(t *testing.T) {
	c := workflowCast(orchestration.Workflow{Name: "brief", Swarm: &orchestration.Swarm{
		Entry: "reviewer", Members: []string{"reviewer", "writer"}, MaxSteps: 2,
	}}, map[string][][]sdktypes.Delta{
		"reviewer": {say(`{"next":"writer","answer":"Facts confirmed."}`)},
		"writer":   {say(`{"next":"reviewer","answer":"Draft complete."}`)},
	}, "reviewer", "writer")
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 5}})
	root := startWorkflow(t, p, "swarm-run")
	await(t, p, root.ID, runs.Completed)
	done := workflowResult(t, p, root.ID)
	if !strings.Contains(done.Result, `"status":"step_limit"`) || !strings.Contains(done.Result, `"path":["reviewer","writer"]`) {
		t.Fatalf("swarm tool returned %+v", done)
	}
	if got := c.requests("writer"); len(got) != 1 || !strings.Contains(got[0], "Facts confirmed.") {
		t.Fatalf("writer received %v", got)
	}
	if got := c.requests("reviewer"); len(got) != 1 {
		t.Fatalf("reviewer saw %d requests after the step ceiling", len(got))
	}
}

func TestConfiguredAgentWorkflowCannotBypassCalleeApproval(t *testing.T) {
	c := workflowCast(orchestration.Workflow{Name: "brief", Graph: []orchestration.Node{
		{ID: "review", Agent: "reviewer", Brief: "Check the findings."},
	}}, map[string][][]sdktypes.Delta{"reviewer": {say("Should never run.")}}, "reviewer")
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	if _, err := p.SetCallPolicy(t.Context(), tenant, "reviewer", admin.Subject, callpolicy.Policy{
		Callers: callpolicy.Anyone, Approval: callpolicy.Always,
	}); err != nil {
		t.Fatal(err)
	}
	root := startWorkflow(t, p, "held-workflow-run")
	await(t, p, root.ID, runs.Completed)
	done := workflowResult(t, p, root.ID)
	if !strings.Contains(done.Result, "requires a person") {
		t.Fatalf("graph tool returned %+v", done)
	}
	if tree, err := p.Runs.Tree(tenant, root.ID); err != nil || len(tree) != 1 {
		t.Fatalf("workflow bypassed caller policy, tree = %+v, err = %v", tree, err)
	}
}

func TestConfiguredAgentWorkflowWaitsForActionApproval(t *testing.T) {
	c := workflowCast(orchestration.Workflow{Name: "brief", Graph: []orchestration.Node{
		{ID: "review", Agent: "reviewer", Brief: "Check the findings."},
	}}, map[string][][]sdktypes.Delta{"reviewer": {say("Ready.")}}, "reviewer")
	c.continues = true
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	if _, err := p.SetActionPolicy(admin, operations.Scope{Kind: "workspace"},
		map[operations.Category]operations.Level{operations.CallAgents: operations.Ask}, 0); err != nil {
		t.Fatal(err)
	}
	root := ask(t, p, "workflow-action-approval", "lead")
	if tree, err := p.Runs.Tree(tenant, root.ID); err != nil || len(tree) != 1 {
		t.Fatalf("workflow started before approval, tree = %+v, err = %v", tree, err)
	}
	if _, err := p.AnswerQuestion(t.Context(), mo, root.ID, root.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
		t.Fatal(err)
	}
	await(t, p, root.ID, runs.Completed)
	called(t, p, root.ID, "reviewer", runs.Completed)
}

func TestConfiguredAgentWorkflowStopsAllAttachedWorkers(t *testing.T) {
	c := workflowCast(orchestration.Workflow{Name: "brief", Graph: []orchestration.Node{
		{ID: "review", Agent: "reviewer", Brief: "Check the findings."},
		{ID: "risks", Agent: "analyst", Brief: "Identify the remaining risk."},
	}}, map[string][][]sdktypes.Delta{
		"reviewer": {say("Should be stopped.")}, "analyst": {say("Should be stopped.")},
	}, "reviewer", "analyst")
	c.gates = map[string]chan struct{}{"reviewer": make(chan struct{}), "analyst": make(chan struct{})}
	// With only two slots the worker pool may run one of these children at a
	// time. Both children must have been admitted before the first is done.
	p := stage(t, c, platform.Config{Concurrency: 2, Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	root := startWorkflow(t, p, "stop-graph-run")
	var children []runs.Run
	within(t, "two children admitted with only one worker slot free", func() bool {
		var err error
		children, err = p.Runs.Tree(tenant, root.ID)
		return err == nil && len(children) == 3
	})
	if _, err := p.StopRun(t.Context(), admin, root.ID); err != nil {
		t.Fatal(err)
	}
	await(t, p, root.ID, runs.Stopped)
	for _, child := range children {
		if child.ID != root.ID {
			await(t, p, child.ID, runs.Stopped)
		}
	}
}
