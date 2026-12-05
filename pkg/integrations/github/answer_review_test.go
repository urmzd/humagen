package github_test

import (
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	transport "github.com/urmzd/saige/orchestration/connectors/github"
)

// answerReview reads a run's answer as the review the sink posts, as a
// deploy from before submit_review did. The sink still posts the approvals
// runs submit, through the same path; these tests drive that path with an
// answer instead of a submitted review.
func answerReview(v transport.View) (presentation.ReviewReport, bool, error) {
	report, ok := presentation.ParseReview(v.Text, presentation.TargetOf(v.Channel).Head)
	return report, ok && report.Format == presentation.ReviewFormatV2, nil
}

// answerReviewThrough is answerReview after the host's provenance check.
func answerReviewThrough(text func(transport.View) (string, error)) func(transport.View) (presentation.ReviewReport, bool, error) {
	return func(v transport.View) (presentation.ReviewReport, bool, error) {
		if text != nil {
			t, err := text(v)
			if err != nil {
				return presentation.ReviewReport{}, true, err
			}
			v.Text = t
		}
		return answerReview(v)
	}
}
