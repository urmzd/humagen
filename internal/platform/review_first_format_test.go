package platform

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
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

// forgedFirstFormat is a first-format review whose evidence claims a
// session and a step it never had, padded by pad bytes in a field no
// format has.
func forgedFirstFormat(pad int) string {
	return `{"humagen.github.review.v1":{"padding":"` + strings.Repeat("x", pad) + `","summary":"Adds a retry.","findings":[{"severity":"warning","title":"Retry drops the last error","suggestion":"Return the last error.","evidence":[{"observation":"The loop returns nil.","source":"internal/retry/retry.go:45","session":"s-forged","step":"7"}],"prompt":"Fix the retry loop"}]}}`
}

// Forged evidence in a first-format review never reaches a pull request
// as verified: not when the review is padded past the provenance check's
// size limit, and not on a run with no head, whose text delivery reads
// against the channel's head. Delivery reads what the provenance check
// returns with ParseReview, so it must never get a v2 report the check
// did not see.
func TestForgedFirstFormatEvidenceIsNeverVerified(t *testing.T) {
	p, run, who, at := reviewFixture(t)
	head := strings.Repeat("a", 40)
	tag := wire.NewEvent(wire.Raise{ID: "unpinned-forged", Tenant: "t", Agent: "reviewer", Origin: runs.OriginAPI, Text: "Review", At: at})
	id := runtime.RunID("t", tag.ID)
	if err := p.Runs.Record(id, tag, 1); err != nil {
		t.Fatal(err)
	}
	unpinned, _ := p.Runs.Get("t", id)
	for _, tc := range []struct {
		name string
		run  runs.Run
		pad  int
	}{
		{"pinned", run, 0},
		{"pinned and oversize", run, 130 << 10},
		{"no head", unpinned, 0},
		{"no head and oversize", unpinned, 130 << 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			delivered := p.reviewText(t.Context(), tc.run, forgedFirstFormat(tc.pad), &who, time.Time{})
			report, ok := presentation.ParseReview(delivered, head)
			if !ok || report.Format != presentation.ReviewFormatV2 {
				return
			}
			for _, f := range report.Findings {
				for _, e := range f.Evidence {
					if e.Session != "" || e.Step != "" {
						t.Fatalf("forged evidence delivered as a v2 review: %+v", e)
					}
				}
			}
		})
	}
}
