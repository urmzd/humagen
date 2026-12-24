package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/turn"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/prompts"
	"github.com/urmzd/humagen/pkg/runs"
)

// A candidate that ran out of steps did not finish its case: its partial
// answer is not scored, as a parked or stopped one is not.
func TestAnEvalCandidateForcedAtItsStepLimitDidNotFinish(t *testing.T) {
	forced := turn.Func(func(context.Context, turn.Pinned, turn.Input, func(context.Context, event.Body) error) (turn.Result, error) {
		return turn.Result{Text: "Looks fine.", Forced: true, ForcedReason: "agent: max iterations reached"}, nil
	})
	p, err := New(Config{Workspace: t.TempDir(), Runtime: forced, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	spec := wire.AgentSpec{Name: "checker", Provider: "offline", Model: "offline", SystemPrompt: "Check it."}
	answer, err := p.evaluateCandidate(t.Context(), "acme", spec, prompts.Snapshot{})(t.Context(), evals.Case{ID: "c1", Input: "Is it fine?"})
	if err == nil {
		t.Fatalf("a forced answer was scored: %q", answer)
	}
}

// Every path that hands a called run's answer to another agent says when
// that answer was given at the agent's step limit: an @mention answer the
// caller copies, and a run result passed as call input.
func TestEveryPathToACalledAnswerNotesAForcedAnswer(t *testing.T) {
	p, run, _, at := reviewFixture(t)
	p.Runs.Observe(reviewAppend(t, p, run, 1, at.Add(time.Second), event.Completed{Text: "Two files read.", Forced: true, ForcedReason: "agent: max iterations reached"}))
	done, err := p.Runs.Get("t", run.ID)
	if err != nil || done.Status != runs.Completed || !done.Forced {
		t.Fatalf("the run = %+v, %v", done, err)
	}
	mentioned, _, err := p.awaitMentioned(t.Context(), done, done)
	if err != nil || !strings.Contains(mentioned, "reached its step limit") || !strings.HasSuffix(mentioned, "Two files read.") {
		t.Fatalf("the mentioned answer = %q, %v", mentioned, err)
	}
	part, err := p.resolveCallPart(t.Context(), "t", call.RunResultPart{Run: run.ID})
	if err != nil || !strings.Contains(part, "reached its step limit") || !strings.HasSuffix(part, "Two files read.") {
		t.Fatalf("the run result part = %q, %v", part, err)
	}
}

// An online eval does not pass a run whose answer was forced at its step
// limit: the run completed, but its work did not.
func TestAnOnlineEvalFailsARunForcedAtItsStepLimit(t *testing.T) {
	p, run, _, at := reviewFixture(t)
	p.Runs.Observe(reviewAppend(t, p, run, 1, at.Add(time.Second), event.Completed{Text: "Two files read.", Forced: true, ForcedReason: "agent: max iterations reached"}))
	done, _ := p.Runs.Get("t", run.ID)
	// A failed online eval raises a health alert, which needs the
	// workspace's agents; the eval itself is saved first.
	_ = p.scoreOnline(done)
	got, err := p.Evals.Online("t", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	for _, v := range got.Verdicts {
		failed = failed || (v.Check == "step_limit" && !v.Passed)
	}
	if got.Passed || !failed {
		t.Fatalf("the online eval = %+v, want it failed on step_limit", got)
	}
}
