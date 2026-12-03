// Command github-review renders a review as a run submits it with the
// submit_review tool, without a token or model. Its synthetic findings
// demonstrate the layout, not repository defects.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/urmzd/humagen/internal/presentation/github"
)

func main() {
	report := github.ReviewReport{
		Format:    github.ReviewFormatV2,
		Submitted: true,
		Title:     "Example review",
		Verdict:   "request_changes",
		Summary:   "Example review: one error, one warning, and one informational finding. These are synthetic fixtures, not findings about this repository.",
		Scope:     &github.ReviewScope{Commit: strings.Repeat("0", 40)},
		Findings: []github.ReviewFinding{
			{ID: "f1", Severity: "error", Title: "Retry duplicates a write", Why: "A retry after a timeout sends the write again with a new request ID.", Suggestion: "Reuse the request ID when retrying."},
			{ID: "f2", Severity: "warning", Title: "Timeout recovery is untested", Why: "The suite covers only the successful response.", Suggestion: "Add a case for a timeout after the server accepts the write."},
			{ID: "f3", Severity: "info", Title: "Delivery remains ordered", Why: "Events still arrive in sequence.", Suggestion: "Preserve per-run ordering during the change."},
		},
	}
	output, err := github.FormatReview(report)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(output)
}
