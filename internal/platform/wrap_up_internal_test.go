package platform

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/integrations/github"
)

// atWrapUpStep calls fn inside a submit_review call that the Humagen SDK
// makes at a turn's wrap-up step, on a runner built with the options the
// platform gives a run asked for a review: fn's context is the one a
// review submitted at that step runs with.
func atWrapUpStep(t *testing.T, fn func(ctx context.Context)) {
	t.Helper()
	reviewAtStep(t, true, false, fn)
}

// reviewAtStep invokes fn in an SDK tool call at an ordinary or wrap-up
// step. When parked, it round-trips the pending batch through JSON, then
// builds a fresh runner as the runtime does for a new attempt.
func reviewAtStep(t *testing.T, wrapUp, park bool, fn func(ctx context.Context)) {
	t.Helper()
	object := sdktypes.ParameterSchema{Type: "object"}
	var called int
	var marked bool
	submit := &sdktypes.ToolFunc{Def: sdktypes.ToolDef{Name: ToolSubmitReview, Description: "Submit the review.", Parameters: object}, Fn: func(ctx context.Context, _ map[string]any) (string, error) {
		called++
		marked = native.AtWrapUpStep(ctx)
		fn(ctx)
		return "submitted", nil
	}}
	lookup := &agenttest.MockTool{Def: sdktypes.ToolDef{Name: "lookup", Description: "Read a file.", Parameters: object}, Result: "package main"}
	withheld := &agenttest.MockTool{Def: sdktypes.ToolDef{Name: "withheld", Description: "Read another file.", Parameters: object}, Result: "found"}
	rev := native.Revision{Name: "reviewer", Version: "1.0.0", Spec: native.Spec{
		Name: "reviewer", Provider: native.ProviderOffline, Model: "scripted", SystemPrompt: "Review the change.",
		Tools: []string{"lookup", "withheld", ToolSubmitReview}, MaxSteps: 4,
	}}
	if wrapUp {
		rev.Spec.MaxSteps = 2
	}
	batch := agenttest.ToolCallResponse("s1", ToolSubmitReview, map[string]any{})
	if park {
		rev.Spec.Approvals = []string{ToolSubmitReview, "withheld"}
		if wrapUp {
			// Even a model that invents a withheld call must not cause
			// a question or run that tool after the batch is resumed.
			batch = append(batch,
				sdktypes.PartStart{Index: 1, Kind: sdktypes.KindToolCall, ID: "w1", Name: "withheld"},
				sdktypes.PartEnd{Index: 1, Part: sdktypes.ToolCallPart{ID: "w1", Name: "withheld", Arguments: map[string]any{}}},
			)
		}
	}
	model := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("l0", "lookup", map[string]any{}),
		batch,
		agenttest.TextResponse("I submitted the review."),
	}}
	review := runtime.Request{RunID: "r", Meta: map[string]string{wire.MetaAnswerShape: wire.ShapeReview}, Definition: rev}
	p := &Platform{}
	run := func(tn native.Turn) native.Result {
		t.Helper()
		opts := slices.Concat(stepLimitOptions(), p.requestAgentOptions(review), []native.Option{
			native.WithTools(native.StaticTools(lookup, withheld, submit)),
			native.WithProvider(native.ProviderOffline, func(native.Spec) (sdktypes.Provider, error) { return model, nil }),
		})
		r, err := native.New(rev, opts...)
		if err != nil {
			t.Fatal(err)
		}
		res, err := r.Run(t.Context(), tn, func(context.Context, event.Body) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := run(native.Turn{Text: "Review the change.", Park: park, Accounting: "r/a1"})
	if park {
		if res.Parked == nil || called != 0 {
			t.Fatalf("the turn = %+v, submitted %d times; want it parked before submitting", res, called)
		}
		if waits := res.Parked.Waits(); len(waits) != 1 || waits[0].CallID != "s1" {
			t.Fatalf("the turn waits on %+v, want only submit_review", waits)
		}
		raw, err := json.Marshal(res.Parked)
		if err != nil {
			t.Fatal(err)
		}
		var resume native.Parked
		if err := json.Unmarshal(raw, &resume); err != nil {
			t.Fatal(err)
		}
		if (resume.WrapUp != nil) != wrapUp || (wrapUp && !slices.Equal(resume.WrapUp.Tools, []string{ToolSubmitReview})) {
			t.Fatalf("the persisted wrap-up step = %+v, want marked with only submit_review: %v", resume.WrapUp, wrapUp)
		}
		w := resume.Waits()[0]
		resume.Answers = map[string]event.Answer{w.CallID: {QuestionID: w.Question.ID, Decision: event.DecisionApprove, By: "ana"}}
		res = run(native.Turn{Text: "Review the change.", Park: true, Accounting: "r/a2", Resume: &resume})
	}
	if res.Parked != nil || res.Forced != wrapUp || res.Text != "I submitted the review." {
		t.Fatalf("the review turn = %+v, want a completed review, forced: %v", res, wrapUp)
	}
	if called != 1 || marked != wrapUp {
		t.Fatalf("submit_review called %d times, at wrap-up %v; want once, at wrap-up %v", called, marked, wrapUp)
	}
	if lookup.CallCount() != 1 || withheld.CallCount() != 0 {
		t.Fatalf("lookup ran %d times, withheld ran %d times; want once and never", lookup.CallCount(), withheld.CallCount())
	}
	reqs := model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("the model was asked %d times, want two steps and the answer (no extra step on resume)", len(reqs))
	}
	if wrapUp && !slices.Equal(offeredTools(reqs[1]), []string{ToolSubmitReview}) {
		t.Fatalf("the last step offered %v, want only submit_review", offeredTools(reqs[1]))
	}
}

// A review submitted at the wrap-up step read only part of the change, so
// it never approves, whatever its verdict, the policy and the checks say,
// and it opens by saying it stopped at its step limit. The same review
// submitted at any other step approves.
func TestAReviewSubmittedAtTheWrapUpStepNeverApproves(t *testing.T) {
	if got := postedEvent(t, cleanApproval()); got != "APPROVE" {
		t.Fatalf("the clean review posted %s at an ordinary step, want APPROVE", got)
	}
	c := cleanApproval()
	c.atWrapUp = true
	review := postedReview(t, c)
	if review.Event != "COMMENT" {
		t.Errorf("the review submitted at the wrap-up step posted %s, want COMMENT", review.Event)
	}
	if !strings.Contains(review.Body, "This review stopped at its step limit.") {
		t.Errorf("the review does not say it stopped at its step limit:\n%s", review.Body)
	}
}

// The host's grant for a review submitted at the wrap-up step never
// approves, read alone: the report carries no step-limit mark here, so this
// is reviewGrant's own guard, apart from the submitter's.
func TestTheGrantForAReviewAtTheWrapUpStepNeverApproves(t *testing.T) {
	st := stageApproval(t, cleanApproval())
	view := transport.View{Tenant: "t", RunID: st.run.ID, Agent: "gatekeeper", Channel: st.target.String()}
	grant, err := st.p.reviewGrant(context.Background(), st.client, view)
	if err != nil || grant.Policy.Approve != presentation.ApproveWhenClean {
		t.Fatalf("the grant at an ordinary step = %+v, %v; want approve when clean", grant.Policy, err)
	}
	for _, park := range []bool{false, true} {
		var atStep github.ReviewGrant
		reviewAtStep(t, true, park, func(ctx context.Context) { atStep, err = st.p.reviewGrant(ctx, st.client, view) })
		if err != nil || atStep.Policy.Approve != wire.ReviewApproveNever {
			t.Fatalf("the grant at the wrap-up step (parked: %v) = %+v, %v; want never", park, atStep.Policy, err)
		}
	}
}

// An approve with a finding the policy blocks on is refused at an ordinary
// step, so the agent submits again. At the wrap-up step there is no step
// left to submit again in: the verdict becomes a comment and the review
// posts, so the run still ends with one. The must-fix finding still asks
// for changes, as it does for any comment verdict.
func TestABlockedApproveAtTheWrapUpStepPostsInsteadOfBeingRefused(t *testing.T) {
	c := cleanApproval()
	c.finding = "error"
	if _, refusal := postedReviewAndRefusal(t, c); !strings.Contains(refusal, "approve refused") {
		t.Fatalf("the blocked approve at an ordinary step was not refused: %q", refusal)
	}
	c.atWrapUp = true
	review, refusal := postedReviewAndRefusal(t, c)
	if refusal != "" {
		t.Fatalf("the blocked approve at the wrap-up step was refused: %s", refusal)
	}
	if review.Event == "APPROVE" || review.Event != "REQUEST_CHANGES" {
		t.Errorf("posted %s, want REQUEST_CHANGES: a comment verdict with a must-fix finding", review.Event)
	}
	if !strings.Contains(review.Body, "This review stopped at its step limit.") {
		t.Errorf("the review does not say it stopped at its step limit:\n%s", review.Body)
	}
}

// A person's approval of the submit_review tool only permits its execution.
// It must not grant a GitHub APPROVE to a review that ran out of steps.
func TestAReviewParkedAtTheWrapUpStepNeverApproves(t *testing.T) {
	for name, tc := range map[string]struct {
		wrapUp  bool
		finding string
		want    string
	}{
		"ordinary":                      {false, "", "APPROVE"},
		"wrap-up":                       {true, "", "COMMENT"},
		"wrap-up with must-fix finding": {true, "error", "REQUEST_CHANGES"},
	} {
		t.Run(name, func(t *testing.T) {
			c := cleanApproval()
			c.atWrapUp, c.parkReview, c.finding = tc.wrapUp, true, tc.finding
			review := postedReview(t, c)
			if review.Event != tc.want {
				t.Errorf("posted %s, want %s", review.Event, tc.want)
			}
			if got := strings.Contains(review.Body, "This review stopped at its step limit."); got != tc.wrapUp {
				t.Errorf("step-limit notice present: %v, want %v: %s", got, tc.wrapUp, review.Body)
			}
		})
	}
}
