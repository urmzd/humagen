package github

import (
	"context"
	"errors"
	"fmt"
	"strings"

	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/saige/flow/address"
	"github.com/urmzd/saige/flow/connector"
	transport "github.com/urmzd/saige/flow/connectors/github"
)

// ApproveRefused is a submitted review whose approving verdict has a finding
// the agent's policy blocks on. Nothing was posted; Reason says why, in
// words the agent reads and corrects its review by.
type ApproveRefused struct{ Reason string }

func (e *ApproveRefused) Error() string { return "approve refused: " + e.Reason }

// ErrNoReviews is a review submitted through a connector that posts none.
var ErrNoReviews = transport.ErrNoReviews

// ErrHeadMoved is a review of a commit that is no longer the pull request's
// head. Nothing was posted.
var ErrHeadMoved = errors.New("github: the pull request's head moved off the reviewed commit")

// Submitted is what SubmitReview posted: the GitHub event, which is the one
// posted, never the one planned, and GitHub's id and address.
type Submitted struct {
	Event string
	ID    int64
	URL   string
}

// SubmitReview posts the review a run submitted with the submit_review tool,
// on the pull request and head v's channel pins, through saige's
// SubmitReview: the one place a submitted review is posted. The host
// chooses the event (ReviewEvent) when it posts, for the head it posts on,
// never the model:
//
//   - an approving verdict with a finding at or above the policy's
//     block_on is refused with *ApproveRefused and posts nothing, so the
//     agent reads why and submits again;
//   - an approving verdict the policy or the facts do not allow otherwise
//     (checks not green, a draft, approve never) posts as a comment;
//   - an approval posts only when the transport's MayApprove hook agrees,
//     and a no posts a comment.
//
// Submitted names the event actually posted. A head that moved since the
// run pinned it is ErrHeadMoved. Callers claim the run's one review first
// (runs.Index.ClaimReview); saige's SubmitReview is safe to call twice for
// one run and head, and returns the review posted for them.
func (c *Connector) SubmitReview(ctx context.Context, v transport.View, report presentation.ReviewReport) (Submitted, error) {
	if c.submit == nil {
		return Submitted{}, ErrNoReviews
	}
	return c.submit(ctx, v, report)
}

// submitter is SubmitReview for a connector that posts native reviews.
func (c *Connector) submitter(cfg Config, pending *approvals, mayApprove bool) func(context.Context, transport.View, presentation.ReviewReport) (Submitted, error) {
	return func(ctx context.Context, v transport.View, report presentation.ReviewReport) (Submitted, error) {
		target, err := address.Parse(v.Channel)
		if err != nil {
			return Submitted{}, fmt.Errorf("github: a review needs a pull request")
		}
		owner, repo, number, ok := pullOf(v.Channel)
		head, _ := target.Param("head_sha")
		if !ok || !transport.ValidSHA(head) {
			return Submitted{}, fmt.Errorf("github: a review needs a pull request at a pinned head")
		}
		ref := transport.Ref{Owner: owner, Repo: repo, Number: number}
		report.Pin(head)
		planned := ""
		result, err := c.Connector.SubmitReview(ctx, target, v, func(files []transport.ContextFile) (transport.Review, error) {
			decideCtx, cancel := context.WithTimeout(ctx, reviewDecisionTimeout)
			defer cancel()
			policy, facts, err := reviewDecision(decideCtx, cfg, v, report)
			if err != nil {
				return transport.Review{}, err
			}
			if !mayApprove {
				policy.Approve = "never"
			}
			if reason := presentation.ApproveBlocked(report, policy); reason != "" {
				return transport.Review{}, &ApproveRefused{Reason: reason}
			}
			review, err := presentation.NativeReview(report, files, presentation.TargetOf(v.Channel), policy, facts)
			if err != nil {
				return transport.Review{}, err
			}
			if review.Event == "APPROVE" {
				// MayApprove decides again, reading this plan.
				pending.plan(v, report)
			}
			dismissStale(decideCtx, cfg, c.Connector, ref, v.Agent, review.CommitID, review.Event)
			// Which agent wrote it is kept before it posts, by the marker
			// saige posts it with, so its own later approval may replace a
			// change request.
			if err := recordReviewAgent(decideCtx, cfg, v, review.CommitID); err != nil {
				return transport.Review{}, err
			}
			review.Body = markedReviewBody(review.Body, sessionLink(cfg, v), "", v.Agent)
			planned = review.Event
			return review, nil
		})
		if err != nil {
			if errors.Is(err, connector.ErrUndeliverable) && strings.Contains(err.Error(), "head changed") {
				return Submitted{}, fmt.Errorf("%w: %v", ErrHeadMoved, err)
			}
			return Submitted{}, err
		}
		event := planned
		if event == "" || event == "APPROVE" {
			// A review posted before, or an approval MayApprove may have
			// posted as a comment: the event is what GitHub lists.
			event = c.postedEvent(ctx, ref, result.ID, event)
		}
		return Submitted{Event: event, ID: result.ID, URL: result.URL}, nil
	}
}

// postedEvent is the event GitHub lists review id with on ref, or fallback
// when it cannot be read.
func (c *Connector) postedEvent(ctx context.Context, ref transport.Ref, id int64, fallback string) string {
	own, err := c.OwnReviews(ctx, ref.Owner, ref.Repo, ref.Number)
	if err != nil {
		return fallback
	}
	for _, row := range own {
		if row.ID != id {
			continue
		}
		switch row.State {
		case "APPROVED":
			return "APPROVE"
		case "CHANGES_REQUESTED":
			return "REQUEST_CHANGES"
		case "COMMENTED":
			return "COMMENT"
		}
	}
	return fallback
}
