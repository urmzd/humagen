package github

import (
	"encoding/json"
	"strings"
	"testing"

	render "github.com/urmzd/saige/orchestration/connectors/github"
)

// stepLimitLine is what a reader sees under an answer the agent was made to
// give at its step limit.
const stepLimitLine = "stopped at its step limit"

// An answer forced at the agent's step limit says so, as a comment and as
// a review, so nobody takes it for finished work. One that finished on its
// own does not.
func TestAForcedAnswerSaysItStoppedAtItsStepLimit(t *testing.T) {
	plain := render.View{Agent: "reader", Status: render.StatusDone, Text: "Two files read."}
	if body := RenderComment(plain, ""); strings.Contains(body, stepLimitLine) {
		t.Fatalf("a finished answer says it stopped early: %q", body)
	}
	forced := plain
	forced.Forced, forced.ForcedReason = true, "agent: max iterations reached"
	if body := RenderComment(forced, ""); !strings.Contains(body, "Two files read.") || !strings.Contains(body, stepLimitLine) {
		t.Fatalf("a forced answer = %q", body)
	}

	clean := testReport()
	clean.Verdict = "approve"
	encoded, _ := json.Marshal(clean)
	review := render.View{Agent: "reviewer", Status: render.StatusDone, Text: string(encoded)}
	if body := RenderReview(review); strings.Contains(body, stepLimitLine) {
		t.Fatalf("a finished review says it stopped early: %q", body)
	}
	review.Forced, review.ForcedReason = true, "agent: max iterations reached"
	body := RenderComment(review, "")
	if !strings.Contains(body, "**1. Duplicate write**") || !strings.HasPrefix(body, "**This review stopped at its step limit.**") || strings.Contains(body, "Looks good to merge") {
		t.Fatalf("a forced review = %q", body)
	}
}
