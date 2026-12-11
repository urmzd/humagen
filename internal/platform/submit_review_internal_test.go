package platform

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/runs"
)

const submitHead = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"

// submitStage is a run asked for a review of acme/site#7 at submitHead, and
// the connector its review posts through, on the Humagen SDK's fake GitHub.
func submitStage(t *testing.T, id string) (*Platform, *transport.Fake, reviewSubmitter, runs.Run) {
	t.Helper()
	p, _, _, _ := reviewFixture(t)
	api := transport.NewFake()
	proof := transport.Context{Files: []transport.ContextFile{{Filename: "a.go", Patch: "@@ -1 +1 @@\n-old\n+new"}}}
	proof.Subject.Head.SHA, proof.Subject.State = submitHead, "open"
	proof.Subject.User.Login, proof.Subject.User.ID = "octocat", 583231
	if err := api.SeedContext(transport.Ref{Owner: "acme", Repo: "site", Number: 7}, proof); err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: id, Tenant: "t", Agent: "reviewer", Origin: "github", Channel: "github://acme/site/pull/7?head_sha=" + submitHead, Text: "review", Actor: event.Actor{ID: "octocat"}, At: time.Now().Add(-time.Minute)})
	wire.SetShape(&tag, wire.ShapeReview)
	return p, api, shapeConnector(t, p, api), shapeRecord(t, p, tag)
}

func reviewArgs(verdict, summary string) map[string]any {
	return map[string]any{"verdict": verdict, "summary": summary, "findings": []any{map[string]any{"severity": "warning", "title": "Check input", "body": "Input is not validated.", "path": "a.go", "line": 1}}}
}

// Calls made at once, the same or different, post exactly one review: the
// same call returns the one posted, and a different one is refused.
func TestCallsAtOncePostOneReview(t *testing.T) {
	for name, second := range map[string]map[string]any{
		"identical": reviewArgs("comment", "One note."),
		"different": reviewArgs("request_changes", "Another view."),
	} {
		t.Run(name, func(t *testing.T) {
			p, api, to, run := submitStage(t, "at-once-"+name)
			calls := []map[string]any{reviewArgs("comment", "One note."), second, reviewArgs("comment", "One note."), second}
			results := make([]submitReviewResult, len(calls))
			errs := make([]error, len(calls))
			var wg sync.WaitGroup
			for i, args := range calls {
				wg.Add(1)
				go func() {
					defer wg.Done()
					results[i], errs[i] = p.submitReview(t.Context(), to, run, args)
				}()
			}
			wg.Wait()
			if n := len(api.SubmittedReviews()); n != 1 {
				t.Fatalf("posted %d reviews, want 1", n)
			}
			kept, _ := p.Runs.Get("t", run.ID)
			for i, err := range errs {
				switch {
				case err == nil && results[i].ID != kept.Review.ID:
					t.Errorf("call %d answered review %d, the run holds %d", i, results[i].ID, kept.Review.ID)
				case err != nil && !strings.Contains(err.Error(), "already submitted"):
					t.Errorf("call %d: %v", i, err)
				}
			}
		})
	}
}

// A post that fails releases the claim: the same call made again posts one
// review.
func TestAFailedPostReleasesTheClaim(t *testing.T) {
	p, api, to, run := submitStage(t, "fails-once")
	api.Err = errors.New("github: 502 Bad Gateway")
	if _, err := p.submitReview(t.Context(), to, run, reviewArgs("comment", "One note.")); err == nil || !strings.Contains(err.Error(), "submit it again") {
		t.Fatalf("a failed post answered %v", err)
	}
	api.Err = nil
	out, err := p.submitReview(t.Context(), to, run, reviewArgs("comment", "One note."))
	if err != nil || out.ID == 0 || len(api.SubmittedReviews()) != 1 {
		t.Fatalf("the retry answered %+v, %v and posted %d", out, err, len(api.SubmittedReviews()))
	}
	if kept, _ := p.Runs.Get("t", run.ID); kept.Review == nil || kept.Review.ID != out.ID || kept.Review.Event != "COMMENT" || reviewOutcome(kept) != nil {
		t.Fatalf("the run holds %+v", kept.Review)
	}
}

// A head that moved since the run pinned it posts nothing, tells the model
// to review the new head, and leaves no claim behind.
func TestAMovedHeadIsRefused(t *testing.T) {
	p, api, to, run := submitStage(t, "moved")
	moved := transport.Context{Files: []transport.ContextFile{{Filename: "a.go", Patch: "@@ -1 +1 @@\n-old\n+newer"}}}
	moved.Subject.Head.SHA, moved.Subject.State = strings.Repeat("e", 40), "open"
	if err := api.SeedContext(transport.Ref{Owner: "acme", Repo: "site", Number: 7}, moved); err != nil {
		t.Fatal(err)
	}
	_, err := p.submitReview(t.Context(), to, run, reviewArgs("comment", "One note."))
	if err == nil || !strings.Contains(err.Error(), "head changed") || !strings.Contains(err.Error(), "review the new head") {
		t.Fatalf("a moved head answered %v", err)
	}
	if kept, _ := p.Runs.Get("t", run.ID); kept.Review != nil || len(api.SubmittedReviews()) != 0 {
		t.Fatalf("a moved head left %+v and posted %d", kept.Review, len(api.SubmittedReviews()))
	}
}

// A run that ends without a posted review fails, a claim alone included.
func TestTheRunEndNeedsAPostedReview(t *testing.T) {
	p, _, _, run := submitStage(t, "claimed-only")
	if reviewOutcome(run) == nil {
		t.Fatal("a run with no review passed")
	}
	if _, _, err := p.Runs.ClaimReview("t", run.ID, "call", time.Now(), runs.Review{Verdict: "comment", Summary: "x", Repo: "acme/site", Digest: "d"}); err != nil {
		t.Fatal(err)
	}
	if claimed, _ := p.Runs.Get("t", run.ID); reviewOutcome(claimed) == nil {
		t.Fatal("a claimed, unposted review passed")
	}
}

// A review run stopped at its step limit gets a short comment from the host
// saying so, never one read from its answer.
func TestAStepLimitedReviewPostsTheNotice(t *testing.T) {
	p, api, to, run := submitStage(t, "step-limit")
	p.postStepLimitNoticeTo(t.Context(), to, run, submitHead)
	posted := api.SubmittedReviews()
	if len(posted) != 1 || posted[0].Review.Event != "COMMENT" || !strings.Contains(posted[0].Review.Body, "stopped at its step limit") || !strings.Contains(posted[0].Review.Body, stepLimitSummary) {
		t.Fatalf("posted %+v, want the step-limit comment", posted)
	}

}

// When GitHub will not place a finding's inline comment, the review still
// posts, with the finding listed in its body, and the call says which.
func TestARefusedInlineCommentStillPostsTheReview(t *testing.T) {
	p, api, to, run := submitStage(t, "refused-comment")
	api.RefuseReviewComments(1)
	out, err := p.submitReview(t.Context(), to, run, reviewArgs("comment", "One note."))
	if err != nil {
		t.Fatal(err)
	}
	posted := api.SubmittedReviews()
	if len(posted) != 1 || len(posted[0].Review.Comments) != 0 || !strings.Contains(posted[0].Review.Body, "a.go:1") {
		t.Fatalf("posted %+v, want one review with the comment in its body", posted)
	}
	if len(out.DroppedComments) != 1 || out.DroppedComments[0] != "a.go:1" || out.ID == 0 {
		t.Fatalf("the call answered %+v", out)
	}
}

// An approve the commit's checks do not allow at post time posts as a
// comment, and the run records the comment, not the verdict.
func TestAnApproveWithRedChecksPostsAComment(t *testing.T) {
	c := cleanApproval()
	c.checks = append(c.checks, transport.CommitCheck{Kind: transport.CheckKindRun, Name: "build", Status: "completed", Conclusion: "failure"})
	if got := postedEvent(t, c); got != "COMMENT" {
		t.Fatalf("posted %s, want COMMENT", got)
	}
}

// slowFailing fails its first post after a call with other arguments has
// started waiting on it, then posts through the real connector.
type slowFailing struct {
	reviewSubmitter
	started, waited chan struct{}
	once            sync.Once
}

func (s *slowFailing) SubmitReview(ctx context.Context, v transport.View, r presentation.ReviewReport) (github.Submitted, error) {
	failed := false
	s.once.Do(func() {
		close(s.started)
		<-s.waited
		failed = true
	})
	if failed {
		return github.Submitted{}, errors.New("github: 502 Bad Gateway")
	}
	return s.reviewSubmitter.SubmitReview(ctx, v, r)
}

// A call made while another posts waits for that post's outcome: when it
// fails, the waiting call claims and posts its own review.
func TestACallWaitsForAFailingPostThenPosts(t *testing.T) {
	p, api, to, run := submitStage(t, "waits")
	slow := &slowFailing{reviewSubmitter: to, started: make(chan struct{}), waited: make(chan struct{})}
	firstErr := make(chan error, 1)
	go func() {
		_, err := p.submitReview(t.Context(), slow, run, reviewArgs("comment", "First view."))
		firstErr <- err
	}()
	<-slow.started
	second := make(chan error, 1)
	var out submitReviewResult
	go func() {
		var err error
		out, err = p.submitReview(t.Context(), slow, run, reviewArgs("request_changes", "Second view."))
		second <- err
	}()
	time.Sleep(3 * submitReviewPoll)
	close(slow.waited)
	if err := <-firstErr; err == nil {
		t.Fatal("the failing post succeeded")
	}
	if err := <-second; err != nil || out.ID == 0 {
		t.Fatalf("the waiting call answered %+v, %v", out, err)
	}
	posted := api.SubmittedReviews()
	if len(posted) != 1 || posted[0].Review.Event != "REQUEST_CHANGES" {
		t.Fatalf("posted %+v, want the second call's review alone", posted)
	}
}
