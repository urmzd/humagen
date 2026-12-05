package platform

import (
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
)

func submitDone(err string, parent ...string) event.Envelope {
	return event.Envelope{Type: event.TypeToolDone, Data: event.ToolDone{ID: "c", Name: ToolSubmitReview, Result: `{"review_url":"u","id":1}`, Error: err, Parent: parent}}
}

// A run asked for a review passes the check when it made exactly one
// accepted submit_review call; its answer is never read.
func TestTheReviewCheckCountsAcceptedSubmissions(t *testing.T) {
	refused := submitDone("submit_review: approve refused: finding 1 blocks")
	for name, c := range map[string]struct {
		shape  string
		events []event.Envelope
		pass   bool
		reason string
	}{
		"one accepted call":               {shape: wire.ShapeReview, events: []event.Envelope{submitDone("")}, pass: true},
		"a refusal, then an accepted one": {shape: wire.ShapeReview, events: []event.Envelope{refused, submitDone("")}, pass: true},
		"no call":                         {shape: wire.ShapeReview, reason: "did not submit one"},
		"only refused calls":              {shape: wire.ShapeReview, events: []event.Envelope{refused}, reason: "every submit_review call was refused"},
		"two accepted calls":              {shape: wire.ShapeReview, events: []event.Envelope{submitDone(""), submitDone("")}, reason: "submitted 2 times"},
		"a helper's call only":            {shape: wire.ShapeReview, events: []event.Envelope{submitDone("", "parent-call")}, reason: "did not submit one"},
	} {
		t.Run(name, func(t *testing.T) {
			v, applies := checkSubmittedReview(c.shape, c.events)
			if !applies || v.Passed != c.pass || !strings.Contains(v.Reason, c.reason) {
				t.Fatalf("verdict %+v (applies %v), want passed %v with %q", v, applies, c.pass, c.reason)
			}
		})
	}
	if _, applies := checkSubmittedReview(wire.ShapeReply, nil); applies {
		t.Fatal("a reply was checked")
	}
}

// The check reads the shape saved on the run's tag when it started, not
// its agent's instructions, and the run's own tool results.
func TestOnlineReviewCheckUsesTheShapeSavedOnTheRun(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	spec := wire.AgentSpec{Name: "reviewer", Provider: "offline", Model: "offline", SystemPrompt: "Review"}
	if _, err := p.Agents.Create(t.Context(), "t", spec, "test"); err != nil {
		t.Fatal(err)
	}
	record := func(id, shape string) runs.Run {
		tag := wire.NewEvent(wire.Raise{ID: id, Tenant: "t", Agent: "reviewer", Origin: "github", Channel: "github://acme/site/pull/7?head_sha=" + strings.Repeat("a", 40), Text: "Review"})
		if shape != "" {
			wire.SetShape(&tag, shape)
		}
		runID := runtime.RunID("t", tag.ID)
		if err := p.Runs.Record(runID, tag, 1); err != nil {
			t.Fatal(err)
		}
		run, _ := p.Runs.Get("t", runID)
		return run
	}
	reply := record("reply", wire.ShapeReply)
	reply.Answer = "The retry limit is three."
	if verdict, applies := p.onlineFormat(reply); applies {
		t.Fatalf("a plain reply was checked: %+v", verdict)
	}
	review := record("review", wire.ShapeReview)
	review.Answer = `{"format":"humagen.review.v2","title":"Review","verdict":"comment","summary":"Looks good","findings":[]}`
	if verdict, applies := p.onlineFormat(review); !applies || verdict.Passed {
		t.Fatalf("a review written in the answer passed: %+v %v", verdict, applies)
	}
	reviewAppend(t, p, review, 1, time.Now(), event.ToolDone{ID: "c1", Name: ToolSubmitReview, Result: `{"review_url":"https://github.com/acme/site/pull/7#pullrequestreview-1","id":1}`})
	if verdict, applies := p.onlineFormat(review); !applies || !verdict.Passed {
		t.Fatalf("a submitted review failed: %+v %v", verdict, applies)
	}
}
