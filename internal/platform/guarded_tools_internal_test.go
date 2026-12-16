package platform

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/selector"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/internal/wire"
)

// guardedTurn is one guarded turn's agent and model: tools granted by name
// and resolved from catalog, which may hold tools the agent is not granted.
type guardedTurn struct {
	model   *agenttest.ScriptedProvider
	catalog []sdktypes.Tool
	rev     native.Revision
}

// mockTool is a tool whose definition takes about as many text fields as
// one of the platform's: a description and three described parameters.
func mockTool(name, description string) *agenttest.MockTool {
	props := map[string]sdktypes.PropertyDef{}
	for _, p := range []string{"target", "reason", "limit"} {
		props[p] = sdktypes.PropertyDef{Type: "string", Description: "The " + p + " of the call."}
	}
	return &agenttest.MockTool{
		Def:    sdktypes.ToolDef{Name: name, Description: description, Parameters: sdktypes.ParameterSchema{Type: "object", Properties: props}},
		Result: name + " done",
	}
}

// manyTools are n tools with distinct names and descriptions, more than a
// guarded turn sends whole.
func manyTools(n int) []sdktypes.Tool {
	var out []sdktypes.Tool
	for i := range n {
		out = append(out, mockTool(fmt.Sprintf("admin_tool_%02d", i), fmt.Sprintf("Administer workspace area %02d.", i)))
	}
	return out
}

func newGuardedTurn(granted []string, catalog []sdktypes.Tool, script ...[]sdktypes.Delta) *guardedTurn {
	rev := native.Revision{Name: "humagen", Version: "1.0.0", Spec: native.Spec{
		Name: "humagen", Provider: native.ProviderOffline, Model: "scripted", SystemPrompt: "You coordinate.", Tools: granted,
	}}
	return &guardedTurn{model: &agenttest.ScriptedProvider{Responses: script}, catalog: catalog, rev: rev}
}

// runner builds the turn's runner with a guarded turn's options, new for
// each runner as the runtime builds them per turn.
func (g *guardedTurn) runner(t *testing.T, opts ...native.Option) *native.Runner {
	t.Helper()
	opts = slices.Concat([]native.Option{
		native.WithTools(native.StaticTools(g.catalog...)),
		native.WithProvider(native.ProviderOffline, func(native.Spec) (sdktypes.Provider, error) { return g.model, nil }),
	}, guardedToolOptions(), opts)
	r, err := native.New(g.rev, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func (g *guardedTurn) run(t *testing.T, r *native.Runner, tn native.Turn) native.Result {
	t.Helper()
	res, err := r.Run(context.Background(), tn, func(context.Context, event.Body) error { return nil })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

func offeredTools(c agenttest.ScriptedCall) []string {
	var names []string
	for _, d := range c.Tools {
		names = append(names, d.Name)
	}
	return names
}

func toolDefs(tools []sdktypes.Tool) []sdktypes.ToolDef {
	var defs []sdktypes.ToolDef
	for _, t := range tools {
		defs = append(defs, t.Definition())
	}
	return defs
}

func grants(tools []sdktypes.Tool) []string { return toolNames(toolDefs(tools)) }

// A guarded turn whose tools take more than deferToolsAt fields sends the
// pinned tools it has and tool_search, within the guard's fields; a tool
// the search finds is sent from the next step and can be called.
func TestAGuardedTurnWithManyToolsSendsThePinnedOnesAndFindsTheRest(t *testing.T) {
	t.Parallel()
	admin := manyTools(30)
	core := []sdktypes.Tool{mockTool(ToolGetContext, "Read the conversation."), mockTool(ToolWebSearch, "Search the web.")}
	catalog := slices.Concat(admin, core)
	if n := dataguard.ToolFields(toolDefs(catalog)); n <= deferToolsAt {
		t.Fatalf("the tools take %d fields, want more than %d", n, deferToolsAt)
	}
	g := newGuardedTurn(grants(catalog), catalog,
		agenttest.ToolCallResponse("s1", selector.ToolSearchName, map[string]any{"query": "administer workspace area 17"}),
		agenttest.ToolCallResponse("a1", "admin_tool_17", map[string]any{"target": "area 17"}),
		agenttest.TextResponse("Done."))
	res := g.run(t, g.runner(t), native.Turn{Text: "fix area 17"})
	calls := g.model.Requests()
	if len(calls) != 3 || res.Text != "Done." {
		t.Fatalf("the model was called %d times and the turn answered %q", len(calls), res.Text)
	}
	if got := offeredTools(calls[0]); !slices.Equal(got, []string{ToolGetContext, selector.ToolSearchName, ToolWebSearch}) {
		t.Errorf("the first step offered %v, want the pinned tools and tool_search", got)
	}
	if n := dataguard.ToolFields(calls[0].Tools); n > deferToolsAt {
		t.Errorf("the first step's tools take %d fields, over %d", n, deferToolsAt)
	}
	if got := offeredTools(calls[1]); !slices.Contains(got, "admin_tool_17") || len(got) > 3+toolSearchResults {
		t.Errorf("after the search the step offered %v, want admin_tool_17 and at most %d found", got, toolSearchResults)
	}
	if n := admin[17].(*agenttest.MockTool).CallCount(); n != 1 {
		t.Errorf("the found tool ran %d times, want once", n)
	}
	for _, d := range calls[0].Tools {
		if d.Name == selector.ToolSearchName && d.Description != toolSearchDescription {
			t.Errorf("tool_search tells the model %q", d.Description)
		}
	}
}

// tool_search ranks only the tools the turn was granted: a tool the
// catalog holds for another agent or another person is never found, and a
// call to it fails without running.
func TestToolSearchFindsOnlyTheTurnsOwnTools(t *testing.T) {
	t.Parallel()
	own := manyTools(30)
	others := []sdktypes.Tool{
		mockTool("deploy_production", "Deploy the production service."),
		mockTool(personProviderPrefix+"mail__send_message", "Send an email from another person's mailbox."),
	}
	g := newGuardedTurn(grants(own), slices.Concat(own, others),
		agenttest.ToolCallResponse("s1", selector.ToolSearchName, map[string]any{"query": "deploy the production service"}),
		agenttest.ToolCallResponse("s2", selector.ToolSearchName, map[string]any{"query": "send an email from a mailbox"}),
		agenttest.ToolCallResponse("d1", "deploy_production", map[string]any{}),
		agenttest.TextResponse("I cannot deploy."))
	g.run(t, g.runner(t), native.Turn{Text: "deploy and mail"})
	calls := g.model.Requests()
	if len(calls) != 4 {
		t.Fatalf("the model was called %d times, want 4", len(calls))
	}
	for i, c := range calls {
		for _, d := range c.Tools {
			if d.Name == "deploy_production" || strings.HasPrefix(d.Name, personProviderPrefix) {
				t.Fatalf("step %d offered %s, which the agent is not granted", i+1, d.Name)
			}
		}
		// Only a search result could carry a definition's description.
		if said := fmt.Sprint(c.Messages); strings.Contains(said, "Deploy the production service.") || strings.Contains(said, "another person's mailbox") {
			t.Fatalf("step %d was told of a tool the agent is not granted", i+1)
		}
	}
	for _, o := range others {
		if n := o.(*agenttest.MockTool).CallCount(); n != 0 {
			t.Errorf("%s ran %d times", o.Definition().Name, n)
		}
	}
}

// A guarded turn whose tools fit within deferToolsAt sends them all and
// never tool_search, as an unguarded turn does.
func TestAGuardedTurnWithFewToolsSendsThemAll(t *testing.T) {
	t.Parallel()
	catalog := []sdktypes.Tool{mockTool(ToolGetContext, "Read the conversation."), mockTool("list_alerts", "List alerts.")}
	g := newGuardedTurn(grants(catalog), catalog, agenttest.TextResponse("Hello."))
	g.run(t, g.runner(t), native.Turn{Text: "hi"})
	if got := offeredTools(g.model.Requests()[0]); !slices.Equal(got, []string{ToolGetContext, "list_alerts"}) {
		t.Errorf("the step offered %v, want every tool and no tool_search", got)
	}
}

// The person's plugin tools are sent with the pinned tools while they fit,
// and found like any other tool once they would fill the request again.
func TestThePersonsToolsArePinnedWhileTheyFit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		plugins int
		pinned  bool
	}{
		"two plugin tools":    {2, true},
		"thirty plugin tools": {30, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			person := []sdktypes.Tool{&agenttest.MockTool{Def: sdktypes.ToolDef{Name: toolPersonalPluginSetup, Description: "Check setup."}}}
			for i := range tc.plugins {
				person = append(person, mockTool(fmt.Sprintf("%smail__tool_%02d", personProviderPrefix, i), "A mail tool."))
			}
			catalog := slices.Concat(manyTools(30), []sdktypes.Tool{mockTool(ToolGetContext, "Read the conversation.")}, person)
			g := newGuardedTurn(grants(catalog), catalog, agenttest.TextResponse("Hello."))
			g.run(t, g.runner(t), native.Turn{Text: "hi"})
			got := offeredTools(g.model.Requests()[0])
			for _, p := range person {
				if slices.Contains(got, p.Definition().Name) != tc.pinned {
					t.Fatalf("the step offered %v; want the person's tools sent: %v", got, tc.pinned)
				}
			}
			if n := dataguard.ToolFields(g.model.Requests()[0].Tools); n > deferToolsAt {
				t.Errorf("the step's tools take %d fields, over %d", n, deferToolsAt)
			}
		})
	}
}

// reviewRun runs a review whose agent holds 30 tools beside get_context
// and submit_review, at a step limit of 3, on a runner built with the
// options p gives a run asked for a review. It returns the model calls and
// whether submit_review ran at the wrap-up step.
func reviewRun(t *testing.T, p *Platform) ([]agenttest.ScriptedCall, []bool) {
	t.Helper()
	var atWrapUp []bool
	submit := &sdktypes.ToolFunc{Def: mockTool(ToolSubmitReview, "Submit the review.").Def, Fn: func(ctx context.Context, _ map[string]any) (string, error) {
		atWrapUp = append(atWrapUp, native.AtWrapUpStep(ctx))
		return "submitted", nil
	}}
	catalog := slices.Concat(manyTools(30), []sdktypes.Tool{mockTool(ToolGetContext, "Read the pull request."), submit})
	g := newGuardedTurn(grants(catalog), catalog,
		agenttest.ToolCallResponse("c1", ToolGetContext, map[string]any{"target": "the diff"}),
		agenttest.ToolCallResponse("c2", ToolGetContext, map[string]any{"target": "the tests"}),
		agenttest.ToolCallResponse("r1", ToolSubmitReview, map[string]any{"target": "comment"}),
		agenttest.TextResponse("I submitted the review at my step limit."))
	g.rev.Spec.MaxSteps = 3
	review := runtime.Request{RunID: "r", Meta: map[string]string{wire.MetaAnswerShape: wire.ShapeReview}, Definition: g.rev}
	opts := slices.Concat(stepLimitOptions(), p.requestAgentOptions(review), []native.Option{
		native.WithTools(native.StaticTools(catalog...)),
		native.WithProvider(native.ProviderOffline, func(native.Spec) (sdktypes.Provider, error) { return g.model, nil }),
	})
	r, err := native.New(g.rev, opts...)
	if err != nil {
		t.Fatal(err)
	}
	g.run(t, r, native.Turn{Text: "review"})
	return g.model.Requests(), atWrapUp
}

// A guarded review run gets both the tool policy and the review's wrap-up
// step: its first step sends the pinned tools and tool_search, and its last
// step offers submit_review alone, which it still has because it is
// pinned. An unguarded review run keeps the wrap-up step and sends every
// tool.
func TestAGuardedReviewRunDefersToolsAndKeepsItsWrapUpStep(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		p       *Platform
		guarded bool
	}{
		"guarded":   {&Platform{cfg: Config{ProtectedChat: &ProtectedChat{}}}, true},
		"unguarded": {&Platform{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls, atWrapUp := reviewRun(t, tc.p)
			if len(calls) != 4 {
				t.Fatalf("the model was called %d times, want 3 steps and the forced answer", len(calls))
			}
			first := offeredTools(calls[0])
			if deferred := slices.Contains(first, selector.ToolSearchName) && !slices.Contains(first, "admin_tool_00"); deferred != tc.guarded {
				t.Errorf("the first step offered %v; want the tools deferred: %v", first, tc.guarded)
			}
			if !tc.guarded && len(first) != 32 {
				t.Errorf("the unguarded first step offered %d tools, want all 32", len(first))
			}
			if got := offeredTools(calls[2]); !slices.Equal(got, []string{ToolSubmitReview}) {
				t.Errorf("the wrap-up step offered %v, want submit_review alone", got)
			}
			if !slices.Equal(atWrapUp, []bool{true}) {
				t.Errorf("submit_review ran at the wrap-up step %v, want once, there", atWrapUp)
			}
		})
	}
}

// An approved call to a found tool runs when the turn resumes, in a new
// turn whose policy found nothing yet.
func TestAnApprovedCallToAFoundToolRunsAfterTheTurnResumes(t *testing.T) {
	t.Parallel()
	catalog := slices.Concat(manyTools(30), []sdktypes.Tool{mockTool(ToolSaveAgent, "Save an agent definition.")})
	g := newGuardedTurn(grants(catalog), catalog,
		agenttest.ToolCallResponse("s1", selector.ToolSearchName, map[string]any{"query": "save an agent definition"}),
		agenttest.ToolCallResponse("v1", ToolSaveAgent, map[string]any{"target": "triage"}),
		agenttest.TextResponse("Saved."))
	g.rev.Spec.Approvals = []string{ToolSaveAgent}
	res := g.run(t, g.runner(t), native.Turn{Text: "save triage", Park: true, Accounting: "r/a1"})
	if res.Parked == nil {
		t.Fatalf("the turn did not wait for the approval: %+v", res)
	}
	resume := *res.Parked
	resume.Answers = map[string]event.Answer{}
	for _, w := range res.Parked.Waits() {
		resume.Answers[w.CallID] = event.Answer{QuestionID: w.Question.ID, Decision: event.DecisionApprove, By: "ana"}
	}
	res = g.run(t, g.runner(t), native.Turn{Text: "save triage", Park: true, Accounting: "r/a2", Resume: &resume})
	saved := catalog[len(catalog)-1].(*agenttest.MockTool)
	if res.Parked != nil || saved.CallCount() != 1 || res.Text != "Saved." {
		t.Fatalf("Result = %+v, save_agent ran %d times; want it run once after the approval", res, saved.CallCount())
	}
}

// A tool group's members are deferred and found like any other tool.
func TestAToolGroupsMembersCanBeFound(t *testing.T) {
	t.Parallel()
	members := []sdktypes.Tool{mockTool("acme__create_issue", "Create an issue in the tracker."), mockTool("acme__close_issue", "Close an issue in the tracker.")}
	catalog := manyTools(30)
	g := newGuardedTurn(append(grants(catalog), "mcp:acme"), catalog,
		agenttest.ToolCallResponse("s1", selector.ToolSearchName, map[string]any{"query": "create an issue in the tracker"}),
		agenttest.ToolCallResponse("i1", "acme__create_issue", map[string]any{"target": "bug"}),
		agenttest.TextResponse("Filed."))
	r := g.runner(t, native.WithToolGroups(native.ToolGroup{Name: "mcp:acme", Tools: members}))
	g.run(t, r, native.Turn{Text: "file a bug"})
	calls := g.model.Requests()
	if slices.Contains(offeredTools(calls[0]), "acme__create_issue") || !slices.Contains(offeredTools(calls[1]), "acme__create_issue") {
		t.Errorf("the steps offered %v then %v, want the member found by the search", offeredTools(calls[0]), offeredTools(calls[1]))
	}
	if n := members[0].(*agenttest.MockTool).CallCount(); n != 1 {
		t.Errorf("the found member ran %d times, want once", n)
	}
}

// Only a guarded deployment's turns get the policy, and only a review run
// gets the wrap-up step; a guarded review run gets both.
func TestOnlyGuardedTurnsDeferTools(t *testing.T) {
	t.Parallel()
	guarded, unguarded := &Platform{cfg: Config{ProtectedChat: &ProtectedChat{}}}, &Platform{}
	review := runtime.Request{RunID: "r", Meta: map[string]string{wire.MetaAnswerShape: wire.ShapeReview}}
	review.Definition.Spec.Tools = []string{ToolSubmitReview}
	for name, tc := range map[string]struct {
		p    *Platform
		req  runtime.Request
		want int
	}{
		"unguarded":        {unguarded, runtime.Request{}, 0},
		"guarded":          {guarded, runtime.Request{}, 1},
		"unguarded review": {unguarded, review, 1},
		"guarded review":   {guarded, review, 2},
	} {
		if got := len(tc.p.requestAgentOptions(tc.req)); got != tc.want {
			t.Errorf("%s: %d options, want %d", name, got, tc.want)
		}
	}
}
