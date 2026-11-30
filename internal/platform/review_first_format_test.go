package platform

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/flow/event"
	"github.com/urmzd/saige/flow/runtime"
)

// firstFormatAnswer is a review in the first format as Gemini answered a
// prompt that asks for it: the body under the format id.
const firstFormatAnswer = `{"humagen.github.review.v1":{"summary":"Adds a retry. The last error is lost.","comments":["Tests were not run."],"findings":[{"severity":"error","title":"Retry drops the last error","suggestion":"Return the last error.","evidence":[{"observation":"The loop returns nil.","source":"internal/retry/retry.go:45"}],"prompt":"Fix the retry loop"}],"related":[{"title":"Retries","url":"https://example.test/retries"}]}}`

// On a run whose head the host pinned, a review in the first format is
// delivered as a v2 report scoped to that head, through the same checks a
// v2 report passes.
func TestAFirstFormatReviewIsDeliveredAsV2(t *testing.T) {
	p, run, who, at := reviewFixture(t)
	got := p.reviewText(t.Context(), run, firstFormatAnswer, &who, time.Time{})
	var report presentation.ReviewReport
	if err := json.Unmarshal([]byte(got), &report); err != nil {
		t.Fatalf("not a report: %q", got)
	}
	if report.Format != presentation.ReviewFormatV2 || report.Scope == nil || report.Scope.Commit != strings.Repeat("a", 40) || report.Verdict != "comment" || len(report.Findings) != 1 {
		t.Fatalf("not delivered as v2: %+v", report)
	}
	e := reviewAppend(t, p, run, 1, at, event.Completed{Text: firstFormatAnswer})
	if out := p.reviewEvent(t.Context(), e, &who); !strings.Contains(out.Data.(event.Completed).Text, presentation.ReviewFormatV2) {
		t.Fatalf("the event was not converted: %+v", out.Data)
	}
}

// A run with no head pinned and none read keeps a first-format review as
// it was written, as it always rendered, instead of a correction notice.
func TestAFirstFormatReviewWithoutAHeadStaysAsWritten(t *testing.T) {
	p, _, who, at := reviewFixture(t)
	tag := wire.NewEvent(wire.Raise{ID: "unpinned", Tenant: "t", Agent: "reviewer", Origin: runs.OriginAPI, Text: "Review", At: at})
	id := runtime.RunID("t", tag.ID)
	if err := p.Runs.Record(id, tag, 1); err != nil {
		t.Fatal(err)
	}
	run, _ := p.Runs.Get("t", id)
	if got := p.reviewText(t.Context(), run, firstFormatAnswer, &who, time.Time{}); got != firstFormatAnswer {
		t.Fatalf("changed without a head: %q", got)
	}
}
