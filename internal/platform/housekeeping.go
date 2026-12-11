package platform

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	saigetypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/usage"
)

// Housekeeping's ceiling and meter (RFC 0019).
//
// The platform does model work of its own around conversations: it names
// sessions, and, for the jobs an admin assigns an agent, writes memory and
// conversation notes, summarizes a long conversation's oldest turns, has the
// approval agent decide held calls, and triages alerts. Each of these is a
// housekeeping job. Every model call they make is counted in the usage
// ledger, as a run's are, and every run and spend is kept by UTC day and by
// job, so the jobs' cost can be read for the last week (HousekeepingUsage).
//
// The workspace's spend and token limits hold housekeeping, and so does a
// daily ceiling of its own, workspace.housekeeping (by default 2,000 runs
// and $5 a day). A job held at either does without its model: a session
// keeps its first-message title, no note is written, history keeps only its
// extract, and an approval question waits for a person. Triage is admitted
// under the limits like any run (alert_triage.go), so the ceiling does not
// hold it, though its runs and spend are kept with the others'.

// Housekeeping jobs, as the meter and GET /api/usage name them.
const (
	// HousekeepingNaming names sessions: the small-model call every session gets,
	// and the title hook where an admin assigned a title agent.
	HousekeepingNaming = "naming"
	// HousekeepingMemory writes memory and conversation notes.
	HousekeepingMemory = "memory"
	// HousekeepingSummaries summarizes a long conversation's oldest turns.
	HousekeepingSummaries = "summaries"
	// HousekeepingApproval is the approval agent's decisions in Auto sessions.
	HousekeepingApproval = "approval"
	// HousekeepingTriage triages alerts as they open.
	HousekeepingTriage = "triage"
)

// HousekeepingJobs are the jobs, in the order they are shown.
func HousekeepingJobs() []string {
	return []string{HousekeepingNaming, HousekeepingMemory, HousekeepingSummaries, HousekeepingApproval, HousekeepingTriage}
}

// jobOfHook is the job a housekeeping run's hook does, or "" for none.
func jobOfHook(hook string) string {
	switch hook {
	case hookTitle:
		return HousekeepingNaming
	case hookMemory, hookConversation, hookMemoryAsk:
		return HousekeepingMemory
	case hookHistory:
		return HousekeepingSummaries
	case hookApproval:
		return HousekeepingApproval
	case hookTriage:
		return HousekeepingTriage
	}
	return ""
}

// capped reports whether the daily ceiling holds a job: every job but
// triage, which the limits admit like any run.
func capped(job string) bool { return job != "" && job != HousekeepingTriage }

// Housekeeping is a workspace's daily ceiling on housekeeping: runs started
// and micro-USD spent in a UTC day, across every job the ceiling holds. A
// zero starts or spends nothing.
type Housekeeping struct {
	DailyRuns        int   `json:"daily_runs"`
	DailySpendMicros int64 `json:"daily_spend_micros"`
}

// DefaultHousekeeping is the ceiling of a workspace that sets none.
func DefaultHousekeeping() *Housekeeping {
	return &Housekeeping{DailyRuns: spec.DefaultHousekeepingRuns, DailySpendMicros: spec.DefaultHousekeepingSpend}
}

// SetHousekeeping replaces a workspace's housekeeping ceiling. The platform
// file sets it (workspace.housekeeping); a settings write from the console
// leaves it as it is.
func (p *Platform) SetHousekeeping(tenant string, h Housekeeping) error {
	if h.DailyRuns < 0 || h.DailySpendMicros < 0 {
		return fmt.Errorf("%w: housekeeping: a ceiling is zero or more", ErrSettings)
	}
	return p.settings.update(tenant, func(v *storedSettings) error {
		if v.Housekeeping != nil && *v.Housekeeping == h {
			return state.ErrUnchanged
		}
		v.Housekeeping = &h
		return nil
	})
}

// keepHousekeepingDays is how many UTC days of tallies a workspace keeps:
// the week the jobs' cost is read for, and today.
const keepHousekeepingDays = 8

// housekeepingMeter is where the jobs' tallies are kept: by UTC day, and
// each job's failures in a row.
type housekeepingMeter struct {
	once    sync.Once
	days    *state.Table[housekeepingDay]
	streaks *state.Table[housekeepingStreak]
}

// housekeepingDay is one UTC day's tallies, by job, and why its ceiling
// first held a job, once one has.
type housekeepingDay struct {
	Jobs map[string]jobTally `json:"jobs"`
	Held string              `json:"held,omitempty"`
	// HeldUnder is the ceiling the day was held under. The day's hold is
	// resolved only once the ceiling differs from it and the day is under
	// the new one (heldHousekeeping): a start given back at the ceiling
	// takes the day below it for a moment, and the next job takes it back,
	// so resolving then would tell the hold again and again.
	HeldUnder *Housekeeping `json:"held_under,omitempty"`
}

// jobTally is what one job ran and spent in a day, and how many of its runs
// have started and not yet ended. A start is kept when it is let through, so
// runs that start together cannot all pass the ceiling's check.
type jobTally struct {
	Runs   int   `json:"runs"`
	Micros int64 `json:"micros"`
	Going  int   `json:"going,omitempty"`
}

// housekeepingStreak is how many of a job's latest runs failed in a row,
// and when the latest ended.
type housekeepingStreak struct {
	Failed int       `json:"failed"`
	At     time.Time `json:"at"`
}

func dayKey(at time.Time) string { return "day:" + at.UTC().Format(time.DateOnly) }

func streakKey(job string) string { return "streak:" + job }

// meter opens the tallies on the store every process shares, or in memory
// without one.
func (p *Platform) meter() *housekeepingMeter {
	m := &p.maintenance.housekeeping
	m.once.Do(func() {
		st := p.vaultRows
		if st == nil {
			st = state.NewMemory()
		}
		m.days = state.NewTable[housekeepingDay](st, "housekeeping-days")
		m.streaks = state.NewTable[housekeepingStreak](st, "housekeeping-streaks")
	})
	return m
}

// housekeepingHeld says why a job may not start in a place now, or "" when
// it may: the workspace's day at its ceiling, or a spend or token limit the
// place falls under reached. A limit that cannot be read holds it.
func (p *Platform) housekeepingHeld(tenant, project, agent, job string) string {
	if job == "" {
		return ""
	}
	now := p.now()
	if capped(job) {
		ceiling := p.Settings(tenant).Housekeeping
		day, err := p.meter().days.Lookup(tenant, dayKey(now))
		if err != nil && !errors.Is(err, state.ErrNotFound) {
			why := "the day's housekeeping could not be read"
			p.heldForTheDay(tenant, why, true)
			return why
		}
		if why := overCeiling(day.Value, ceiling); why != "" {
			if day.Value.Held == "" {
				p.heldForTheDay(tenant, why, false)
			}
			return why
		}
	}
	project = projectOf(project)
	applied, err := p.applied(tenant, chainOf(project, p.Projects.Tree(tenant).Ancestors(project)), agent, "", now)
	if err != nil {
		return "its limits could not be read"
	}
	if d := policy.Decide(spendLimits(applied), policy.Request{}); d.Verdict == policy.Deny || d.Verdict == policy.NeedsApproval {
		return d.Reason
	}
	return ""
}

// overCeiling says why a day's capped jobs are at the ceiling, or "": the
// runs that ended and the ones still going, and what the ended ones spent.
// Spend is known only when a run ends, so runs already going may pass the
// spend ceiling by what they spend; the run ceiling holds exactly.
func overCeiling(day housekeepingDay, ceiling *Housekeeping) string {
	var runs int
	var micros int64
	for name, t := range day.Jobs {
		if capped(name) {
			runs, micros = runs+t.Runs+t.Going, micros+t.Micros
		}
	}
	switch {
	case runs >= ceiling.DailyRuns:
		return fmt.Sprintf("the workspace's housekeeping has started its %d runs for the day", ceiling.DailyRuns)
	case micros >= ceiling.DailySpendMicros:
		return fmt.Sprintf("the workspace's housekeeping has spent its %s for the day", money(ceiling.DailySpendMicros))
	}
	return ""
}

// startHousekeeping lets a job start in a place, or says why it may not, as
// housekeepingHeld does, and keeps a capped job's start in the day's tally in
// the same write that checks the ceiling. day is the UTC date the start is
// kept on, or "" when none is kept, so the run gives it back on that day
// however late it ends. release gives the start back when the run was not
// started after all; a run that ends gives it back as it is counted
// (countHousekeeping).
func (p *Platform) startHousekeeping(tenant, project, agent, job string) (why, day string, release func()) {
	release = func() {}
	if why = p.housekeepingHeld(tenant, project, agent, job); why != "" || !capped(job) {
		return why, "", release
	}
	ceiling := p.Settings(tenant).Housekeeping
	now := p.now()
	_, err := p.meter().days.Update(tenant, dayKey(now), func(v housekeepingDay, _ bool) (housekeepingDay, error) {
		if why = overCeiling(v, ceiling); why != "" {
			return v, state.ErrUnchanged
		}
		jobs := maps.Clone(v.Jobs)
		if jobs == nil {
			jobs = map[string]jobTally{}
		}
		t := jobs[job]
		t.Going++
		jobs[job] = t
		v.Jobs = jobs
		return v, nil
	})
	if err != nil {
		why = "the day's housekeeping could not be read"
		p.heldForTheDay(tenant, why, true)
		return why, "", release
	}
	if why != "" {
		p.heldForTheDay(tenant, why, false)
		return why, "", release
	}
	day = now.UTC().Format(time.DateOnly)
	return "", day, func() {
		if err := p.giveBackStart(tenant, job, day); err != nil {
			p.log.Warn("platform: a housekeeping start could not be given back", "tenant", tenant, "job", job, "error", err)
		}
	}
}

// giveBackStart takes one start of a job out of the tally of the UTC date
// it was kept on. A day already dropped has none to give back.
func (p *Platform) giveBackStart(tenant, job, day string) error {
	_, err := p.meter().days.Update(tenant, "day:"+day, func(v housekeepingDay, _ bool) (housekeepingDay, error) {
		t, ok := v.Jobs[job]
		if !ok || t.Going == 0 {
			return v, state.ErrUnchanged
		}
		jobs := maps.Clone(v.Jobs)
		t.Going--
		jobs[job] = t
		v.Jobs = jobs
		return v, nil
	})
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	return err
}

// projectOf is a run's project as limits read it: "" for the root.
func projectOf(project string) string {
	if project == "~" {
		return ""
	}
	return project
}

// countHousekeeping keeps one run of a job and what it spent in today's
// tally, and whether it failed in the job's streak: a failure adds one, an
// answer starts the count again, and stopped is neither. started is the UTC
// date its start was kept on (startHousekeeping), where it is given back: a
// run that crosses midnight leaves the day it started on as it ends. ""
// gives it back today. Tallies older than keepHousekeepingDays are dropped as
// days pass.
func (p *Platform) countHousekeeping(tenant, job, started string, micros int64, failed, stopped bool) error {
	m, now := p.meter(), p.now()
	today := now.UTC().Format(time.DateOnly)
	if started != "" && started != today {
		if err := p.giveBackStart(tenant, job, started); err != nil {
			return err
		}
	}
	first := false
	_, err := m.days.Update(tenant, dayKey(now), func(v housekeepingDay, ok bool) (housekeepingDay, error) {
		first = !ok
		jobs := maps.Clone(v.Jobs)
		if jobs == nil {
			jobs = map[string]jobTally{}
		}
		t := jobs[job]
		t.Runs++
		t.Micros += max(micros, 0)
		if started == "" || started == today {
			t.Going = max(t.Going-1, 0)
		}
		jobs[job] = t
		v.Jobs = jobs
		return v, nil
	})
	if err != nil {
		return err
	}
	if !stopped {
		_, err = m.streaks.Update(tenant, streakKey(job), func(v housekeepingStreak, _ bool) (housekeepingStreak, error) {
			switch {
			case failed:
				v.Failed++
			case v.Failed == 0:
				return v, state.ErrUnchanged
			default:
				v.Failed = 0
			}
			v.At = now
			return v, nil
		})
		if err != nil {
			return err
		}
	}
	// A day's first count drops the day that just left the week.
	if first {
		p.dropOldHousekeeping(tenant, now)
	}
	return nil
}

// dropOldHousekeeping drops the day that just left the week.
func (p *Platform) dropOldHousekeeping(tenant string, now time.Time) {
	if err := p.meter().days.Delete(tenant, dayKey(now.AddDate(0, 0, -keepHousekeepingDays))); err != nil && !errors.Is(err, state.ErrNotFound) {
		p.log.Warn("platform: an old housekeeping tally could not be dropped", "tenant", tenant, "error", err)
	}
}

// meterHousekeepingRun keeps an ended housekeeping run in its job's tally,
// with what it spent of its own: a completion step, once per run.
func (p *Platform) meterHousekeepingRun(run runs.Run) error {
	if run.Origin != runs.OriginSystem || IsEvaluation(run) {
		return nil
	}
	job := jobOfHook(wire.Meta(run.Tag())[metaHook])
	if job == "" {
		return nil
	}
	// What it spent is settled into the run by the usage step before this.
	if now, err := p.Runs.Get(run.Tenant, run.ID); err == nil {
		run = now
	}
	started := wire.Meta(run.Tag())[metaHookDay]
	return p.countHousekeeping(run.Tenant, job, started, run.Spent, run.Status == runs.Failed, run.Status == runs.Stopped)
}

// meterModelCall counts one model call made outside a run, as a session's
// naming is, in the usage ledger: toward the workspace, the place's project
// and its ancestors, and the agent it was made for, priced on the
// provider's rate card as a turn prices its calls. A call with no price is
// counted as unpriced. It answers what the call spent.
func (p *Platform) meterModelCall(tenant, project, agent, kind string, prov saigetypes.Provider, u saigetypes.UsageDelta) usage.Spend {
	call := event.UsageCall{
		PromptTokens: u.PromptTokens, CachedPromptTokens: u.CachedPromptTokens, CacheWriteTokens: u.CacheWriteTokens,
		CompletionTokens: u.CompletionTokens, ResponseCacheHit: u.CacheHit,
	}
	billed := saigetypes.UsageFromDelta(u)
	caps, _ := saigetypes.ProviderCapabilities(prov)
	if pr := caps.Pricing; !u.CacheHit && billed.Total() > 0 && !pr.IsZero() && !pr.Unpriced(billed) {
		currency := pr.Currency
		if currency == "" {
			currency = saigetypes.DefaultCurrency
		}
		call.Cost = &event.Cost{Micros: int64(pr.Cost(billed)), Currency: currency, AsOf: pr.AsOf}
	}
	spend := usage.OfCall(call)
	if p.Usage == nil {
		return spend
	}
	project = projectOf(project)
	var id [8]byte
	_, _ = rand.Read(id[:])
	if _, _, err := p.Usage.Record(usage.Entry{
		Kind: usage.Spent, Key: kind + ":" + hex.EncodeToString(id[:]), Tenant: tenant, Project: project,
		Within: p.Projects.Tree(tenant).Ancestors(project), Agent: agent, At: p.now(), Spend: &spend,
	}); err != nil {
		p.log.Error("platform: a housekeeping call's usage could not be written", "tenant", tenant, "job", kind, "error", err)
	}
	return spend
}

// HousekeepingUsage is what housekeeping started and spent: today, against
// the workspace's ceiling, and over the last 7 days by job. Spend is micro-USD
// priced in US dollars.
type HousekeepingUsage struct {
	DailyRuns        int   `json:"daily_runs"`
	DailySpendMicros int64 `json:"daily_spend_micros"`
	// TodayRuns and TodaySpendMicros are today's, UTC, across the jobs the
	// ceiling holds: runs that ended, and what they spent.
	TodayRuns        int   `json:"today_runs"`
	TodaySpendMicros int64 `json:"today_spend_micros"`
	// TodayGoing is today's runs of those jobs started and not yet ended.
	// The ceiling holds the day once TodayRuns and TodayGoing together reach
	// DailyRuns.
	TodayGoing int `json:"today_going"`
	// Jobs are each job's last 7 days, today among them, in the order
	// HousekeepingJobs gives.
	Jobs []HousekeepingJob `json:"jobs"`
}

// HousekeepingJob is one job's last 7 days.
type HousekeepingJob struct {
	Job         string `json:"job"`
	Runs        int    `json:"runs"`
	SpendMicros int64  `json:"spend_micros"`
	// Capped is whether the daily ceiling holds the job: every job but
	// triage, which the limits admit like any run.
	Capped bool `json:"capped"`
}

// HousekeepingUsage reads a workspace's housekeeping: seven day tallies.
func (p *Platform) HousekeepingUsage(tenant string) (HousekeepingUsage, error) {
	ceiling := p.Settings(tenant).Housekeeping
	out := HousekeepingUsage{DailyRuns: ceiling.DailyRuns, DailySpendMicros: ceiling.DailySpendMicros}
	now := p.now()
	keys := make([]string, 7)
	for i := range keys {
		keys[i] = dayKey(now.AddDate(0, 0, -i))
	}
	days, err := p.meter().days.LookupMany(tenant, keys)
	if err != nil {
		return HousekeepingUsage{}, err
	}
	week := map[string]jobTally{}
	for _, d := range days {
		for job, t := range d.Value.Jobs {
			w := week[job]
			w.Runs, w.Micros = w.Runs+t.Runs, w.Micros+t.Micros
			week[job] = w
			if d.Key == keys[0] && capped(job) {
				out.TodayRuns, out.TodaySpendMicros = out.TodayRuns+t.Runs, out.TodaySpendMicros+t.Micros
				out.TodayGoing += t.Going
			}
		}
	}
	for _, job := range HousekeepingJobs() {
		out.Jobs = append(out.Jobs, HousekeepingJob{Job: job, Runs: week[job].Runs, SpendMicros: week[job].Micros, Capped: capped(job)})
	}
	return out, nil
}

// failingJobs are the jobs whose latest runs failed at least n in a row,
// by job, with when the latest of them ended.
func (p *Platform) failingJobs(tenant string, n int) (map[string]time.Time, error) {
	keys := make([]string, 0, len(HousekeepingJobs()))
	for _, job := range HousekeepingJobs() {
		keys = append(keys, streakKey(job))
	}
	items, err := p.meter().streaks.LookupMany(tenant, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, it := range items {
		job, _ := strings.CutPrefix(it.Key, "streak:")
		if it.Value.Failed >= n && slices.Contains(HousekeepingJobs(), job) {
			out[job] = it.Value.At
		}
	}
	return out, nil
}
