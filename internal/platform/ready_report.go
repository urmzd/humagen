package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"sync"
	"time"

	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/locks"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// The ready report (docs/reference/github.md, "The ready report").
//
//	"@humagen ready" on a pull request, by someone who may ask
//	└─ one comment: what is left before the merge, and who acts
//	   └─ read again on each event about the pull request, its reviews and
//	      its CI, when another pull request merges, and when Humagen's own
//	      work on its CI ends
//
// The host writes it from what GitHub says, with no model and no text a
// person wrote. It changes nothing but its own comment, and nobody is
// notified by an update. It ends when the pull request closes, a person says
// "@humagen stop", or somebody deletes the comment.

// PullReport is what is kept of one pull request's report.
type PullReport struct {
	// By is the login of who asked for it, and At when.
	By string    `json:"by"`
	At time.Time `json:"at"`
	// Stopped is a report a person ended. It is kept until the pull request
	// closes, so a redelivered command is known.
	Stopped bool `json:"stopped,omitempty"`
	// Comments are the last commands' comments (maxWatchComments).
	Comments []int64 `json:"comments,omitempty"`
	// Comment is the report's own comment, 0 before it is posted, and Text
	// the hash of what it says, so the same report is not written twice.
	Comment int64  `json:"comment,omitempty"`
	Text    string `json:"text,omitempty"`
	// Head is the commit it was last read at.
	Head string `json:"head,omitempty"`
	// Told says that whoever asked was told GitHub could not be read.
	Told bool `json:"told,omitempty"`
}

const (
	// reportTimeout bounds one reading and writing of a report.
	reportTimeout = 45 * time.Second
	// readyGap is the least time between two readings of one report, so a
	// burst of events costs one more.
	readyGap = 5 * time.Second
	// readyTries and readyWait are how often, and how far apart, GitHub is
	// asked again while it works out whether a pull request conflicts.
	readyTries = 3
	readyWait  = 2 * time.Second
	// readyPages bounds the workflow runs read of one commit, 30 a page.
	readyPages = 4
	// maxReadyRefresh is how many reports one merge has read again.
	maxReadyRefresh = 50
)

// readyEvents are what a report cannot be kept up to date without.
var readyEvents = []string{"pull_request", "pull_request_review", "workflow_run"}

// readyQueue holds each report being read to one reading at a time in this
// process. The value says an event came meanwhile, so it is read again.
type readyQueue struct {
	mu   sync.Mutex
	busy map[string]bool
	// idle is told when nothing is being read. A run that ends may ask for a
	// reading at any time, so it is no WaitGroup.
	idle *sync.Cond
}

// wait returns once nothing is being read.
func (q *readyQueue) wait() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.idle == nil {
		q.idle = sync.NewCond(&q.mu)
	}
	for len(q.busy) > 0 {
		q.idle.Wait()
	}
}

// PullReportOf reports the report kept on a pull request, if any.
func (p *Platform) PullReportOf(tenant, client, repo string, number int) (PullReport, bool) {
	item, err := p.pullReports.Lookup(tenant, pullReviewKey(client, repo, number))
	return item.Value, err == nil && !item.Value.Stopped
}

// readyCommand acts on "@humagen ready", and on "@humagen stop" for a report.
// It reports whether the delivery is done with: a stop goes on to the pull
// request's watch, which ends as well.
func (s *surface) readyCommand(st *seat, c clients.Client, kind string, body []byte, by string) (bool, error) {
	cmd, ok := c.PullCommand(kind, body)
	if !ok || by == "" || cmd.Command != clients.ReadyCommand && cmd.Command != clients.StopCommand {
		return false, nil
	}
	key := pullReviewKey(c.ID, cmd.Repository, cmd.Number)
	held, err := s.p.pullReports.Lookup(c.Tenant, key)
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return true, err
	}
	kept := err == nil
	_, watched := s.p.PullWatchOf(c.Tenant, c.ID, cmd.Repository, cmd.Number)
	if kept && slices.Contains(held.Value.Comments, cmd.Comment) {
		return !watched, nil // GitHub delivered the command again.
	}
	if cmd.Command == clients.StopCommand {
		if !kept || held.Value.Stopped {
			return false, nil
		}
		if err := s.p.changeReport(c.Tenant, key, func(r *PullReport) {
			r.Stopped = true
			r.heard(cmd.Comment)
		}); err != nil {
			return true, err
		}
		s.p.log.Info("platform: a pull request's report ended", "tenant", c.Tenant, "client", c.ID, "repository", cmd.Repository, "pull", cmd.Number, "by", by)
		s.p.refreshReport(c, cmd.Repository, cmd.Number)
		return !watched, nil
	}
	if why := readyRefused(st, c); why != "" {
		s.say(st, c, cmd.Repository, cmd.Number, "@"+by+" I cannot keep a report here: "+why+".")
		return true, nil
	}
	if _, err := s.p.pullReports.Update(c.Tenant, key, func(r PullReport, ok bool) (PullReport, error) {
		if !ok || r.Stopped {
			// Asked for again, it is a new comment at the end, where whoever
			// asked looks for it.
			r = PullReport{By: by, At: s.p.now(), Comments: r.Comments}
		}
		r.heard(cmd.Comment)
		return r, nil
	}); err != nil {
		return true, err
	}
	s.p.log.Info("platform: a pull request has a report", "tenant", c.Tenant, "client", c.ID, "repository", cmd.Repository, "pull", cmd.Number, "by", by)
	s.p.refreshReport(c, cmd.Repository, cmd.Number)
	return true, nil
}

// heard keeps a command's comment.
func (r *PullReport) heard(comment int64) {
	r.Comments = append(slices.Clone(r.Comments), comment)
	r.Comments = r.Comments[max(0, len(r.Comments)-maxWatchComments):]
}

// readyRefused says why a report cannot be kept through st, "" when it can.
func readyRefused(st *seat, c clients.Client) string {
	if st.readiness == nil || st.workflows == nil || st.commenter == nil {
		return "this GitHub connection does not read what blocks a merge"
	}
	for _, event := range readyEvents {
		if !c.AllowsEvent(event) {
			return "this GitHub connection does not take `" + event + "` events, so the report would go stale. An admin allows them in its events"
		}
	}
	return ""
}

func (p *Platform) changeReport(tenant, key string, change func(*PullReport)) error {
	_, err := p.pullReports.Update(tenant, key, func(r PullReport, ok bool) (PullReport, error) {
		if !ok {
			return r, state.ErrNotFound
		}
		change(&r)
		return r, nil
	})
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	return err
}

// readyChanged reads again the reports a delivery may have changed.
func (p *Platform) readyChanged(c clients.Client, kind string, body []byte) {
	change, ok := c.PullChanged(kind, body)
	if !ok {
		return
	}
	if repo, number, closed := c.PullClosed(kind, body); closed {
		// One a person ended is forgotten here. One still kept ends in its own
		// comment first (writeReport).
		key := pullReviewKey(c.ID, repo, number)
		if item, err := p.pullReports.Lookup(c.Tenant, key); err == nil && item.Value.Stopped {
			b := p.pullReports.Batch()
			b.DeleteAt(c.Tenant, key, item.Version)
			if err := b.Commit(); err != nil {
				p.log.Warn("platform: a closed pull request's ended report was not forgotten", "tenant", c.Tenant, "client", c.ID, "repository", repo, "pull", number, "error", err)
			}
		}
	}
	for _, number := range change.Numbers {
		p.refreshReport(c, change.Repository, number)
	}
	if !change.Merged && (change.Head == "" || len(change.Numbers) > 0) {
		return
	}
	// A merge moves the base of every other pull request, and a fork's
	// workflow run names none.
	items, _, err := p.pullReports.List(c.Tenant, state.Query{Prefix: pullPrefix(c.ID, change.Repository), Limit: maxReadyRefresh})
	if err != nil {
		p.log.Warn("platform: a repository's reports could not be read, so they wait for their next event", "tenant", c.Tenant, "client", c.ID, "repository", change.Repository, "error", err)
		return
	}
	for _, item := range items {
		if number, ok := pullNumber(item.Key); ok && !item.Value.Stopped && (change.Merged || item.Value.Head == change.Head) {
			p.refreshReport(c, change.Repository, number)
		}
	}
}

// readyRunEnded reads a report again once work on its pull request's failing
// CI is over, so it stops saying Humagen is on it.
func (p *Platform) readyRunEnded(run runs.Run) {
	if run.Parent != "" || run.Client == "" || wire.Meta(run.Tag())[metaGitHubAdmitted] != admittedCIFix {
		return
	}
	repo, kind, number, ok := channelRepository(run.Tag().Channel)
	if !ok || kind != "pull" {
		return
	}
	if c, err := p.Clients.Get(run.Tenant, run.Client); err == nil {
		p.refreshReport(c, repo, number)
	}
}

// refreshReport reads a pull request's report again beside its caller, which
// never waits on it. Events that come while it is read cost one more reading.
func (p *Platform) refreshReport(c clients.Client, repo string, number int) {
	key := pullReviewKey(c.ID, repo, number)
	if _, err := p.pullReports.Lookup(c.Tenant, key); err != nil {
		if !errors.Is(err, state.ErrNotFound) {
			p.log.Warn("platform: a pull request's report could not be read", "tenant", c.Tenant, "client", c.ID, "repository", repo, "pull", number, "error", err)
		}
		return
	}
	q, id := &p.ready, c.Tenant+"\x00"+key
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, busy := q.busy[id]; busy {
		q.busy[id] = true
		return
	}
	if q.busy == nil {
		q.busy = map[string]bool{}
	}
	q.busy[id] = false
	go func() {
		for {
			if err := p.writeReport(c, key, repo, number); err != nil {
				p.log.Warn("platform: a pull request's report was not brought up to date", "tenant", c.Tenant, "client", c.ID, "repository", repo, "pull", number, "error", err)
			}
			q.mu.Lock()
			if !q.busy[id] {
				delete(q.busy, id)
				if q.idle != nil {
					q.idle.Broadcast()
				}
				q.mu.Unlock()
				return
			}
			q.busy[id] = false
			q.mu.Unlock()
			time.Sleep(readyGap)
		}
	}()
}

// writeReport brings one report up to date with GitHub: it posts the comment
// the first time, and edits it when what it says changed. One process does it
// at a time (lockReport), so an older reading never lands on a newer one.
func (p *Platform) writeReport(c clients.Client, key, repo string, number int) error {
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()
	ctx, unlock, err := p.lock(ctx, lockReport, c.Tenant, key, locks.Exclusive)
	if err != nil {
		return err
	}
	defer unlock()
	item, err := p.pullReports.Lookup(c.Tenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	r := item.Value
	s := p.surfaces[github.Name]
	if s == nil {
		return nil
	}
	st := s.seat(c.Tenant, c.ID)
	if st == nil {
		return nil
	}
	current, enabled := p.currentInstallation(st.client)
	if !enabled || !current.AllowsOutcomes() || st.readiness == nil || st.workflows == nil || st.commenter == nil {
		return nil
	}
	ref, product := watchedRef(repo, number), p.Names(c.Tenant).Product()
	if r.Stopped {
		if r.Comment == 0 {
			return nil
		}
		return p.endReport(ctx, st, c, key, ref, r, presentation.ReadyEnded(product, "Stopped."), false)
	}
	now, err := p.readReadiness(ctx, st, ref)
	if err != nil {
		if r.Comment == 0 && !r.Told {
			// Whoever asked is told once. The next event reads again.
			if _, post := st.commenter.CreateComment(ctx, ref, "@"+r.By+" I could not read what blocks this pull request. I will try again when something changes on it."); post == nil {
				_ = p.changeReport(c.Tenant, key, func(r *PullReport) { r.Told = true })
			}
		}
		return err
	}
	if now.State != github.PullOpen {
		why := "Closed without a merge."
		if now.State == github.PullMerged {
			why = "Merged."
		}
		return p.endReport(ctx, st, c, key, ref, r, presentation.ReadyEnded(product, why), true)
	}
	report, err := p.readyReportOf(ctx, st, c, ref, repo, now)
	if err != nil {
		return err
	}
	report.Product = product
	text := report.Markdown()
	sum := textHash(text)
	switch {
	case r.Comment == 0:
		id, err := st.commenter.CreateComment(ctx, ref, text)
		if err != nil {
			return err
		}
		return p.changeReport(c.Tenant, key, func(r *PullReport) { r.Comment, r.Text, r.Head = id, sum, now.SHA })
	case r.Text == sum:
		if r.Head == now.SHA {
			return nil
		}
	default:
		err := st.readiness.EditComment(ctx, ref, r.Comment, text)
		if errors.Is(err, github.ErrCommentGone) {
			// Somebody deleted it, which is an answer: it is not put back.
			return p.changeReport(c.Tenant, key, func(r *PullReport) { r.Stopped, r.Comment = true, 0 })
		}
		if err != nil {
			return err
		}
	}
	return p.changeReport(c.Tenant, key, func(r *PullReport) { r.Text, r.Head = sum, now.SHA })
}

// endReport writes a report's last text, and forgets it when its pull request
// is over.
func (p *Platform) endReport(ctx context.Context, st *seat, c clients.Client, key string, ref github.Ref, r PullReport, text string, over bool) error {
	if r.Comment != 0 && r.Text != textHash(text) {
		if err := st.readiness.EditComment(ctx, ref, r.Comment, text); err != nil && !errors.Is(err, github.ErrCommentGone) {
			return err
		}
	}
	if over {
		b := p.pullReports.Batch()
		b.Delete(c.Tenant, key)
		return b.Commit()
	}
	return p.changeReport(c.Tenant, key, func(r *PullReport) { r.Text = textHash(text) })
}

// readReadiness asks GitHub what is left, again while it has not worked out
// whether the pull request conflicts.
func (p *Platform) readReadiness(ctx context.Context, st *seat, ref github.Ref) (github.PullReadiness, error) {
	for try := 1; ; try++ {
		now, err := st.readiness.PullReadiness(ctx, ref)
		if err != nil || now.State != github.PullOpen || now.Mergeable != github.MergeUnknown || try == readyTries {
			return now, err
		}
		select {
		case <-ctx.Done():
			return now, ctx.Err()
		case <-time.After(readyWait):
		}
	}
}

// readyReportOf is the report of what GitHub said, with the head's CI and
// whether Humagen works on it.
func (p *Platform) readyReportOf(ctx context.Context, st *seat, c clients.Client, ref github.Ref, repo string, now github.PullReadiness) (presentation.ReadyReport, error) {
	out := presentation.ReadyReport{
		Head: now.SHA, Base: now.Base, Author: now.Author, Draft: now.Draft,
		Conflicts: now.Mergeable == github.MergeConflicting, Undecided: now.Mergeable == github.MergeUnknown,
		Behind: now.MergeState == github.MergeStateBehind, Blocked: now.MergeState == github.MergeStateBlocked,
		ChangesBy: now.ChangesBy, NeedsReview: now.Decision == github.ReviewsRequired, Reviewers: now.Reviewers, Unnamed: now.UnnamedReviewers,
		Threads: now.OpenThreads, MoreThreads: now.MoreThreads,
	}
	var all []github.WorkflowRun
	for page := 1; page <= readyPages; page++ {
		got, err := st.workflows.WorkflowRuns(ctx, ref, now.SHA, page)
		if err != nil {
			return out, err
		}
		all = append(all, got.Runs...)
		if got.NextPage == 0 {
			break
		}
	}
	newest := newestRuns(all)
	running, events := map[string]bool{}, map[string]int{}
	for _, run := range newest {
		events[run.Name]++
	}
	for _, run := range newest {
		switch {
		case run.Status != "completed":
			running[run.Name] = true
		case run.Conclusion == "success":
			out.Passed++
		case run.Conclusion == "neutral" || run.Conclusion == "skipped":
		default:
			name := run.Name
			if events[name] > 1 {
				name += " (" + run.Event + ")" // which of its runs failed
			}
			out.Failed = append(out.Failed, presentation.ReadyLink{Name: name, URL: run.URL})
		}
	}
	out.Running = len(running)
	if w, on := p.PullWatchOf(c.Tenant, c.ID, repo, ref.Number); on && len(out.Failed) > 0 && w.Head == now.SHA && len(w.Rounds) > 0 {
		working, err := p.ciWorking(c, clients.CIFailure{Repository: repo, Number: ref.Number, SHA: now.SHA}, w.Rounds)
		if err != nil {
			return out, err
		}
		out.Fixing = working != ""
	}
	return out, nil
}

// newestRuns is the newest run of each workflow and event on a commit, by
// name, as GitHub shows them on the pull request.
func newestRuns(all []github.WorkflowRun) []github.WorkflowRun {
	at := map[ciTrigger]int{}
	var out []github.WorkflowRun
	for _, run := range all {
		i, seen := at[triggerOf(run)]
		switch {
		case !seen:
			at[triggerOf(run)] = len(out)
			out = append(out, run)
		case run.ID > out[i].ID:
			out[i] = run
		}
	}
	slices.SortStableFunc(out, func(a, b github.WorkflowRun) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return out
}

func textHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}
