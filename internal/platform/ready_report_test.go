package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
)

// left sets what GitHub says is left on pull request #7.
func (s *pushStage) left(change func(*github.PullReadiness)) {
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	if s.app.ready.State == "" {
		s.app.ready = github.PullReadiness{State: github.PullOpen, SHA: pullHeadSHA, Base: "main", Author: "ana", Mergeable: "MERGEABLE", MergeState: "CLEAN"}
	}
	change(&s.app.ready)
}

// report is the text of the pull request's one report, and how often it was
// edited.
func (s *pushStage) report(t *testing.T) (string, int) {
	t.Helper()
	body, edits, n := "", 0, 0
	for _, c := range s.app.Comments() {
		if strings.Contains(c.Body, "eady to merge") || strings.Contains(c.Body, "no longer updates this report") {
			body, edits, n = c.Body, c.Edits, n+1
		}
	}
	if n > 1 {
		t.Fatalf("%d reports: %q", n, s.says())
	}
	return body, edits
}

func (s *pushStage) event(t *testing.T, kind, delivery, action string) {
	t.Helper()
	deliverGitHub(t, s.p, kind, delivery, fmt.Sprintf(`{"action":%q,"installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":"stranger","id":4,"type":"User"},"pull_request":{"number":7,"user":{"login":"stranger","id":4},"author_association":"NONE"},"review":{"id":5,"body":"","user":{"login":"stranger","id":4},"author_association":"NONE"}}`, action))
	s.p.WaitLinkNotes()
}

// One comment says what is left and who acts. It follows the pull request,
// whoever changed it, and is written again only when what it says changed.
func TestAReadyReportIsOneCommentKeptUpToDate(t *testing.T) {
	s := watchStage(t, "", nil)
	s.left(func(r *github.PullReadiness) {
		r.Draft, r.Mergeable, r.Decision = true, github.MergeConflicting, github.ReviewsRequired
	})
	s.event(t, "pull_request", "before", "edited")
	if len(s.says()) != 0 {
		t.Fatalf("a report nobody asked for: %q", s.says())
	}
	s.comment(t, 1, "@humagen ready?")
	body, _ := s.report(t)
	for _, want := range []string{"Not ready to merge: 3 things left", "| It is a draft | ana |", "| It conflicts with `main` | ana |", "| It needs an approval | A reviewer |"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the report lacks %q:\n%s", want, body)
		}
	}
	s.event(t, "pull_request", "same", "edited")
	if _, edits := s.report(t); edits != 0 {
		t.Fatalf("an unchanged report was edited %d times", edits)
	}
	s.left(func(r *github.PullReadiness) {
		r.Draft, r.Mergeable, r.Decision = false, "MERGEABLE", "APPROVED"
		r.OpenThreads = []string{"https://github.com/acme/site/pull/7#discussion_r1"}
	})
	s.event(t, "pull_request_review", "review", "submitted")
	if body, _ = s.report(t); !strings.Contains(body, "1 thing left") || !strings.Contains(body, "| 1 open review thread: [1](https://github.com/acme/site/pull/7#discussion_r1) | ana |") {
		t.Fatalf("after a review:\n%s", body)
	}
	s.left(func(r *github.PullReadiness) { r.OpenThreads = nil })
	s.event(t, "pull_request_review_thread", "resolved", "resolved")
	if body, _ = s.report(t); !strings.HasPrefix(body, "**Ready to merge.**") {
		t.Fatalf("with nothing left:\n%s", body)
	}
	s.left(func(r *github.PullReadiness) { r.State = github.PullMerged })
	s.pull(t, "merged", "closed", pullHeadSHA, "ana", "User")
	s.p.WaitLinkNotes()
	if body, _ = s.report(t); !strings.HasPrefix(body, "**Merged.**") {
		t.Fatalf("after the merge: %q", s.says())
	}
	if _, ok := s.p.PullReportOf(tenant, "gh", "acme/site", 7); ok {
		t.Fatal("a merged pull request keeps its report")
	}
}

// CI is read by its newest run of each workflow, and a failure Humagen works
// on is its own to act on until that work ends.
func TestAReadyReportSaysWhoIsOnFailingCI(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.left(func(*github.PullReadiness) {})
	s.seed(t, 10, "test", pullHeadSHA, 1, "failure")
	s.seed(t, 11, "test", pullHeadSHA, 1, "success")
	s.seed(t, 12, "lint | @team", pullHeadSHA, 1, "failure")
	s.seed(t, 13, "docs", pullHeadSHA, 1, "skipped")
	if err := s.app.SeedWorkflow(pull7, github.WorkflowRun{ID: 14, Name: "e2e", HeadSHA: pullHeadSHA, Attempt: 1, Status: "in_progress"}); err != nil {
		t.Fatal(err)
	}
	s.comment(t, 1, "@humagen ready")
	body, _ := s.report(t)
	if !strings.Contains(body, "| CI did not pass: lint &#124; @\u2060team | ana |") || !strings.Contains(body, "| CI is still running: 1 workflow | GitHub Actions |") || strings.Contains(body, "test") {
		t.Fatalf("CI in the report:\n%s", body)
	}
	s.comment(t, 2, "@humagen watch")
	await(t, s.p, ciRunID(pullHeadSHA), runs.Completed)
	eventually(t, "the report hands the failure back when the run ends", func() bool {
		s.p.WaitLinkNotes()
		body, _ := s.report(t)
		return strings.Contains(body, "| ana |") && !strings.Contains(body, "working on it now")
	})
}

// A workflow that runs on both push and pull_request has two runs on one
// commit, and the report is not ready while either failed.
func TestAReadyReportReadsTheRunOfEachTrigger(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.left(func(*github.PullReadiness) {})
	seed := func(id int64, workflow, event, status, conclusion string) {
		t.Helper()
		if err := s.app.SeedWorkflow(pull7, github.WorkflowRun{ID: id, Name: workflow, Event: event, HeadSHA: pullHeadSHA, Attempt: 1, Status: status, Conclusion: conclusion}); err != nil {
			t.Fatal(err)
		}
	}
	seed(10, "test", "push", "completed", "failure")
	seed(11, "test", "pull_request", "completed", "success")
	seed(12, "e2e", "push", "in_progress", "")
	seed(13, "e2e", "pull_request", "in_progress", "")
	s.comment(t, 1, "@humagen ready")
	if body, _ := s.report(t); !strings.Contains(body, "| CI did not pass: test (push) | ana |") || !strings.Contains(body, "| CI is still running: 1 workflow |") {
		t.Fatalf("one trigger failed:\n%s", body)
	}
	seed(14, "test", "push", "completed", "success")
	seed(15, "e2e", "push", "completed", "success")
	seed(16, "e2e", "pull_request", "completed", "success")
	s.event(t, "pull_request", "rerun", "edited")
	if body, _ := s.report(t); !strings.HasPrefix(body, "**Ready to merge.**") {
		t.Fatalf("both passed:\n%s", body)
	}
}

// A stop ends the report and the watch, a deleted comment is not put back,
// and asking again starts a new one.
func TestAReadyReportEnds(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.left(func(*github.PullReadiness) {})
	s.comment(t, 1, "@humagen watch")
	s.comment(t, 2, "@humagen ready")
	s.comment(t, 2, "@humagen ready")
	s.comment(t, 3, "@humagen stop")
	s.comment(t, 3, "@humagen stop")
	if body, _ := s.report(t); !strings.Contains(body, "**Stopped.**") {
		t.Fatalf("after a stop:\n%s", body)
	}
	if _, on := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); on || s.said(t, "I stopped watching") != 1 {
		t.Fatalf("the watch goes on: %v; said %q", on, s.says())
	}
	s.pull(t, "closed", "closed", pullHeadSHA, "ana", "User")
	s.pull(t, "reopened", "reopened", pullHeadSHA, "ana", "User")
	s.p.WaitLinkNotes()
	s.comment(t, 4, "@humagen ready")
	if n := s.said(t, "**Ready to merge.**"); n != 1 || s.said(t, "**Stopped.**") != 1 {
		t.Fatalf("asked for again after the close: %q", s.says())
	}

	gone := watchStage(t, "", nil)
	gone.left(func(*github.PullReadiness) {})
	gone.comment(t, 1, "@humagen ready")
	r, ok := gone.p.PullReportOf(tenant, "gh", "acme/site", 7)
	if !ok || r.Comment == 0 {
		t.Fatalf("the report = %+v, %v", r, ok)
	}
	gone.app.mu.Lock()
	gone.app.gone = r.Comment
	gone.app.mu.Unlock()
	gone.left(func(r *github.PullReadiness) { r.Draft = true })
	gone.event(t, "pull_request", "draft", "converted_to_draft")
	gone.event(t, "pull_request", "draft-2", "edited")
	if _, on := gone.p.PullReportOf(tenant, "gh", "acme/site", 7); on || len(gone.says()) != 1 {
		t.Fatalf("a deleted report came back: on %v, %q", on, gone.says())
	}
}

// A merge moves the base of the repository's other pull requests, and a
// fork's workflow run names no pull request, only its commit.
func TestAReadyReportFollowsWhatNamesNoPullRequest(t *testing.T) {
	s := watchStage(t, "", nil)
	s.left(func(*github.PullReadiness) {})
	s.comment(t, 1, "@humagen ready")
	s.left(func(r *github.PullReadiness) { r.Mergeable = github.MergeConflicting })
	deliverGitHub(t, s.p, "pull_request", "other", `{"action":"closed","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":"ana","id":583231,"type":"User"},"pull_request":{"number":8,"merged":true,"user":{"login":"ana","id":583231},"author_association":"MEMBER"}}`)
	s.p.WaitLinkNotes()
	if body, _ := s.report(t); !strings.Contains(body, "It conflicts with `main`") {
		t.Fatalf("after another merge:\n%s", body)
	}
	s.seed(t, 30, "test", pullHeadSHA, 1, "failure")
	deliverGitHub(t, s.p, "workflow_run", "fork", `{"action":"completed","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":"mallory","id":6,"type":"User"},"workflow_run":{"head_sha":"`+pullHeadSHA+`","pull_requests":[]}}`)
	s.p.WaitLinkNotes()
	if body, _ := s.report(t); !strings.Contains(body, "CI did not pass: test") {
		t.Fatalf("after a fork's workflow run:\n%s", body)
	}
}

// Whoever asks is told why there is no report, once.
func TestAReadyReportThatCannotBeKeptSaysWhy(t *testing.T) {
	s := watchStage(t, "", func(c *clients.Client) {
		c.Capabilities = &clients.Capabilities{Events: []string{"issue_comment", "pull_request"}, Actions: []string{}, DeliverOutcomes: true}
	})
	s.comment(t, 1, "@humagen ready")
	if s.said(t, "does not take `pull_request_review` events") != 1 {
		t.Fatalf("said %q", s.says())
	}

	s = watchStage(t, "", nil)
	s.left(func(*github.PullReadiness) {})
	s.app.readyErr = errors.New("github: down")
	s.comment(t, 1, "@humagen ready")
	s.event(t, "pull_request", "again", "edited")
	if s.said(t, "I could not read what blocks this pull request") != 1 {
		t.Fatalf("said %q", s.says())
	}
	s.app.readyErr = nil
	s.event(t, "pull_request", "back", "edited")
	if body, _ := s.report(t); !strings.HasPrefix(body, "**Ready to merge.**") {
		t.Fatalf("once GitHub answers: %q", s.says())
	}
}
