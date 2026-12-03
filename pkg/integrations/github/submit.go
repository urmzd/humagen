package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/saige/flow/address"
	transport "github.com/urmzd/saige/flow/connectors/github"
)

// ApproveRefused is a submitted review whose approving verdict the host's
// policy does not post as an approval. Nothing was posted; Reason says why,
// in words the agent reads and corrects its review by.
type ApproveRefused struct{ Reason string }

func (e *ApproveRefused) Error() string { return "approve refused: " + e.Reason }

// ErrNoReviews is a review submitted through a connector that posts none.
var ErrNoReviews = errors.New("github: this installation posts no native reviews")

// Submitted is what SubmitReview did with a review: the GitHub event it was
// posted with, and GitHub's id and address for it. An approval is posted by
// the review sink when the run's answer is delivered, since only the sink
// holds saige's approval grant: Pending is then true and ID and URL are
// zero until it posts.
type Submitted struct {
	Event   string
	ID      int64
	URL     string
	Pending bool
}

// SubmitReview posts the review a run submitted with the submit_review
// tool, on the pull request and head v's channel pins. The host chooses
// the event (ReviewEvent), never the model: an approving verdict the
// policy and the facts do not approve is refused with *ApproveRefused and
// posts nothing, so the agent reads why and submits again. A comment or a
// change request posts now, with its findings as inline comments on the
// lines of the diff. An approval the policy allows is planned for the
// review sink, which posts it when the run's answer is delivered, asking
// MayApprove again.
//
// It is idempotent on the tenant, the run and the head: a review this
// connector already posted for them (by its submitted marker) is returned
// and nothing is posted, so a retried or replayed call never posts twice.
func (c *Connector) SubmitReview(ctx context.Context, v transport.View, report presentation.ReviewReport) (Submitted, error) {
	if c.submit == nil {
		return Submitted{}, ErrNoReviews
	}
	return c.submit(ctx, v, report)
}

// submittedMarkerPrefix opens the hidden line a review SubmitReview posted
// carries. The review sink never finds it as one of its own, so a run's
// delivery posts no second review.
const submittedMarkerPrefix = "<!-- humagen-review-submitted:"

// SubmittedMarker is the hidden line a review submitted for a run of tenant
// on commit carries.
func SubmittedMarker(tenant, run, commit string) string {
	sum := sha256.Sum256([]byte(tenant + "\x00" + run + "\x00" + strings.ToLower(commit)))
	return submittedMarkerPrefix + hex.EncodeToString(sum[:]) + " -->"
}

// submitter is SubmitReview for a connector that posts native reviews.
func (c *Connector) submitter(cfg Config, mayApprove bool) func(context.Context, transport.View, presentation.ReviewReport) (Submitted, error) {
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
		if v.Tenant == "" || v.RunID == "" || v.Tenant != cfg.Tenant && cfg.Tenant != "" {
			return Submitted{}, fmt.Errorf("github: a review needs its run, in this installation's workspace")
		}
		ref := transport.Ref{Owner: owner, Repo: repo, Number: number}
		report.Pin(head)
		marker := SubmittedMarker(v.Tenant, v.RunID, head)
		own, err := c.OwnReviews(ctx, owner, repo, number)
		if err != nil {
			return Submitted{}, err
		}
		for _, row := range own {
			if strings.EqualFold(row.CommitID, head) && strings.Contains(row.Body, marker) {
				return Submitted{Event: postedEvent(row.State), ID: row.ID, URL: row.URL}, nil
			}
		}
		files, subject, err := readPinned(ctx, cfg, ref, head)
		if err != nil {
			return Submitted{}, err
		}
		decideCtx, cancel := context.WithTimeout(ctx, reviewDecisionTimeout)
		defer cancel()
		policy, facts, err := reviewDecision(decideCtx, cfg, v, report)
		if err != nil {
			return Submitted{}, err
		}
		if !mayApprove {
			policy.Approve = "never"
		}
		// What GitHub says of the pull request now, over what the run
		// started with: a draft is never approved, and an author whose ID
		// changed is no one known.
		facts.Draft = subject.Draft
		if facts.AuthorID > 0 && subject.User.ID != facts.AuthorID {
			facts.AuthorID = 0
		}
		if reason := presentation.ApproveRefusal(report, policy, facts); reason != "" {
			return Submitted{}, &ApproveRefused{Reason: reason}
		}
		review, err := presentation.NativeReview(report, files, presentation.TargetOf(v.Channel), policy, facts)
		if err != nil {
			return Submitted{}, err
		}
		if review.Event == "APPROVE" {
			// Only the review sink approves. The run's delivery posts it,
			// after MayApprove decides again.
			return Submitted{Event: "APPROVE", Pending: true}, nil
		}
		dismissStale(decideCtx, cfg, c.Connector, ref, v.Agent, review.CommitID, review.Event)
		review.Body = markedReviewBody(review.Body, sessionLink(cfg, v), "", v.Agent) + "\n\n" + marker
		api, ok := cfg.API.(transport.ReviewAPI)
		if !ok {
			return Submitted{}, ErrNoReviews
		}
		result, err := api.CreateReview(ctx, ref, review)
		if err != nil {
			return Submitted{}, err
		}
		// Which agent asked for changes is kept by the review's id, as the
		// sink's reviews are kept by their marker, so the agent's own later
		// approval may replace it.
		if review.Event == "REQUEST_CHANGES" {
			if err := recordSubmittedAgent(ctx, cfg, result.ID, v.Agent); err != nil {
				log := cfg.Log
				if log != nil {
					log.Warn("github: the agent of a submitted change request could not be kept", "review", result.ID, "error", err)
				}
			}
		}
		return Submitted{Event: review.Event, ID: result.ID, URL: result.URL}, nil
	}
}

// postedEvent is the event of a review GitHub lists in state.
func postedEvent(state string) string {
	switch state {
	case "APPROVED":
		return "APPROVE"
	case "CHANGES_REQUESTED":
		return "REQUEST_CHANGES"
	}
	return "COMMENT"
}

// readPinned reads the pull request's changed files, at most ten pages, and
// what GitHub says of it, refusing a head that moved off pinned.
func readPinned(ctx context.Context, cfg Config, ref transport.Ref, pinned string) ([]transport.ContextFile, transport.ContextSubject, error) {
	reader, ok := cfg.API.(transport.ContextAPI)
	if !ok {
		return nil, transport.ContextSubject{}, ErrNoReviews
	}
	var files []transport.ContextFile
	var subject transport.ContextSubject
	for page := 1; page <= 10; page++ {
		got, err := reader.ReadContext(ctx, ref, page)
		if err != nil {
			return nil, transport.ContextSubject{}, err
		}
		if !strings.EqualFold(got.Subject.Head.SHA, pinned) {
			return nil, transport.ContextSubject{}, fmt.Errorf("github: the pull request moved to another commit since the review started; this review is of %s", pinned)
		}
		if page == 1 {
			subject = got.Subject
		}
		files = append(files, got.Files...)
		if got.NextPage == 0 {
			break
		}
	}
	return files, subject, nil
}

// submittedAgentKey is the key the agent of a submitted change request is
// kept under, in the namespace the sink's reviews' agents are.
func submittedAgentKey(id int64) string { return "submitted-" + strconv.FormatInt(id, 10) }

// recordSubmittedAgent keeps that agent asked for changes in review id.
func recordSubmittedAgent(ctx context.Context, cfg Config, id int64, agent string) error {
	if cfg.ApprovalClaims == nil || id <= 0 || presentation.AgentMark(agent) == "" {
		return nil
	}
	err := cfg.ApprovalClaims.Write(ctx, reviewAgents, state.Create(cfg.Tenant, submittedAgentKey(id), []byte(agent)))
	if errors.Is(err, state.ErrConflict) {
		return nil
	}
	return err
}

// submittedAgent is the agent kept for a submitted change request, "" for
// none.
func submittedAgent(ctx context.Context, cfg Config, id int64) (string, error) {
	if cfg.ApprovalClaims == nil || id <= 0 {
		return "", nil
	}
	agent, err := cfg.ApprovalClaims.Get(ctx, reviewAgents, cfg.Tenant, submittedAgentKey(id))
	if errors.Is(err, state.ErrNotFound) {
		return "", nil
	}
	return string(agent), err
}
