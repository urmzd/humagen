package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/approve"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// Housekeeping records (RFC 0021, Automations › Housekeeping).
//
// Every time a default handler does its job, the platform keeps one record:
// when, which agent or model, what it produced, its cost and its outcome. A
// run of an agent keeps one as it ends (keepHousekeepingRun, a completion
// step), and work that is no run keeps its own: a session named by the small
// model (the naming record) and an alert labelled by the rules alone. So the
// Housekeeping view lists each job the same way, whatever did it.
//
// A record is kept 7 days, at most maxJobRecords for each job of a
// workspace, newest first under job/<job>/<inverted time>/<id>. The naming
// record is also kept under naming/<session>/<message>, written once, which
// is what makes naming a session idempotent: a redelivered event finds it
// and names nothing again.

// Bounds on what is kept and read.
const (
	keepJobRecords = 7 * 24 * time.Hour
	maxJobRecords  = 1000
	// MaxHousekeepingPage is the most records one page holds.
	MaxHousekeepingPage = 50
)

// HousekeepingRun is one job done by a default handler.
type HousekeepingRun struct {
	ID string `json:"id"`
	// Job is the meter's job (HousekeepingJobs) and Event the system event
	// that started it.
	Job   string    `json:"job"`
	Event string    `json:"event"`
	At    time.Time `json:"at"`
	// Run is the run that did it, empty for work that is no run: the small
	// model's naming, the rules' label.
	Run string `json:"run,omitempty"`
	// Agent did it, empty when no agent did. Model names the model when
	// no agent did.
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Produced is what it produced, on one line: a title, a decision, a
	// label, how many notes.
	Produced string `json:"produced,omitempty"`
	// Outcome is done, failed, stopped or skipped (JobDone and the others).
	Outcome string `json:"outcome"`
	// SpendMicros is what it spent, in micro-USD. A reader without
	// billing:read is not sent it.
	SpendMicros int64 `json:"spend_micros,omitempty"`
	// Where it was done, for who may read it: the session, its project,
	// the alert and, for memory, the agent whose notes it wrote.
	Session string `json:"session,omitempty"`
	Project string `json:"project,omitempty"`
	Alert   string `json:"alert,omitempty"`
	For     string `json:"for,omitempty"`
}

// Outcomes of a housekeeping record.
const (
	JobDone    = "done"
	JobFailed  = "failed"
	JobStopped = "stopped"
	JobSkipped = "skipped"
)

// jobRecordKey sorts a job's records newest first.
func jobRecordKey(job string, at time.Time, id string) string {
	return "job/" + job + "/" + fmt.Sprintf("%019d", math.MaxInt64-at.UnixNano()) + "/" + id
}

// namingKey names the naming record of one session's message.
func namingKey(session, message string) string { return "naming/" + session + "/" + message }

// keepJobRecord keeps r, and now and then drops what is past the week or
// over the cap. A record that cannot be kept is logged: the job it records
// is done either way.
func (p *Platform) keepJobRecord(tenant string, r HousekeepingRun) {
	if p.jobRecords == nil || tenant == "" {
		return
	}
	if r.At.IsZero() {
		r.At = p.now()
	}
	r.At = r.At.UTC()
	if r.ID == "" {
		r.ID = strconv.FormatInt(r.At.UnixNano(), 36)
	}
	if err := p.jobRecords.Put(tenant, jobRecordKey(r.Job, r.At, r.ID), r); err != nil {
		p.log.Warn("platform: a housekeeping record could not be kept", "tenant", tenant, "job", r.Job, "error", err)
		return
	}
	if r.At.UnixNano()%16 == 0 {
		p.trimJobRecords(tenant, r.Job, r.At)
	}
}

// trimJobRecords drops a job's records past the week before now, and the
// oldest past maxJobRecords, a bounded page at a time. now is the newest
// record's time, so a trim reads no clock.
func (p *Platform) trimJobRecords(tenant, job string, now time.Time) {
	page, _, err := p.jobRecords.List(tenant, state.Query{Prefix: "job/" + job + "/", Limit: maxJobRecords + MaxHousekeepingPage})
	if err != nil {
		return
	}
	cutoff := now.Add(-keepJobRecords)
	b := p.jobRecords.Batch()
	for i, it := range page {
		if i >= maxJobRecords || it.Value.At.Before(cutoff) {
			b.Delete(tenant, it.Key)
		}
	}
	_ = b.Commit()
}

// claimNaming writes the naming record of a session's message once: false
// when it is there already, and the session was named from that message.
func (p *Platform) claimNaming(tenant, session, message string) (bool, error) {
	if p.jobRecords == nil {
		return true, nil
	}
	b := p.jobRecords.Batch()
	b.Create(tenant, namingKey(session, message), HousekeepingRun{Job: HousekeepingNaming, Session: session, At: p.now()})
	switch err := b.Commit(); {
	case errors.Is(err, state.ErrConflict):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// keepHousekeepingRun keeps the record of a housekeeping run that ended: a
// completion step, once a run.
func (p *Platform) keepHousekeepingRun(run runs.Run) error {
	if run.Origin != runs.OriginSystem || IsEvaluation(run) {
		return nil
	}
	meta := wire.Meta(run.Tag())
	hook := meta[metaHook]
	job := jobOfHook(hook)
	if job == "" {
		return nil
	}
	if now, err := p.Runs.Get(run.Tenant, run.ID); err == nil {
		run = now
	}
	r := HousekeepingRun{
		ID: run.ID, Job: job, Event: eventOfJob(job), At: run.UpdatedAt, Run: run.ID, Agent: run.Agent,
		Outcome: jobOutcome(run.Status), SpendMicros: run.Spent, Session: meta[metaPlaceThread], Project: meta[metaPlaceProject],
		Produced: producedBy(hook, run),
	}
	switch hook {
	case hookTriage:
		r.Alert = meta[metaFor]
	case hookMemory, hookConversation:
		r.For = meta[metaFor]
	case hookApproval:
		if parked, err := p.Runs.Get(run.Tenant, meta[metaApprovalRun]); err == nil {
			r.Session = parked.Thread
		}
	}
	p.keepJobRecord(run.Tenant, r)
	return nil
}

// jobOutcome is a run's status as a record's outcome.
func jobOutcome(s runs.Status) string {
	switch s {
	case runs.Completed:
		return JobDone
	case runs.Stopped:
		return JobStopped
	}
	return JobFailed
}

// producedBy says on one line what a housekeeping run produced. It is a
// model's words, so it is cut short and kept on one line.
func producedBy(hook string, run runs.Run) string {
	if run.Status != runs.Completed {
		return oneLine(run.Cause, 140)
	}
	switch hook {
	case hookApproval:
		if d, err := approve.Parse(run.Output); err == nil {
			return oneLine(string(d.Verdict)+": "+d.Reason, 140)
		}
		return "No decision could be read"
	case hookMemory, hookConversation:
		n := 0
		for line := range strings.SplitSeq(run.Answer, "\n") {
			if l := strings.TrimSpace(line); l != "" && !strings.EqualFold(strings.Trim(l, ".-* "), "none") {
				n++
			}
		}
		switch n {
		case 0:
			return "No notes"
		case 1:
			return "1 note proposed"
		}
		return strconv.Itoa(min(n, 3)) + " notes proposed"
	case hookTriage:
		var t struct {
			Severity string `json:"severity"`
			Cause    string `json:"cause"`
		}
		if raw, ok := structured(run.Answer); ok && json.Unmarshal(raw, &t) == nil && t.Cause != "" {
			return oneLine(t.Severity+": "+t.Cause, 140)
		}
	}
	return oneLine(run.Answer, 140)
}

// eventOfJob is the system event a meter job does its work for.
func eventOfJob(job string) string {
	for _, e := range SystemEvents() {
		if e.Housekeeping == job {
			return e.Key
		}
	}
	return ""
}

// keepRulesLabel keeps the record of an alert the rules labelled.
func (p *Platform) keepRulesLabel(tenant string, a alerts.Alert, t alerts.Triage) {
	p.keepJobRecord(tenant, HousekeepingRun{
		ID: "rules-" + a.ID, Job: HousekeepingTriage, Event: EventAlertOpened, At: t.At, Model: "rules",
		Produced: oneLine(string(t.Severity)+": "+t.Cause, 140), Outcome: JobDone,
		Session: a.Session, Project: a.Project, Alert: a.ID,
	})
}

// HousekeepingRuns is one page of a job's records, newest first, that who
// may read, and the cursor of the next page ("" for none). At most the
// last 7 days are read, and at most MaxHousekeepingPage records a page.
func (p *Platform) HousekeepingRuns(ctx context.Context, who auth.Principal, job, before string) ([]HousekeepingRun, string, error) {
	if !validJob(job) {
		return nil, "", fmt.Errorf("%w: a job is one of %s", ErrSettings, strings.Join(HousekeepingJobs(), ", "))
	}
	if p.jobRecords == nil {
		return []HousekeepingRun{}, "", nil
	}
	prefix := "job/" + job + "/"
	after := ""
	if before != "" {
		after = prefix + before
	}
	cutoff := p.now().Add(-keepJobRecords)
	out := []HousekeepingRun{}
	billing := who.Can(auth.BillingRead)
	seer := p.Seer(who)
	// A reader who may see few of a job's records reads a few pages to
	// fill one; never more than maxJobRecords records in all.
	read := 0
	for read < maxJobRecords {
		page, next, err := p.jobRecords.List(who.Tenant, state.Query{Prefix: prefix, After: after, Limit: MaxHousekeepingPage})
		if err != nil {
			return nil, "", err
		}
		for _, it := range page {
			read++
			after = it.Key
			r := it.Value
			if r.At.Before(cutoff) {
				return out, "", nil
			}
			if !mayReadJobRecord(seer, r) {
				continue
			}
			if !billing {
				r.SpendMicros = 0
			}
			out = append(out, r)
			if len(out) == MaxHousekeepingPage {
				return out, strings.TrimPrefix(it.Key, prefix), nil
			}
		}
		if next == "" {
			break
		}
	}
	return out, "", nil
}

// validJob reports whether job is one of the meter's jobs.
func validJob(job string) bool {
	for _, j := range HousekeepingJobs() {
		if j == job {
			return true
		}
	}
	return false
}

// mayReadJobRecord reports whether a reader may see a record: only one
// whose input they may read. Someone who governs every project reads all.
// Anyone else reads a record of an alert they see, of a session they read,
// and of memory for an agent they may open.
func mayReadJobRecord(seer *Seer, r HousekeepingRun) bool {
	switch {
	case r.Alert != "":
		return seer.Alert(alerts.Alert{ID: r.Alert, Project: r.Project, Session: r.Session})
	case r.Session != "":
		return seer.Place(Place{Project: r.Project, Thread: r.Session})
	case r.For != "":
		return seer.MemoryOwner(r.For)
	}
	return seer.Place(Place{Project: r.Project})
}
