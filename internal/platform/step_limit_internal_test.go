package platform

import (
	"testing"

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
