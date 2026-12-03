package runs

import (
	"slices"
	"time"
)

// StartedReview reports whether the run turned from a reply into a review
// (Index.StartReview).
func (r Run) StartedReview() bool { return r.reviewStarted }

// StartReview turns a run that answers with a reply into a review, once.
// started is true for the one call that made the change, and false for
// every call after it, from this process or another: the change is written
// against the version of the record that was read, so of two calls made at
// once exactly one starts the review. It is kept on the run's record and
// outlives the run's events. An error means nothing was changed.
func (x *Index) StartReview(tenant, runID string) (started bool, err error) {
	err = x.do(tenant, func(t *txn) error {
		started = false
		r, err := t.run(runID)
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNotFound
		}
		if r.reviewStarted {
			return errSkip
		}
		t.touch(r)
		r.reviewStarted = true
		started = true
		return nil
	})
	if err != nil {
		started = false
	}
	return started, err
}

// Review is the review a run submitted through the submit_review tool, as
// the run index keeps it: the projection lookups read ("the latest review
// of pull request #N", a review's pins), never the run's events or its
// answer. It is written once per run and reviewed commit (ClaimReview),
// then completed once GitHub accepted it (RecordReview).
type Review struct {
	// Head is the commit the host pinned for the review.
	Head string `json:"head"`
	// Repo and Number are the pull request, "owner/name" and its number;
	// empty for a review recorded outside GitHub.
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	// Verdict is the model's: approve, comment or request_changes. Event is
	// the GitHub event the host posted it with, "" until it posted.
	Verdict  string          `json:"verdict"`
	Event    string          `json:"event,omitempty"`
	Summary  string          `json:"summary"`
	Findings []ReviewFinding `json:"findings"`
	// ID and URL are GitHub's for the posted review, zero until it posted
	// and for a review recorded outside GitHub.
	ID  int64  `json:"id,omitempty"`
	URL string `json:"url,omitempty"`
	// Digest names the call's arguments, so a replay of the same call is
	// told from a second, different one.
	Digest string    `json:"digest"`
	At     time.Time `json:"at"`
	// Claim names the call that claimed the right to post the review, and
	// ClaimedAt when (ClaimReview).
	Claim     string    `json:"claim,omitempty"`
	ClaimedAt time.Time `json:"claimed_at,omitzero"`
}

// ReviewFinding is one finding of a submitted review. ID is the host's,
// f1 and on in the order the model gave them.
type ReviewFinding struct {
	ID         string `json:"id"`
	Severity   string `json:"severity"`
	Title      string `json:"title"`
	Path       string `json:"path,omitempty"`
	Line       int    `json:"line,omitempty"`
	Side       string `json:"side,omitempty"`
	Body       string `json:"body"`
	Suggestion string `json:"suggestion,omitempty"`
}

// Posted reports whether GitHub accepted the review, or it was recorded
// where there is no pull request to post to.
func (r Review) Posted() bool { return r.ID > 0 || r.Repo == "" && r.Event != "" }

// ReviewClaimTTL is how long a claim to post a run's review holds while
// nothing completes it: a process that stopped mid-post leaves one, and
// another call takes it over after this.
const ReviewClaimTTL = 2 * time.Minute

// ClaimReview claims the right to post run's one review, for the call that
// names itself by token. Every call claims, whatever its arguments: of two
// calls at once exactly one claims, the write being made against the
// version read. held is the review the run holds afterwards: r when
// claimed; else the posted review, or the one another call is posting
// (Claim set, not Posted). A claim older than ReviewClaimTTL that nothing
// completed is taken over.
func (x *Index) ClaimReview(tenant, runID, token string, at time.Time, r Review) (held Review, claimed bool, err error) {
	err = x.do(tenant, func(t *txn) error {
		held, claimed = Review{}, false
		run, err := t.run(runID)
		if err != nil {
			return err
		}
		if run == nil {
			return ErrNotFound
		}
		if cur := run.Review; cur != nil && (cur.Posted() || cur.Claim != "" && at.Sub(cur.ClaimedAt) < ReviewClaimTTL) {
			held = *cur
			return errSkip
		}
		t.touch(run)
		r.Findings = slices.Clone(r.Findings)
		r.Claim, r.ClaimedAt, r.Event, r.ID, r.URL = token, at, "", 0, ""
		run.Review = &r
		held, claimed = r, true
		return nil
	})
	if err != nil {
		return Review{}, false, err
	}
	return held, claimed, nil
}

// RecordReview completes the review the call named token claimed: the
// event it posted with and GitHub's id and address. A claim another call
// holds now, or none, is ErrNotFound.
func (x *Index) RecordReview(tenant, runID, token, event string, id int64, url string) error {
	return x.do(tenant, func(t *txn) error {
		run, err := t.run(runID)
		if err != nil {
			return err
		}
		if run == nil || run.Review == nil || run.Review.Claim != token {
			return ErrNotFound
		}
		if run.Review.Event == event && run.Review.ID == id && run.Review.URL == url {
			return errSkip
		}
		t.touch(run)
		review := *run.Review
		review.Event, review.ID, review.URL = event, id, url
		run.Review = &review
		return nil
	})
}

// ReleaseReview gives up the claim the call named token holds while nothing
// was posted for it: the post was refused or failed, so the run may submit
// again. A posted review, or another call's claim, is kept.
func (x *Index) ReleaseReview(tenant, runID, token string) error {
	return x.do(tenant, func(t *txn) error {
		run, err := t.run(runID)
		if err != nil {
			return err
		}
		if run == nil || run.Review == nil || run.Review.Claim != token || run.Review.Posted() {
			return errSkip
		}
		t.touch(run)
		run.Review = nil
		return nil
	})
}
