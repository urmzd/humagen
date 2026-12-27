package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// Read confinement on the routes that name one object. Every route that names
// a run, a thread, a published file or an agent asks the platform's one read
// rule (platform.Seer) before its handler runs, and an object the caller may
// not read answers exactly as one that does not exist: 404 "not found". The
// list routes filter what they return with the same rule, each in its handler.

// notFound answers as a missing object does.
func notFound(w http.ResponseWriter) { fail(w, http.StatusNotFound, "not found") }

// errNotSeen is what a handler returns for an object the caller may not read.
// It answers as notFound does.
var errNotSeen = errors.New("not found")

// seenRun guards a route under /api/runs/{id}: the run must be one the caller
// may read. A run that does not exist is left to the handler, which says so
// in the same words.
func (s *Server) seenRun(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		run, err := s.P.Runs.Get(who.Tenant, r.PathValue("id"))
		if err != nil || !s.P.Seer(who).Run(run) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenThread guards a route under /api/threads/{id}: its project, and in a
// private thread taking part in it.
func (s *Server) seenThread(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		id := r.PathValue("id")
		th, err := s.P.ThreadRecord(who.Tenant, id)
		if err == nil && !s.P.Seer(who).Conversation(id, th.Project) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenArtifact guards a route under /api/artifacts/{id}: where the file was
// published.
func (s *Server) seenArtifact(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		a, err := s.P.Artifacts.Get(who.Tenant, r.PathValue("id"))
		if err != nil || !s.P.Seer(who).Artifact(a) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenAgent guards a route under /api/agents/{name}: an agent that lives in a
// project is read only by those who see the project.
func (s *Server) seenAgent(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		if !s.P.Seer(who).Agent(r.PathValue("name")) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenAlert guards a route under /api/alerts/{id}: the run that raised the
// alert, or its project, and its agent. An alert that does not exist is left
// to the handler, which says so in the same words.
func (s *Server) seenAlert(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		a, err := s.P.Alerts.Alert(who.Tenant, r.PathValue("id"))
		switch {
		case errors.Is(err, alerts.ErrNotFound):
		case err != nil:
			s.problem(w, err)
			return
		case !s.P.Seer(who).Alert(a):
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenRule guards a route under /api/alert-rules/{name}: the project and the
// agent the rule watches. One that does not exist is left to the handler.
func (s *Server) seenRule(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		rule, err := s.P.Alerts.Rule(who.Tenant, r.PathValue("name"))
		if err == nil && !s.P.Seer(who).Rule(rule) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenProject guards a route under /api/projects/{name}: a project the caller
// has no role in reads as one that does not exist. One that does not exist is
// left to the handler.
func (s *Server) seenProject(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		name := projects.NameOf(r.PathValue("name"))
		if s.P.HasProject(who.Tenant, name) && !s.P.Seer(who).Project(name) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// seenSuite guards a route under /api/evals/{name}: a suite that tests an
// agent the caller may not read reads as one that does not exist.
func (s *Server) seenSuite(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		suite, err := s.P.Evals.Get(who.Tenant, r.PathValue("name"))
		if err == nil && !s.P.Seer(who).Suite(suite) {
			notFound(w)
			return
		}
		h(w, r, who)
	}
}

// inboxNotice is an inbox notice on the event stream: to a client's machine,
// about a message addressed to a person it maps, it says for whom, and for a
// background result asked in its own Slack thread, where to reply.
type inboxNotice struct {
	inbox.Notice
	For     *platform.ActAs        `json:"for,omitempty"`
	ReplyIn *platform.SurfaceReply `json:"reply_in,omitempty"`
}

// runGate rechecks the current audience for every event in a subscription.
type runGate struct {
	p   *platform.Platform
	who auth.Principal
	ctx context.Context
	// recorded are runs whose record was read once: a record, once written,
	// stays, so a run in it is never waited for again. missing are runs
	// whose record did not appear within runRecordWait.
	recorded, missing map[string]bool
	// A Slack host can observe only the DM run explicitly requested by id.
	slackDM string
}

// runRecordWait is how long a stream waits for the record of a run it hears
// of before the run is recorded. A run's first event is published before its
// record is written (Platform.Invoke), and the replica admitting it is the
// only one that knows its place meanwhile, so a reader on another replica
// waits this long rather than drop the run's first events.
const runRecordWait = 2 * time.Second

func newRunGate(ctx context.Context, p *platform.Platform, who auth.Principal) *runGate {
	return &runGate{p: p, who: who, ctx: ctx, recorded: map[string]bool{}, missing: map[string]bool{}}
}

// record is a run's record, waited for as seen waits for it. It grants
// nothing. A stream that hears more runs than it shows asks it which are
// its own before it asks seen, whose answer may be recorded as a read.
func (g *runGate) record(run string) (runs.Run, bool) {
	r, err := g.p.Runs.Get(g.who.Tenant, run)
	if err != nil && !g.recorded[run] && !g.missing[run] {
		if g.p.AwaitRunRecord(g.ctx, g.who.Tenant, run, runRecordWait) {
			r, err = g.p.Runs.Get(g.who.Tenant, run)
		} else {
			g.missing[run] = true
		}
	}
	return r, err == nil
}

func (g *runGate) seen(run string) bool {
	// Placement and private participants can change during a subscription. An
	// earlier verdict must never authorize an event after that audience changes.
	if g.canRead(run) {
		g.recorded[run] = true
		return true
	}
	if g.recorded[run] || g.missing[run] {
		return false
	}
	if !g.p.AwaitRunRecord(g.ctx, g.who.Tenant, run, runRecordWait) {
		g.missing[run] = true
		return false
	}
	g.recorded[run] = true
	return g.canRead(run)
}

func (g *runGate) canRead(run string) bool {
	// The subscription ends when its reader's roles change (followed).
	if g.ctx.Err() != nil {
		return false
	}
	if g.p.Seer(g.who).RunID(run) {
		return true
	}
	if run == "" || run != g.slackDM {
		return false
	}
	r, err := g.p.Runs.Get(g.who.Tenant, run)
	return err == nil && g.p.MayDeliverSlackDM(g.who, r)
}
