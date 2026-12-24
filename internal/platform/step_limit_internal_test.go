package platform

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
)

// The agents that read a lot ship with a higher step limit: each reviewer
// and the skill runner 32, the analyst 20. The others take the platform's
// default.
func TestBuiltinsShipWithTheirStepLimits(t *testing.T) {
	p := &Platform{cfg: Config{TestBuiltinProvider: "offline", TestBuiltinModel: "offline"}}
	want := map[string]int{
		BuiltinCodeReviewer: ReviewerMaxSteps, BuiltinSecurityReviewer: ReviewerMaxSteps, BuiltinArchitectReviewer: ReviewerMaxSteps,
		BuiltinQAReviewer: ReviewerMaxSteps, BuiltinSkillRunner: ReviewerMaxSteps, BuiltinAnalyst: AnalystMaxSteps,
		BuiltinCoder: ReviewerMaxSteps,
	}
	seen := 0
	for _, s := range p.keptSpecs() {
		if got := s.MaxSteps; got != want[s.Name] {
			t.Errorf("%s ships with max_steps %d, want %d", s.Name, got, want[s.Name])
		}
		if _, ok := want[s.Name]; !ok {
			continue
		}
		seen++
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of the %d agents with their own limit", seen, len(want))
	}
	if ReviewerMaxSteps > wire.MaxStepsLimit || AnalystMaxSteps <= DefaultMaxSteps || ReviewerMaxSteps <= AnalystMaxSteps {
		t.Fatalf("limits out of order: default %d, analyst %d, reviewer %d, ceiling %d", DefaultMaxSteps, AnalystMaxSteps, ReviewerMaxSteps, wire.MaxStepsLimit)
	}
}

// The approval agent fails at its step limit rather than decide a call on
// a forced answer: the call then waits for a person. Other agents answer.
func TestOnlyTheApprovalAgentFailsAtItsStepLimit(t *testing.T) {
	if !failsAtStepLimit(wire.AgentSpec{Name: BuiltinApprover}) {
		t.Error("the approval agent would answer at its step limit")
	}
	for _, name := range []string{BuiltinCodeReviewer, BuiltinAnalyst, "custom"} {
		if failsAtStepLimit(wire.AgentSpec{Name: name}) {
			t.Errorf("%s fails at its step limit", name)
		}
	}
}

// Even if a request is shaped as a review, the approval agent must fail
// at its step limit instead of receiving a forced model call that could
// decide the held action without finishing its checks.
func TestTheApprovalAgentCannotDecideAtItsStepLimit(t *testing.T) {
	lookup := mockTool("lookup", "Check the action.")
	submit := mockTool(ToolSubmitReview, "Submit a review.")
	model := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("l0", "lookup", map[string]any{"target": "first"}),
		agenttest.ToolCallResponse("l1", "lookup", map[string]any{"target": "second"}),
		agenttest.TextResponse("APPROVE"),
	}}
	rev := native.Revision{Name: BuiltinApprover, Version: "1.0.0", Spec: native.Spec{
		Name: BuiltinApprover, Provider: native.ProviderOffline, Model: "scripted", SystemPrompt: "Check the action.",
		Tools: []string{"lookup", ToolSubmitReview}, MaxSteps: 2,
		FailAtStepLimit: failsAtStepLimit(wire.AgentSpec{Name: BuiltinApprover}),
	}}
	req := runtime.Request{RunID: "r", Meta: map[string]string{wire.MetaAnswerShape: wire.ShapeReview}, Definition: rev}
	p := &Platform{}
	opts := slices.Concat(stepLimitOptions(), p.requestAgentOptions(req), []native.Option{
		native.WithTools(native.StaticTools(lookup, submit)),
		native.WithProvider(native.ProviderOffline, func(native.Spec) (sdktypes.Provider, error) { return model, nil }),
	})
	r, err := native.New(rev, opts...)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(t.Context(), native.Turn{Text: "Decide the action."}, func(context.Context, event.Body) error { return nil })
	if !errors.Is(err, sdktypes.ErrMaxIterations) || res.Forced || strings.Contains(res.Text, "APPROVE") {
		t.Fatalf("approval result = %+v, %v; want a failure at the step limit without a decision", res, err)
	}
	if model.CallCount() != 2 || lookup.CallCount() != 2 || submit.CallCount() != 0 {
		t.Fatalf("model calls %d, checks %d, submissions %d; want 2, 2, 0", model.CallCount(), lookup.CallCount(), submit.CallCount())
	}
}
