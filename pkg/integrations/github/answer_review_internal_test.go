package github

import (
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	transport "github.com/urmzd/saige/orchestration/connectors/github"
)

// answerReviewIn reads a run's answer as the review the sink posts, as a
// deploy from before submit_review did (answer_review_test.go).
func answerReviewIn(v transport.View) (presentation.ReviewReport, bool, error) {
	report, ok := presentation.ParseReview(v.Text, presentation.TargetOf(v.Channel).Head)
	return report, ok && report.Format == presentation.ReviewFormatV2, nil
}
