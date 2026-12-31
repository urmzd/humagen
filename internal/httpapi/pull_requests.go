package httpapi

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/runs"
)

type reviewedPull struct {
	Run       string    `json:"run"`
	Thread    string    `json:"thread"`
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Agent     string    `json:"agent"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	Errors    int       `json:"errors"`
	Warnings  int       `json:"warnings"`
	Infos     int       `json:"infos"`
	CI        string    `json:"ci"`
}

var pullLink = regexp.MustCompile(`https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/pull/([1-9][0-9]*)(?:\b)`)

// listReviewedPulls reads a bounded recent window and checks visibility before
// inspecting any answer. Findings counts come from the validated report.
func (s *Server) listReviewedPulls(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	q := r.URL.Query()
	if len(q.Get("q")) > 200 || len(q.Get("repo")) > 200 || len(q.Get("agent")) > 160 {
		fail(w, 400, "filter is too long")
		return
	}
	status := q.Get("status")
	if status != "" && status != "running" && status != "waiting" && status != "done" {
		fail(w, 400, "invalid status")
		return
	}
	out := []reviewedPull{}
	seer := s.P.Seer(who)
	cutoff := time.Now().AddDate(0, 0, -30)
	seen := map[string]bool{}
	recent := s.P.Runs.List(who.Tenant, 1000)
	latest := map[string]string{}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	metadata := map[string]platform.GitHubPull{}
	for _, run := range recent {
		if !run.CreatedAt.Before(cutoff) && seer.Run(run) {
			if _, ok := latest[run.Thread]; !ok {
				latest[run.Thread] = string(run.Status)
			}
		}
	}
	for _, raw := range recent {
		if raw.CreatedAt.Before(cutoff) || !seer.Run(raw) {
			continue
		}
		run := s.P.ShownRunAs(who, raw)
		// The review the run submitted, as the run index keeps it; a run
		// stored before reviews were submitted, by the review its answer
		// holds, read through the legacy path. Never the run's events.
		review, related := run.Review, ""
		if review == nil {
			review, related = legacyReview(run.Answer)
			if review == nil {
				continue
			}
		}
		repo, number := review.Repo, review.Number
		if repo == "" {
			// Reviewed in a conversation, of a pull request it names.
			link := pullLink.FindStringSubmatch(review.Summary + " " + run.Text)
			if link == nil {
				link = pullLink.FindStringSubmatch(related)
			}
			if link == nil {
				continue
			}
			repo = link[1]
			if number, _ = strconv.Atoi(link[2]); number <= 0 {
				continue
			}
		}
		link := []string{"", repo, strconv.Itoa(number)}
		state := "running"
		switch latest[run.Thread] {
		case "completed":
			state = "waiting"
		case "failed", "stopped":
			state = "done"
		}
		item := reviewedPull{Run: run.ID, Thread: run.Thread, Repo: link[1], Number: number, Title: "Pull request #" + link[2], CI: "unknown", Agent: run.Agent, Status: state, CreatedAt: run.CreatedAt}
		for _, f := range review.Findings {
			switch f.Severity {
			case "error":
				item.Errors++
			case "warning":
				item.Warnings++
			case "info":
				item.Infos++
			}
		}
		key := item.Repo + "#" + link[2] + "/" + item.Agent
		if seen[key] {
			continue
		}
		seen[key] = true

		// Metadata comes only from the tenant's repository-authorized client.
		// A missing integration keeps the local review available with CI unknown.
		if q.Get("repo") != "" && item.Repo != q.Get("repo") || q.Get("agent") != "" && item.Agent != q.Get("agent") {
			continue
		}
		pullKey := item.Repo + "#" + link[2]
		detail, found := metadata[pullKey]
		if !found {
			detail, _ = s.P.GitHubPull(ctx, who.Tenant, item.Repo, item.Number)
			metadata[pullKey] = detail
		}
		if detail.Subject.Title != "" {
			item.Title = detail.Subject.Title
		}
		if detail.Subject.State == "closed" {
			item.Status = "done"
			state = "done"
		}
		item.CI = reviewedPullCI(detail.Workflows, detail.Subject.Head.SHA)
		if status != "" && state != status || q.Get("repo") != "" && item.Repo != q.Get("repo") || q.Get("agent") != "" && item.Agent != q.Get("agent") {
			continue
		}
		if !strings.Contains(strings.ToLower(item.Title+" "+review.Summary+" "+item.Repo+" #"+link[2]), strings.ToLower(q.Get("q"))) {
			continue
		}
		out = append(out, item)
		if len(out) == 100 {
			break
		}
	}
	ok(w, http.StatusOK, map[string]any{"pulls": out})
}

// Re-runs of one workflow supersede older runs of the same event on the same
// reviewed commit. A workflow that runs on push and on pull_request has a run
// of each, and both count.
func reviewedPullCI(workflows []github.WorkflowRun, sha string) string {
	type trigger struct{ workflow, event string }
	latest := map[trigger]github.WorkflowRun{}
	for _, job := range workflows {
		if sha == "" || job.HeadSHA != sha {
			continue
		}
		of := trigger{job.Name, job.Event}
		previous, ok := latest[of]
		if !ok || job.ID > previous.ID || job.ID == previous.ID && job.Attempt > previous.Attempt {
			latest[of] = job
		}
	}
	result := "unknown"
	for _, job := range latest {
		switch job.Conclusion {
		case "failure", "timed_out", "action_required", "startup_failure":
			return "failure"
		}
		if job.Status != "completed" {
			result = "pending"
			continue
		}
		if result == "pending" {
			continue
		}
		if job.Conclusion == "cancelled" {
			result = "cancelled"
			continue
		}
		if result != "cancelled" {
			result = "success"
		}
	}
	return result
}

// legacyReview is a stored answer in the old review format as the run
// index's review, and the addresses of its related links, or nil for an
// answer that is not a valid one.
func legacyReview(answer string) (*runs.Review, string) {
	report, ok := presentation.ReadReview(answer)
	if !ok {
		return nil, ""
	}
	if _, err := presentation.FormatReview(report); err != nil {
		return nil, ""
	}
	r := &runs.Review{Verdict: report.Verdict, Summary: report.Summary, Findings: []runs.ReviewFinding{}}
	for _, f := range report.Findings {
		r.Findings = append(r.Findings, runs.ReviewFinding{ID: f.ID, Severity: f.Severity, Title: f.Title})
	}
	var related []string
	for _, link := range report.Related {
		related = append(related, link.URL)
	}
	return r, strings.Join(related, " ")
}
