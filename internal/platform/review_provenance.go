package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/address"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	sdkjournal "github.com/urmzd/humagen-sdk/orchestration/journal"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen/internal/legacy"
	presentation "github.com/urmzd/humagen/internal/presentation/github"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

const reviewNeedsCorrection = "Review needs correction: the commit it reviewed is not recorded."
const reviewEvidenceUnavailable = "Review evidence is unavailable to this audience. An authorized summary is required."

// reviewText projects claims into references the host can substantiate. Model
// output never supplies a trusted flag. Clearing an unsupported reference makes
// every existing renderer label the evidence unverified.
//
// A review in the first format (humagen.github.review.v1) is read as v2
// here and only here, then passes the same checks, once the run has a
// reviewed commit. Without one it stays as written and renders in the first
// format, which delivery never reads as v2. One past the size limit needs
// correction, as a v2 report does.
func (p *Platform) reviewText(ctx context.Context, run runs.Run, text string, who *auth.Principal, cutoff time.Time) string {
	report, ok := presentation.ReadReview(text)
	if !ok {
		return text
	}
	first := presentation.IsFirstFormat(report.Format)
	if len(text) > 128<<10 || len(report.Findings) > 100 {
		return reviewNeedsCorrection
	}
	events, err := p.Journal.Events(run.Tenant, []string{run.ID})
	if err != nil {
		events = nil
	}
	// Historical reads must not acquire evidence created after this answer.
	// The completion timestamp is authoritative; UpdatedAt can change later.
	cutoff, cutoffSeq := reviewCutoff(events, cutoff)
	head := pinnedHead(run.Tag())
	if head == "" {
		head = readHead(events, cutoff, cutoffSeq)
	}
	// The host pins the reviewed commit; the model never supplies it, and
	// a value it wrote anyway is replaced.
	if head == "" {
		if first {
			return text
		}
		return reviewNeedsCorrection
	}
	report.UpgradeFirstFormat()
	report.Pin(head)
	tree, treeErr := p.Runs.Tree(run.Tenant, run.ID)
	byID := map[string]runs.Run{run.ID: run}
	if treeErr == nil {
		for _, child := range tree {
			byID[child.ID] = child
		}
	}
	// Continuations and explicitly shared sessions must have been read by this
	// run. A current grant alone cannot promote a model's invented reference.
	readRuns := map[string]bool{}
	deniedSessions := map[string]bool{}
	loadedSessions := map[string][]string{}
	for _, e := range events {
		done, ok := reviewToolDone(e)
		if !ok || done.Name != "session_read" || done.Error != "" || e.Time.IsZero() || cutoff.IsZero() || e.Time.After(cutoff) || cutoffSeq != 0 && e.Seq > cutoffSeq {
			continue
		}
		var args struct {
			Session string `json:"session"`
		}
		if json.Unmarshal(done.Arguments, &args) != nil || args.Session == "" {
			continue
		}
		if !p.reviewSessionAccess(ctx, run.Tenant, run.Thread, args.Session) {
			deniedSessions[args.Session] = true
			continue
		}
		ids, loaded := loadedSessions[args.Session]
		if !loaded {
			if len(loadedSessions) >= 32 {
				continue
			}
			ids, err = p.Sessions.Runs(ctx, run.Tenant, args.Session, 200)
			loadedSessions[args.Session] = ids
			if err != nil {
				continue
			}
		}
		read := reviewReadRunIDs(done.Result)
		for _, id := range ids {
			if !read[id] {
				continue
			}
			candidate, err := p.Runs.Get(run.Tenant, id)
			if err != nil || candidate.Thread != args.Session {
				continue
			}
			byID[id], readRuns[id] = candidate, true
		}
	}
	cache := map[string][]event.Envelope{run.ID: events}
	destination := p.RunPlace(run.Tenant, run).Project
	checkAuthority := func(candidate runs.Run) bool {
		if who != nil {
			if who.Tenant != run.Tenant || !p.Seer(*who).Run(candidate) {
				return false
			}
			if th, err := p.Threads.Get(run.Tenant, candidate.Thread); err == nil && th.Session != nil && !p.SeesSession(*who, candidate.Thread) {
				return false
			}
			proofs, err := p.SourceEvidence.ForRun(run.Tenant, candidate.ID)
			if err != nil {
				return false
			}
			for _, proof := range proofs {
				if !p.citationEvidenceVisible(*who, proof) {
					return false
				}
			}
			return true
		}
		if p.RunPlace(run.Tenant, candidate).Project != destination || p.publishesPrivately(candidate) {
			return false
		}
		if candidate.ID == run.ID {
			return !p.RunRequiresReviewedSummary(ctx, candidate, destination)
		}
		return !p.runNeedsSummary(ctx, candidate, destination)
	}
	authority := map[string]bool{}
	authorized := func(candidate runs.Run) bool {
		if allowed, ok := authority[candidate.ID]; ok {
			return allowed
		}
		allowed := checkAuthority(candidate)
		authority[candidate.ID] = allowed
		return allowed
	}
	if !authorized(run) {
		return reviewEvidenceUnavailable
	}
	descends := func(candidate runs.Run) bool {
		for depth := 0; depth <= 64; depth++ {
			if candidate.ID == run.ID {
				return true
			}
			var ok bool
			candidate, ok = byID[candidate.Parent]
			if !ok {
				return false
			}
		}
		return false
	}
	getEvents := func(candidate runs.Run) []event.Envelope {
		if found, ok := cache[candidate.ID]; ok {
			return found
		}
		found, err := p.Journal.Events(run.Tenant, []string{candidate.ID})
		if err != nil {
			found = nil
		}
		cache[candidate.ID] = found
		return found
	}
	count := 0
	for i := range report.Findings {
		for j := range report.Findings[i].Evidence {
			claim := &report.Findings[i].Evidence[j]
			if deniedSessions[claim.Session] {
				return reviewEvidenceUnavailable
			}
			count++
			verified := false
			if count <= 256 && !cutoff.IsZero() && authorized(run) {
				for _, candidate := range byID {
					if claim.Session == "" && candidate.ID != run.ID || claim.Session != "" && candidate.Thread != claim.Session || !descends(candidate) && !readRuns[candidate.ID] {
						continue
					}
					if !authorized(candidate) {
						return reviewEvidenceUnavailable
					}
					if candidate.ID != run.ID && !p.sessionDescendantOf(run.Tenant, candidate.Thread, run.Thread) && !readRuns[candidate.ID] {
						continue
					}
					for _, e := range getEvents(candidate) {
						if e.Time.IsZero() || e.Time.After(cutoff) || candidate.ID == run.ID && cutoffSeq != 0 && e.Seq > cutoffSeq {
							continue
						}
						if done, ok := reviewToolDone(e); ok && claim.Step != "" && (done.ID == claim.Step || e.ID == claim.Step) && (claim.Source == "" || strings.Contains(done.Result, claim.Source) || strings.Contains(string(done.Arguments), claim.Source)) {
							verified = true
						}
						if claim.Step == "" && claim.Session != "" && recordedReviewAnswer(e, candidate, claim.Source) {
							verified = true
						}
					}
				}
			}
			if !verified {
				if claim.Step != "" || claim.Session != "" {
					claim.Source = "Unverified evidence"
					claim.Observation = "The cited evidence could not be verified for this audience."
				}
				claim.Step, claim.Session = "", ""
				if claim.Source == "" {
					claim.Source = "Unverified evidence"
				}
			}
		}
	}
	data, err := json.Marshal(report)
	if err != nil {
		return reviewNeedsCorrection
	}
	return string(data)
}

// reviewToolDone reads a tool result whose executed argument provenance can
// support a review. A model's draft tool call does not establish what the
// tool actually ran with after an approval.
func reviewToolDone(e event.Envelope) (event.ToolDone, bool) {
	switch b := e.Data.(type) {
	case event.ToolDone:
		return b, true
	case event.MessageDelta:
		if b.Kind != sdktypes.WireToolExecEnd || len(b.Parent) != 0 {
			break
		}
		delta, _, err := sdkjournal.DecodeDelta(b)
		d, ok := delta.(sdktypes.ToolExecEndDelta)
		if err != nil || !ok || d.ToolCallID == "" || d.Error != "" || d.Arguments == nil || !d.Arguments.FromExecution {
			break
		}
		args := bytes.TrimSpace(d.Arguments.JSON)
		if len(args) == 0 || args[0] != '{' || !json.Valid(args) {
			break
		}
		return event.ToolDone{
			ID: d.ToolCallID, Name: d.Name, Result: d.Result, Arguments: args,
		}, true
	}
	return event.ToolDone{}, false
}

func recordedReviewAnswer(e event.Envelope, run runs.Run, source string) bool {
	var text string
	if b, ok := e.Data.(event.Completed); ok {
		text = b.Text
	} else if reviewTerminal(e) == event.TypeCompleted && run.Status == runs.Completed {
		text = run.Answer
	}
	return text != "" && (source == "" || strings.Contains(text, source))
}

func reviewReadRunIDs(result string) map[string]bool {
	out := map[string]bool{}
	var entries []struct {
		Run string `json:"run_id"`
	}
	if json.Unmarshal([]byte(result), &entries) == nil {
		for _, entry := range entries {
			if entry.Run != "" {
				out[entry.Run] = true
			}
		}
		return out
	}
	// session_read's summary mode prefixes each entry with its sequence and
	// run identity. References appearing inside model text do not count.
	for _, line := range strings.Split(result, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.HasPrefix(fields[0], "[") || !strings.HasSuffix(fields[0], "]") || !strings.HasPrefix(fields[1], "run=") {
			continue
		}
		if _, err := strconv.ParseUint(strings.Trim(fields[0], "[]"), 10, 64); err != nil {
			continue
		}
		id := strings.TrimPrefix(fields[1], "run=")
		if id != "" {
			out[id] = true
		}
	}
	return out
}

func (p *Platform) reviewEvent(ctx context.Context, e event.Envelope, who *auth.Principal) event.Envelope {
	var text string
	switch body := e.Data.(type) {
	case event.Completed:
		text = body.Text
	case event.Stopped:
		text = body.Text
	default:
		return e
	}
	if !legacy.NamesReviewFormat(text) {
		return e
	}
	run, err := p.Runs.Get(e.Tenant, e.Run)
	switch {
	case err != nil && !strings.Contains(text, presentation.ReviewFormatV2):
		// A first-format review whose run is unknown stays as written.
		return e
	case err != nil:
		text = reviewNeedsCorrection
	default:
		text = p.reviewText(ctx, run, text, who, e.Time)
	}
	switch body := e.Data.(type) {
	case event.Completed:
		body.Text = text
		e.Data = body
	case event.Stopped:
		body.Text = text
		e.Data = body
	}
	return e
}

// reviewCutoff is when a run's answer was final: its first completion or
// stop, no later than cutoff when cutoff is set, and that event's sequence.
func reviewCutoff(events []event.Envelope, cutoff time.Time) (time.Time, uint64) {
	var cutoffSeq uint64
	for _, e := range events {
		if reviewTerminal(e) == "" {
			continue
		}
		if !e.Time.IsZero() && (cutoff.IsZero() || e.Time.Before(cutoff)) {
			cutoff = e.Time
		}
		if cutoffSeq == 0 || e.Seq < cutoffSeq {
			cutoffSeq = e.Seq
		}
	}
	return cutoff, cutoffSeq
}

// reviewTerminal accepts the legacy final event, or the message-only status
// in its sequence slot. A dual status is written in the reserved slot just
// before it, and cannot certify that the legacy observer has caught up.
func reviewTerminal(e event.Envelope) string {
	switch b := e.Data.(type) {
	case event.Completed, event.Stopped:
		return e.Type
	case event.Message:
		if e.Seq == 0 || e.Seq%runtime.DefaultStride != 0 || len(b.Parent) != 0 || b.Role != string(sdktypes.RoleSystem) {
			return ""
		}
		phase, _ := b.Status()
		switch sdktypes.RunPhase(phase) {
		case sdktypes.RunCompleted:
			return event.TypeCompleted
		case sdktypes.RunStopped:
			return event.TypeStopped
		}
	}
	return ""
}

// readHead is the pull request head a run read with github_read_context
// before its answer was final, for a run whose tag pinned none.
func readHead(events []event.Envelope, cutoff time.Time, cutoffSeq uint64) string {
	head := ""
	for _, e := range events {
		done, ok := reviewToolDone(e)
		if !ok || done.Name != "github_read_context" || done.Error != "" || cutoff.IsZero() || e.Time.After(cutoff) || cutoffSeq != 0 && e.Seq > cutoffSeq {
			continue
		}
		var result struct {
			Subject struct {
				Head struct {
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"subject"`
		}
		if json.Unmarshal([]byte(done.Result), &result) == nil && result.Subject.Head.SHA != "" {
			head = result.Subject.Head.SHA
		}
	}
	return head
}

// reviewedHead is the commit a run's review is about: the head the host
// pinned when it started, else the one it read before it answered.
func (p *Platform) reviewedHead(run runs.Run) string {
	if head := pinnedHead(run.Tag()); head != "" {
		return head
	}
	events, err := p.Journal.Events(run.Tenant, []string{run.ID})
	if err != nil {
		return ""
	}
	cutoff, seq := reviewCutoff(events, time.Time{})
	return readHead(events, cutoff, seq)
}

// pinnedHead is the pull request head the host pinned when a run on GitHub
// started: the event's head, else its channel's, "" when it has none.
func pinnedHead(tag event.Envelope) string {
	if head := wire.SurfaceOf(tag).GitHubHeadSHA; transport.ValidSHA(head) {
		return head
	}
	if a, err := address.Parse(tag.Channel); err == nil {
		if head, _ := a.Param("head_sha"); transport.ValidSHA(head) {
			return head
		}
	}
	return ""
}

// asksReview reports whether the run v answers for may post a native
// review: one the host saved as asked for a review, one that called
// start_review, or one from before the host saved a shape. It reads the
// run's record alone, so a reply's delivery waits on nothing.
func (p *Platform) asksReview(c clients.Client, v transport.View) (bool, error) {
	run, err := p.Runs.Get(c.Tenant, v.RunID)
	if err != nil {
		return false, errors.New("review context is not available")
	}
	return runShape(run) != wire.ShapeReply, nil
}

func (p *Platform) reviewView(c clients.Client, v transport.View) (string, error) {
	if !legacy.NamesReviewFormat(v.Text) {
		return v.Text, nil
	}
	run, err := p.Runs.Get(c.Tenant, v.RunID)
	current, enabled := p.currentInstallation(c)
	if err != nil || v.Tenant != c.Tenant || !enabled || !current.Routes(run.Agent) {
		return "", errors.New("review context is not available")
	}
	if err := p.reviewRecorded(run.Tenant, run.ID, 0); err != nil {
		return "", err
	}
	return p.reviewText(context.Background(), run, v.Text, nil, time.Time{}), nil
}

// Observer and egress are independent consumers. Retrying until completion is
// recorded prevents a valid review from being permanently downgraded by lag.
func (p *Platform) reviewRecorded(tenant, id string, seq uint64) error {
	events, err := p.Journal.Events(tenant, []string{id})
	if err != nil {
		return errors.New("review evidence is temporarily unavailable")
	}
	for _, e := range events {
		if (seq == 0 || e.Seq == seq) && reviewTerminal(e) != "" {
			return nil
		}
	}
	return errors.New("review evidence is not recorded yet")
}

func (p *Platform) reviewPublication(ctx context.Context, e event.Envelope) (event.Envelope, error) {
	var text string
	switch body := e.Data.(type) {
	case event.Completed:
		text = body.Text
	case event.Stopped:
		text = body.Text
	}
	if legacy.NamesReviewFormat(text) {
		if err := p.reviewRecorded(e.Tenant, e.Run, e.Seq); err != nil {
			return e, err
		}
		if _, err := p.Runs.Get(e.Tenant, e.Run); err != nil {
			return e, errors.New("review context is not available")
		}
	}
	return p.reviewEvent(ctx, e, nil), nil
}

func (p *Platform) reviewSessionAccess(ctx context.Context, tenant, reader, target string) bool {
	root := func(id string) string {
		for depth := 0; depth <= 64; depth++ {
			r, err := p.Sessions.Get(ctx, tenant, id)
			if err != nil {
				return ""
			}
			if !threads.SessionParent(r.Key.Parent) {
				return r.ID
			}
			id = r.Key.Parent
		}
		return ""
	}
	a, b := root(reader), root(target)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	grants, ok := p.Sessions.(session.AccessStore)
	if !ok {
		return false
	}
	allowed, err := grants.MayRead(ctx, tenant, target, reader)
	return err == nil && allowed
}
