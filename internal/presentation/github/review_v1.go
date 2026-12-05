package github

import (
	"fmt"

	"github.com/urmzd/humagen/internal/legacy"
)

// The first review format, humagen.github.review.v1, and its id from
// before the rename, humagen.github.review.v1, are old names (internal/legacy).
// Stored agents' prompts still ask for them. A report in either has the
// fields v2 kept (summary, comments, findings with severity, title,
// suggestion, evidence and prompt, and related links) and none it added: a
// title, a verdict, the reviewed commit, finding ids, locations and changes.

// IsFirstFormat reports whether format is the first review format, under
// either of its ids.
func IsFirstFormat(format string) bool { return legacy.IsFirstReviewFormat(format) }

// firstFormatTitle is the title a report in the first format, which had
// none, takes as v2.
const firstFormatTitle = "Review"

// UpgradeFirstFormat reads a report in the first format as v2: titled
// Review, the comment verdict (the first format had no verdict, so it never
// approves), and an id for each finding. The reviewed commit is left to Pin.
// Any other report is left as it is. Only the provenance check (reviewText
// in internal/platform) and the format check (ParseAnswer) call it, so no
// v2 report reaches delivery without the provenance check.
func (r *ReviewReport) UpgradeFirstFormat() {
	if !IsFirstFormat(r.Format) {
		return
	}
	r.Format, r.Verdict = ReviewFormatV2, "comment"
	if r.Title == "" {
		r.Title = firstFormatTitle
	}
	r.Findings = append([]ReviewFinding(nil), r.Findings...)
	seen := map[string]bool{}
	for i := range r.Findings {
		seen[r.Findings[i].ID] = true
	}
	for i := range r.Findings {
		if r.Findings[i].ID != "" {
			continue
		}
		for n := i + 1; ; n++ {
			if id := fmt.Sprintf("f%d", n); !seen[id] {
				r.Findings[i].ID, seen[id] = id, true
				break
			}
		}
	}
}
