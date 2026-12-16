package platform_test

import (
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

// A reviewer still reading at its last step is told so and offered only
// submit_review, so it submits what it found before the limit instead of
// reaching it with every tool withheld. The review posts, opens by saying
// it stopped at the step limit, and the run completes with the forced
// answer that follows.
func TestAReviewerAtItsLastStepSubmitsAReview(t *testing.T) {
	f := &fakes{}
	c := &cast{
		says: map[string][][]sdktypes.Delta{"reviewer": {
			lookups(1, "")[0],
			submit("s1", "comment", map[string]any{"severity": "warning", "title": "Unawaited goroutine", "body": "send runs after Do returns.", "path": "retry.go", "line": 2}),
			say("I submitted the review at my step limit; I did not read the tests."),
		}},
		tools: map[string][]string{"reviewer": {"lookup"}},
		shape: map[string]func(*wire.AgentSpec){"reviewer": func(s *wire.AgentSpec) { s.MaxSteps = 2 }},
	}
	cfg := f.config()
	lookup := withLookup()
	cfg.Ext.Catalogs, cfg.Limits = lookup.Ext.Catalogs, lookup.Limits
	p, fake := reviewStageWith(t, f, c, cfg)

	run := askReview(t, p, "review-wrap-up")
	if run.Status != runs.Completed {
		t.Fatalf("run %s: %s", run.Status, run.Error)
	}
	turns := c.turns("reviewer")
	if len(turns) != 3 {
		t.Fatalf("the reviewer's model was asked %d times, want 2 steps and the forced answer", len(turns))
	}
	if !slices.Contains(turns[0].tools, "lookup") {
		t.Errorf("the first step offered %v, want lookup among them", turns[0].tools)
	}
	if !slices.Equal(turns[1].tools, []string{platform.ToolSubmitReview}) {
		t.Errorf("the last step offered %v, want only submit_review", turns[1].tools)
	}
	if sent := c.requests("reviewer"); !strings.Contains(sent[1], "This is your last step before your step limit") {
		t.Errorf("the last step did not carry the wrap-up instruction: %q", sent[1])
	}
	posted := fake.SubmittedReviews()
	if len(posted) != 1 || posted[0].Review.Event != "COMMENT" || !strings.Contains(posted[0].Review.Body, "This review stopped at its step limit.") {
		t.Fatalf("posted %+v, want one comment saying it stopped at the step limit", posted)
	}
	if run.Review == nil || !run.Review.Posted() || !run.Forced {
		t.Fatalf("the run keeps review %+v, forced %v; want the posted review and a forced answer", run.Review, run.Forced)
	}
}
