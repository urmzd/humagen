package platform

import (
	"testing"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	saigejournal "github.com/urmzd/saige/orchestration/journal"

	"github.com/urmzd/humagen/pkg/runs"
)

// A completed skill test is judged only when its events hold it whole. A
// tool call that began executing and whose result is missing at the end of
// the final attempt is seen, though the completion closes the numbering; a
// call lost there together with its result cannot be, as nothing that
// arrived names it (ported from the second review).
func TestAJudgedSkillTestSeesAMissingToolResult(t *testing.T) {
	const stride = 1 << 20
	run := runs.Run{ID: "r", Status: runs.Completed}
	ev := func(seq uint64, b event.Body) event.Envelope {
		return event.Envelope{Run: "r", Seq: seq, Type: b.Type(), Data: b}
	}
	accepted := ev(1, event.Accepted{})
	started := ev(stride+1, event.Started{Attempt: 1})
	call := ev(stride+2, event.ToolCall{ID: "c", Name: ToolSkillFileRead, Phase: "executing"})
	done := ev(stride+3, event.ToolDone{ID: "c", Name: ToolSkillFileRead, Error: "refused"})
	completed := ev(2*stride, event.Completed{Attempt: 1})

	whole, missing := judgeSkillTest(run, []event.Envelope{accepted, started, call, done, completed})
	if missing != "" || whole.Passed {
		t.Fatalf("whole: %+v, %q", whole, missing)
	}
	if _, missing := judgeSkillTest(run, []event.Envelope{accepted, started, call, completed}); missing != eventsMissing {
		t.Fatalf("a call without its result: %q", missing)
	}
	if _, missing := judgeSkillTest(run, []event.Envelope{started, call, done, completed}); missing != eventsGone {
		t.Fatalf("the oldest events gone: %q", missing)
	}
	// The limit: a call and its result both lost at the end of the final
	// attempt leave nothing to see.
	if lost, missing := judgeSkillTest(run, []event.Envelope{accepted, started, completed}); missing != "" || !lost.Passed {
		t.Fatalf("both lost: %+v, %q", lost, missing)
	}
	// A run that did not complete fails at once, whatever arrived.
	stopped := runs.Run{ID: "r", Status: runs.Stopped}
	if got, missing := judgeSkillTest(stopped, []event.Envelope{started}); missing != "" || got.Passed || got.Reason != "the test did not complete: it stopped" {
		t.Fatalf("stopped: %+v, %q", got, missing)
	}
}

func TestAJudgedSkillTestAllowsTheReservedDualCloseSlot(t *testing.T) {
	const stride = 1 << 20
	run := runs.Run{ID: "r", Status: runs.Completed}
	ev := func(seq uint64, b event.Body) event.Envelope {
		return event.Envelope{Run: run.ID, Seq: seq, Type: b.Type(), Data: b}
	}
	status := func(seq uint64, phase saigetypes.RunPhase, attempt int) event.Envelope {
		t.Helper()
		b, err := saigejournal.EncodeMessage(saigetypes.InternalMsg(saigetypes.StatusPart{Phase: phase, Attempt: attempt}), nil)
		if err != nil {
			t.Fatal(err)
		}
		return ev(seq, b)
	}
	history := []event.Envelope{
		ev(1, event.Accepted{}),
		status(2, saigetypes.RunAccepted, 0),
		ev(stride+1, event.Started{Attempt: 1}),
		status(stride+2, saigetypes.RunStarted, 1),
		ev(stride+3, event.ToolCall{ID: "c", Name: ToolSkillFileRead, Phase: event.PhaseExecuting}),
		ev(stride+4, event.ToolDone{ID: "c", Name: ToolSkillFileRead}),
		status(2*stride-1, saigetypes.RunParked, 1),
		ev(2*stride, event.Parked{Attempt: 1}),
		ev(2*stride+1, event.Resumed{Attempt: 2}),
		status(2*stride+2, saigetypes.RunResumed, 2),
		status(3*stride-1, saigetypes.RunCompleted, 2),
		ev(3*stride, event.Completed{Attempt: 2}),
	}
	if result, missing := judgeSkillTest(run, history); missing != "" || !result.Passed {
		t.Fatalf("dual journal: %+v, %q", result, missing)
	}
	history = append(history[:3], history[4:]...)
	if _, missing := judgeSkillTest(run, history); missing != eventsMissing {
		t.Fatalf("real delivery gap: %q", missing)
	}
}
