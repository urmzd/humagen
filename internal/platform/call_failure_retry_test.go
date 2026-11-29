package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/saige/agent/agenttest"
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/flow/event"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
)

// calling is one agent call with its own call id, as a provider gives each
// call.
func calling(id, agent, brief string) []saigetypes.Delta {
	return agenttest.ToolCallResponse(id, platform.ToolAgent, map[string]any{"agent": agent, "title": "Ask " + agent, "brief": brief})
}

// failures is every failure a run published, in order: one per attempt.
func failures(p *platform.Platform, runID string) []event.Failed {
	var out []event.Failed
	for _, e := range kept(p.Journal.Events(tenant, []string{runID})) {
		switch f := e.Data.(type) {
		case event.Failed:
			out = append(out, f)
		case *event.Failed:
			out = append(out, *f)
		}
	}
	return out
}

// calledRuns is the runs a run's agent calls started, in order, each once.
func calledRuns(p *platform.Platform, runID string) []string {
	var out []string
	for _, e := range kept(p.Journal.Events(tenant, []string{runID})) {
		var a event.Action
		switch b := e.Data.(type) {
		case event.Action:
			a = b
		case *event.Action:
			a = *b
		}
		if id, ok := strings.CutPrefix(a.Address, "run:"); ok && a.Name == platform.ToolAgent && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// endedForGood reports whether a run published a failure that ended it.
func endedForGood(p *platform.Platform, runID string) bool {
	return slices.ContainsFunc(failures(p, runID), func(f event.Failed) bool { return f.Terminal })
}

// modelFails is a model call that fails as a provider reports it.
func modelFails(kind saigetypes.ErrorKind) []error {
	fails := make([]error, 16)
	for i := range fails {
		fails[i] = &saigetypes.ProviderError{Provider: "offline", Model: "offline", Kind: kind, Err: errors.New("refused")}
	}
	return fails
}

// A caller whose turn ends at the tool error limit is not retried when every
// call that failed was a call to an agent whose own run failed in a way a
// retry repeats: another attempt would call that agent again to the same end.
func TestACallerIsNotRetriedWhenTheAgentItCalledFailsTheSameWayEveryTime(t *testing.T) {
	c := &cast{
		says: map[string][][]saigetypes.Delta{
			"lead":   {calling("call-1", "helper", "Write the report"), calling("call-2", "helper", "Write the report again"), say("unreached")},
			"helper": {},
		},
		// The prompt does not fit the helper's model: the same input meets
		// the same limit on every attempt.
		errs:  map[string][]error{"helper": modelFails(saigetypes.ErrorKindContextLength)},
		spawn: map[string][]string{"lead": {"helper"}},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 8}, Backoff: func(int) time.Duration { return time.Millisecond }})
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "calls-fail-for-good", Agent: "lead", Text: "Start"})
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, r.ID, runs.Failed)
	got := failures(p, r.ID)
	if len(got) != 1 || !got[0].Terminal {
		logEvents(t, p, r.ID)
		t.Fatalf("the caller failed %d times, want once and for good: %+v", len(got), got)
	}
	if !strings.Contains(done.Error, saigetypes.ErrToolErrorLimit.Error()) {
		t.Fatalf("the caller's failure does not say what ended it: %q", done.Error)
	}
	called := calledRuns(p, r.ID)
	if len(called) != 2 || !endedForGood(p, called[0]) || !endedForGood(p, called[1]) {
		t.Fatalf("the caller's calls made %v, want two runs that each failed for good", called)
	}
	c.mu.Lock()
	leads, helpers := c.instances["lead"], c.instances["helper"]
	c.mu.Unlock()
	if leads != 1 || helpers != 2 {
		t.Fatalf("lead ran %d times and helper %d, want 1 and 2", leads, helpers)
	}
}

// A caller whose called agent failed after its attempts ran out, on a fault
// that may pass, is retried as before: the next attempt may find the agent
// answering.
func TestACallerIsRetriedWhenTheAgentItCalledFailedOnAPassingFault(t *testing.T) {
	c := &cast{
		says: map[string][][]saigetypes.Delta{
			"lead":   {calling("call-1", "helper", "Write the report"), calling("call-2", "helper", "Write the report again"), say("unreached")},
			"helper": {},
		},
		errs:  map[string][]error{"helper": modelFails(saigetypes.ErrorKindUnavailable)},
		spawn: map[string][]string{"lead": {"helper"}},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 8}, Backoff: func(int) time.Duration { return time.Millisecond }})
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "calls-fail-passing", Agent: "lead", Text: "Start"})
	if err != nil {
		t.Fatal(err)
	}
	within(t, "the caller's first attempt failed and a second started", func() bool {
		got := failures(p, r.ID)
		return len(got) >= 2
	})
	if got := failures(p, r.ID); got[0].Terminal || !strings.Contains(got[0].Error, saigetypes.ErrToolErrorLimit.Error()) {
		t.Fatalf("the caller's first failure = %+v, want the tool error limit, retried", got[0])
	}
	// The agent it called was itself retried, and no failure of its own
	// ended it: its attempts ran out.
	called := calledRuns(p, r.ID)
	if len(called) == 0 {
		t.Fatal("the caller's calls started no run")
	}
	for _, id := range called[:1] {
		if got := failures(p, id); len(got) < 2 || endedForGood(p, id) {
			t.Fatalf("the called run failed %+v, want several failures and none that ended it", got)
		}
	}
}

// A tool error limit from an ordinary tool is retried as before: a tool's
// fault may be a passing one.
func TestACallerIsRetriedWhenAnOrdinaryToolKeepsFailing(t *testing.T) {
	c := &cast{
		says: map[string][][]saigetypes.Delta{"lead": {
			agenttest.ToolCallResponse("read-1", platform.ToolFileRead, map[string]any{"path": "missing-1.md"}),
			agenttest.ToolCallResponse("read-2", platform.ToolFileRead, map[string]any{"path": "missing-2.md"}),
			say("unreached"),
		}},
		tools: map[string][]string{"lead": {platform.ToolFileRead}},
	}
	p := stage(t, c, platform.Config{Backoff: func(int) time.Duration { return time.Millisecond }})
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "tool-fails", Agent: "lead", Text: "Start"})
	if err != nil {
		t.Fatal(err)
	}
	within(t, "the caller's first attempt failed and a second started", func() bool { return len(failures(p, r.ID)) >= 2 })
	if got := failures(p, r.ID); got[0].Terminal || !strings.Contains(got[0].Error, saigetypes.ErrToolErrorLimit.Error()) {
		t.Fatalf("the caller's first failure = %+v, want the tool error limit, retried", got[0])
	}
}

// One ordinary tool failing among the calls keeps the turn retried, though
// the agent called beside it failed for good.
func TestACallerIsRetriedWhenAnOrdinaryToolFailedAmongItsAgentCalls(t *testing.T) {
	c := &cast{
		says: map[string][][]saigetypes.Delta{
			"lead": {
				calling("call-1", "helper", "Write the report"),
				agenttest.ToolCallResponse("read-1", platform.ToolFileRead, map[string]any{"path": "missing-1.md"}),
				say("unreached"),
			},
			"helper": {},
		},
		errs:  map[string][]error{"helper": modelFails(saigetypes.ErrorKindContextLength)},
		spawn: map[string][]string{"lead": {"helper"}},
		tools: map[string][]string{"lead": {platform.ToolFileRead}},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 8}, Backoff: func(int) time.Duration { return time.Millisecond }})
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "mixed-fails", Agent: "lead", Text: "Start"})
	if err != nil {
		t.Fatal(err)
	}
	within(t, "the caller's first attempt failed and a second started", func() bool { return len(failures(p, r.ID)) >= 2 })
	if got := failures(p, r.ID); got[0].Terminal || !strings.Contains(got[0].Error, saigetypes.ErrToolErrorLimit.Error()) {
		t.Fatalf("the caller's first failure = %+v, want the tool error limit, retried", got[0])
	}
	if called := calledRuns(p, r.ID); len(called) != 1 || !endedForGood(p, called[0]) {
		t.Fatalf("the caller's call made %v, want one run that failed for good", called)
	}
}
