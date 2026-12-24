package platform

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/bus"

	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// Workspace alerts (RFC 0019, slice 4). Broken machinery is not a
// suggestion: workspace maintenance raises a Normal alert of kind workspace
// for it, which sits in its recipient's alert session, counts in the badge,
// and resolves itself once its cause is gone. It has five causes:
//
//   - a schedule failed 3 times in a row: for whoever wrote what it runs,
//     else role:admin;
//   - a housekeeping job keeps failing: its last 3 runs failed;
//   - the day's housekeeping ceiling holds its jobs, or the day's tally
//     could not be read: raised as the first job is held, once for each
//     hold (once a process while the tally cannot be written), and resolved
//     as the day ends or once the day is no longer at the ceiling;
//   - automatic review paused on a pull request in the last week;
//   - automatic review is on while the agent that reviews is a Store agent
//     the workspace has not installed;
//   - a system event's group set events aside (dead events): one alert a
//     day while any is held;
//   - a system event's group is more than 5 minutes behind.
//
// All but the first are for role:admin. There is no cap. One a person
// resolves while its cause stays returns after workspaceQuiet. Each key is
// workspace/<cause>/<target>.

// The causes of a workspace alert, as its key names them.
const (
	causeScheduleFailing     = "schedule.failing"
	causeHousekeepingFailing = "housekeeping.failing"
	causeHousekeepingHeld    = "housekeeping.held"
	causeReviewPaused        = "review.paused"
	causeReviewMissing       = "review.missing"
	// causeEventsDead is a system event's group holding dead events: one
	// alert a day while any is held (system_event_groups.go).
	causeEventsDead = "events.dead"
	// causeEventsBehind is a system event's group more than maxGroupLag
	// behind.
	causeEventsBehind = "events.behind"
)

const (
	// failuresInARow is how many ended runs in a row a schedule or a
	// housekeeping job fails before admins are told.
	failuresInARow = 3
	// failingLife is how long a housekeeping job's failures stay a cause
	// with no newer run.
	failingLife = 7 * 24 * time.Hour
	// pausedLife is how long a paused automatic review stays a cause.
	pausedLife = 7 * 24 * time.Hour
	// maxPullReviewsRead bounds the pull requests read of each client.
	maxPullReviewsRead = 200
	// workspaceQuiet is how long a workspace alert a person resolved stays
	// quiet while its cause stays.
	workspaceQuiet = 24 * time.Hour
)

// workspaceCauses are the causes, in the order a pass reads them.
func workspaceCauses() []string {
	return []string{causeScheduleFailing, causeHousekeepingFailing, causeHousekeepingHeld, causeReviewPaused, causeReviewMissing, causeEventsDead, causeEventsBehind}
}

func workspaceAlertKey(cause, target string) string { return "workspace/" + cause + "/" + target }

// workspaceCauseOf is the cause a workspace alert's key names, or "" for a
// key no cause here names (such as the one an admin is told by, when agents
// cannot answer).
func workspaceCauseOf(key string) string {
	rest, ok := strings.CutPrefix(key, "workspace/")
	if !ok {
		return ""
	}
	cause, _, _ := strings.Cut(rest, "/")
	if !slices.Contains(workspaceCauses(), cause) {
		return ""
	}
	return cause
}

// failingTitles are what a workspace alert about a failing job says.
var failingTitles = map[string]string{
	HousekeepingNaming:    "Session naming keeps failing",
	HousekeepingMemory:    "Memory notes keep failing",
	HousekeepingSummaries: "History summaries keep failing",
	HousekeepingApproval:  "Approval decisions keep failing",
	HousekeepingTriage:    "Alert triage keeps failing",
}

// settleWorkspaceAlerts makes a workspace's open workspace alerts what its
// machinery says now: each cause read raises what it finds and resolves
// what it no longer finds, and a cause that could not be read leaves its
// alerts as they are. all are the workspace's alerts as the pass read them.
func (p *Platform) settleWorkspaceAlerts(ctx context.Context, tenant string, all []alerts.Alert) error {
	var failed []error
	want, read := map[string]alerts.Alert{}, map[string]bool{}
	for _, cause := range workspaceCauses() {
		found, err := p.workspaceCause(ctx, tenant, cause)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", cause, err))
			continue
		}
		read[cause] = true
		for key, a := range found {
			want[key] = a
		}
	}
	now, by := p.now(), p.cfg.EntryAgent
	open := map[string]alerts.Alert{}
	quiet := map[string]bool{}
	for _, a := range all {
		cause := workspaceCauseOf(a.Rule)
		if a.Kind != alerts.Workspace || cause == "" {
			continue
		}
		if !a.Open() {
			// One a person resolved stays quiet a while: they saw it.
			if a.AckedBy != by && now.Sub(a.AckedAt) < workspaceQuiet {
				quiet[a.Rule] = true
			}
			continue
		}
		if _, still := want[a.Rule]; !still && read[cause] {
			_, err := p.AckAlert(tenant, a.ID, by)
			failed = append(failed, err)
			continue
		}
		open[a.Rule] = a
	}
	for _, key := range slices.Sorted(maps.Keys(want)) {
		a := want[key]
		if have, isOpen := open[key]; isOpen {
			if have.Title != a.Title || have.Body != a.Body || !slices.Equal(have.Who, a.Who) {
				_, err := p.Alerts.Restate(tenant, have.ID, a.Title, a.Body, a.Who)
				failed = append(failed, err)
			}
			continue
		}
		if quiet[key] {
			continue
		}
		failed = append(failed, p.raiseWorkspaceAlert(tenant, key, a))
	}
	return errors.Join(failed...)
}

// raiseWorkspaceAlert raises a workspace alert under key unless one is open,
// with a message in its recipients' alert session, where it counts in the
// badge.
func (p *Platform) raiseWorkspaceAlert(tenant, key string, a alerts.Alert) error {
	a.At = p.now()
	raised, ok, err := p.Alerts.Raise(tenant, key, a)
	if err != nil || !ok {
		return err
	}
	if err := p.inboxAlertCompletion(tenant, raised); err != nil {
		p.log.Warn("platform: a workspace alert's message could not be kept", "tenant", tenant, "alert", raised.ID, "error", err)
	}
	return nil
}

// workspaceCause is what one cause finds now, by key.
func (p *Platform) workspaceCause(ctx context.Context, tenant, cause string) (map[string]alerts.Alert, error) {
	switch cause {
	case causeScheduleFailing:
		return p.failingSchedules(ctx, tenant)
	case causeHousekeepingFailing:
		return p.failingHousekeeping(tenant)
	case causeHousekeepingHeld:
		return p.heldHousekeeping(tenant)
	case causeReviewPaused:
		return p.pausedReviews(tenant)
	case causeReviewMissing:
		return p.missingReviewers(ctx, tenant)
	case causeEventsDead:
		return p.deadEventAlerts(ctx, tenant)
	case causeEventsBehind:
		return p.laggingGroupAlerts(ctx, tenant)
	}
	return nil, nil
}

// deadEventAlerts tells admins once a day that system events were given up
// on: one alert for the day, whatever groups hold them, resolved once none
// is held.
func (p *Platform) deadEventAlerts(ctx context.Context, tenant string) (map[string]alerts.Alert, error) {
	out := map[string]alerts.Alert{}
	graves, ok := p.broker.(bus.Groups)
	if !ok {
		return out, nil
	}
	dead := 0
	for _, g := range p.systemGroups() {
		lag, err := graves.Lag(ctx, g.name, p.groupSubscription(g, tenant))
		if err != nil {
			return nil, err
		}
		dead += lag.Dead
	}
	if dead == 0 {
		return out, nil
	}
	admins, ok := p.admins(tenant)
	if !ok {
		return out, nil
	}
	day := p.now().UTC().Format(time.DateOnly)
	out[workspaceAlertKey(causeEventsDead, day)] = p.workspaceAlert(admins, p.cfg.EntryAgent, "",
		"System events could not be handled",
		fmt.Sprintf("%d events failed every try and were set aside. Open Housekeeping to send them again.", dead),
		"/automations/housekeeping", "No event is set aside.")
	return out, nil
}

// laggingGroupAlerts tells admins of a system event's group more than
// maxGroupLag behind: one alert for each group, resolved once it catches
// up. Its events wait meanwhile, and none may wait past the bus's
// retention.
func (p *Platform) laggingGroupAlerts(ctx context.Context, tenant string) (map[string]alerts.Alert, error) {
	out := map[string]alerts.Alert{}
	graves, ok := p.broker.(bus.Groups)
	if !ok {
		return out, nil
	}
	settings, _, err := p.settings.read(tenant)
	if err != nil {
		return nil, err
	}
	var admins []string
	for _, g := range p.systemGroups() {
		// A rollback leaves earlier bus-owned work with the group.
		if settings.Event(g.event).Dispatch == DispatchHook && !slices.ContainsFunc(settings.DispatchClocks[g.event].Past, func(b dispatchBoundary) bool { return b.Mode == DispatchBus }) {
			continue
		}
		lag, err := graves.Lag(ctx, g.name, p.groupSubscription(g, tenant))
		if err != nil {
			return nil, err
		}
		if lag.Oldest.IsZero() || p.now().Sub(lag.Oldest) <= maxGroupLag {
			continue
		}
		if admins == nil {
			var ok bool
			if admins, ok = p.admins(tenant); !ok {
				return out, nil
			}
		}
		info, _ := systemEvent(g.event)
		out[workspaceAlertKey(causeEventsBehind, g.name)] = p.workspaceAlert(admins, p.cfg.EntryAgent, "",
			info.Job+" is behind",
			fmt.Sprintf("%d events have waited more than %d minutes.", lag.Pending, int(maxGroupLag/time.Minute)),
			"/automations/housekeeping", "It catches up.")
	}
	return out, nil
}

// workspaceAlert is a workspace alert as a cause wants it, for who.
func (p *Platform) workspaceAlert(who []string, agent, project, title, body, action, resolveWhen string) alerts.Alert {
	return alerts.Alert{
		Kind: alerts.Workspace, Priority: alerts.Normal, Severity: alerts.Warning, State: alerts.OpenState,
		Agent: agent, Project: project, Title: title, Body: body, Action: action, ResolveWhen: resolveWhen,
		Who: who, Notify: slices.Clone(who),
	}
}

// admins is role:admin as a recipient, or false when the workspace's policy
// has no admin role, which is logged once.
func (p *Platform) admins(tenant string) ([]string, bool) {
	pol := p.cfg.Policy
	if pol == nil {
		pol = auth.DefaultPolicy()
	}
	if !pol.HasRole(auth.Admin) {
		if _, told := p.maintenance.noAdmin.LoadOrStore(tenant, true); !told {
			p.log.Warn("platform: a workspace alert for role:admin is not raised: the policy has no admin role", "tenant", tenant)
		}
		return nil, false
	}
	return []string{alerts.RolePrefix + string(auth.Admin)}, true
}

// failingSchedules are the schedules, on and not paused, whose last
// failuresInARow ended runs in the read window all failed. Each is for
// whoever wrote what it runs, when they may read alerts and its agent, else
// role:admin.
func (p *Platform) failingSchedules(ctx context.Context, tenant string) (map[string]alerts.Alert, error) {
	act, err := p.activity(ctx, tenant)
	if err != nil {
		return nil, err
	}
	list, err := p.Schedules.List(tenant)
	if err != nil {
		return nil, err
	}
	out := map[string]alerts.Alert{}
	for _, e := range list {
		ended := act.scheduled[e.Name]
		if e.Paused || len(ended) < failuresInARow || slices.ContainsFunc(ended, func(s runs.Status) bool { return s != runs.Failed }) {
			continue
		}
		who := []string{}
		if author := authorOf(e.Schedule, e.About); author != "" {
			m := p.invitationReader(tenant, author)
			if m.Subject != "" && m.Can(auth.AlertsRead) && p.Seer(m).Ordinary().Agent(e.Agent) {
				who = []string{author}
			}
		}
		if len(who) == 0 {
			admins, ok := p.admins(tenant)
			if !ok {
				continue
			}
			who = admins
		}
		out[workspaceAlertKey(causeScheduleFailing, e.Name)] = p.workspaceAlert(who, e.Agent, e.Context[runs.MetaProject],
			fmt.Sprintf("Schedule %s failed %d times in a row", e.Name, failuresInARow),
			fmt.Sprintf("Its last %d runs failed.", failuresInARow),
			"/schedules/"+url.PathEscape(e.Name), "A run of it ends without failing, or it is paused or deleted.")
	}
	return out, nil
}

// failingHousekeeping are the housekeeping jobs still assigned whose last
// failuresInARow runs failed, the latest of them in failingLife.
func (p *Platform) failingHousekeeping(tenant string) (map[string]alerts.Alert, error) {
	failing, err := p.failingJobs(tenant, failuresInARow)
	if err != nil {
		return nil, err
	}
	out := map[string]alerts.Alert{}
	if len(failing) == 0 {
		return out, nil
	}
	admins, ok := p.admins(tenant)
	if !ok {
		return out, nil
	}
	s, now := p.Settings(tenant), p.now()
	for job, at := range failing {
		// A job whose event is off is assigned to nobody, and its
		// failures are no one's to fix.
		assigned := true
		switch job {
		case HousekeepingMemory:
			assigned = !s.Event(EventTurnEnded).Off
		case HousekeepingSummaries:
			assigned = !s.Event(EventSummaryDue).Off
		case HousekeepingTriage:
			v := s.Event(EventAlertOpened)
			assigned = !v.Off && v.Agent != ""
		}
		if !assigned || now.Sub(at) > failingLife {
			continue
		}
		out[workspaceAlertKey(causeHousekeepingFailing, job)] = p.workspaceAlert(admins, p.cfg.EntryAgent, "",
			failingTitles[job],
			fmt.Sprintf("Its last %d runs failed.", failuresInARow),
			"/settings/events/"+eventOfJob(job), "It answers again.")
	}
	return out, nil
}

// heldForTheDay tells admins that the day's ceiling holds housekeeping:
// once for each time the ceiling holds the day, however many jobs it holds.
// The day's tally keeps why, and only the job whose write kept it raises the
// alert, so every process tells it once between them. When the tally cannot
// be read or kept, this process keeps the hold instead, tells it once, and
// writes the tally no more that day: the maintenance pass tries it again. A
// spend or token limit a place falls under is not told here: it is the
// place's own limit, and runs held by it raise its budget alerts.
func (p *Platform) heldForTheDay(tenant, why string, unread bool) {
	now := p.now()
	date := now.UTC().Format(time.DateOnly)
	mark := tenant + "/" + date
	if _, kept := p.maintenance.heldDays.Load(mark); kept {
		return
	}
	var err error
	if !unread {
		under := *p.Settings(tenant).Housekeeping
		first, created := false, false
		_, err = p.meter().days.Update(tenant, dayKey(now), func(v housekeepingDay, ok bool) (housekeepingDay, error) {
			first, created = false, !ok
			if v.Held != "" {
				return v, state.ErrUnchanged
			}
			first, v.Held, v.HeldUnder = true, why, &under
			return v, nil
		})
		if err == nil {
			if created {
				p.dropOldHousekeeping(tenant, now)
			}
			if first {
				p.tellHeld(tenant, date, why)
			}
			return
		}
	}
	// The first job here to find the tally out of reach tells it.
	if _, told := p.maintenance.heldDays.LoadOrStore(mark, why); told {
		return
	}
	p.forgetHeldDays(date)
	if err != nil {
		p.log.Warn("platform: a held housekeeping day could not be kept", "tenant", tenant, "error", err)
	}
	p.tellHeld(tenant, date, why)
}

// forgetHeldDays drops what this process kept of every day but today.
func (p *Platform) forgetHeldDays(today string) {
	p.maintenance.heldDays.Range(func(k, _ any) bool {
		if key, _ := k.(string); !strings.HasSuffix(key, "/"+today) {
			p.maintenance.heldDays.Delete(k)
		}
		return true
	})
}

// tellHeld raises the held day's alert for admins.
func (p *Platform) tellHeld(tenant, date, why string) {
	admins, ok := p.admins(tenant)
	if !ok {
		return
	}
	if err := p.raiseWorkspaceAlert(tenant, workspaceAlertKey(causeHousekeepingHeld, date), p.heldAlert(admins, why)); err != nil {
		p.log.Warn("platform: a held housekeeping day could not be told", "tenant", tenant, "error", err)
	}
}

// heldHousekeeping is today's alert while the day's tally is at the ceiling
// and a job was held, by the tally, else by what this process kept. A day
// no longer at the ceiling, because the tally reads again or the ceiling
// was changed, has none: its tally forgets the hold in the same versioned
// write, so a later hold that day tells it again. A day the tally held
// stays held under the ceiling it was held under, even when it falls below
// it: only a start given back (release) does that, and the next job takes
// the place again, so resolving then would tell the hold again and again.
// A hold this process kept is written to the tally once it can be.
func (p *Platform) heldHousekeeping(tenant string) (map[string]alerts.Alert, error) {
	now := p.now()
	date := now.UTC().Format(time.DateOnly)
	mark := tenant + "/" + date
	days := p.meter().days
	day, err := days.Lookup(tenant, dayKey(now))
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return nil, err
	}
	out := map[string]alerts.Alert{}
	ceiling := p.Settings(tenant).Housekeeping
	why := overCeiling(day.Value, ceiling)
	if why == "" && !heldUnder(day.Value, ceiling) {
		p.maintenance.heldDays.Delete(mark)
		if day.Value.Held == "" {
			return out, nil
		}
		_, err := days.Update(tenant, dayKey(now), func(v housekeepingDay, ok bool) (housekeepingDay, error) {
			if !ok || v.Held == "" || overCeiling(v, ceiling) != "" || heldUnder(v, ceiling) {
				return v, state.ErrUnchanged
			}
			v.Held, v.HeldUnder = "", nil
			return v, nil
		})
		return out, err
	}
	held := day.Value.Held
	if _, kept := p.maintenance.heldDays.Load(mark); kept && held == "" {
		held = why
		under := *ceiling
		_, err := days.Update(tenant, dayKey(now), func(v housekeepingDay, _ bool) (housekeepingDay, error) {
			if v.Held != "" {
				return v, state.ErrUnchanged
			}
			v.Held, v.HeldUnder = why, &under
			return v, nil
		})
		if err == nil {
			p.maintenance.heldDays.Delete(mark)
		}
	}
	if held == "" {
		return out, nil
	}
	admins, ok := p.admins(tenant)
	if !ok {
		return out, nil
	}
	out[workspaceAlertKey(causeHousekeepingHeld, date)] = p.heldAlert(admins, held)
	return out, nil
}

// heldUnder reports whether the day's tally held it under this very
// ceiling: it stays held until the ceiling changes (heldHousekeeping). A
// tally kept before the ceiling was written with the hold has none.
func heldUnder(day housekeepingDay, ceiling *Housekeeping) bool {
	return day.Held != "" && day.HeldUnder != nil && *day.HeldUnder == *ceiling
}

// heldAlert is what admins are told when the day's ceiling holds
// housekeeping: what stopped, and where the ceiling is raised.
func (p *Platform) heldAlert(admins []string, why string) alerts.Alert {
	return p.workspaceAlert(admins, p.cfg.EntryAgent, "",
		"Housekeeping is held for today",
		strings.ToUpper(why[:1])+why[1:]+". Until the UTC day ends or the limit is raised, sessions keep their first-message titles, no memory or conversation notes are written, "+
			"long histories keep only their extract, and Auto approvals wait for a person. "+
			"To raise the limit, set workspace.housekeeping (daily_runs, daily_spend_micros) in the spec file.",
		"/settings/workspace", "The UTC day ends, or the limit is raised.")
}

// githubClients are the workspace's GitHub clients that are on.
func (p *Platform) githubClients(tenant string) ([]clients.Client, error) {
	all, err := p.Clients.List(tenant)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c clients.Client) bool { return c.Surface != clients.GitHub || !c.Enabled }), nil
}

// pausedReviews are the GitHub clients where automatic review paused on a
// pull request in pausedLife and has not resumed, reading at most
// maxPullReviewsRead pull requests of each.
func (p *Platform) pausedReviews(tenant string) (map[string]alerts.Alert, error) {
	out := map[string]alerts.Alert{}
	if p.pullReviews == nil {
		return out, nil
	}
	list, err := p.githubClients(tenant)
	if err != nil {
		return nil, err
	}
	now := p.now()
	for _, c := range list {
		items, _, err := p.pullReviews.List(tenant, state.Query{Prefix: c.ID + "/", Limit: maxPullReviewsRead})
		if err != nil {
			return nil, err
		}
		paused, latest, at := 0, "", time.Time{}
		for _, it := range items {
			if !it.Value.Paused || it.Value.PausedAt.IsZero() || now.Sub(it.Value.PausedAt) > pausedLife {
				continue
			}
			paused++
			if it.Value.PausedAt.After(at) {
				latest, at = strings.TrimPrefix(it.Key, c.ID+"/"), it.Value.PausedAt
			}
		}
		if paused == 0 {
			continue
		}
		admins, ok := p.admins(tenant)
		if !ok {
			return out, nil
		}
		repo, _, _ := strings.Cut(latest, "#")
		action := "/settings/apps/github/" + url.PathEscape(c.ID) + "/repositories"
		if owner, name, ok := strings.Cut(repo, "/"); ok {
			action += "/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
		}
		out[workspaceAlertKey(causeReviewPaused, c.ID)] = p.workspaceAlert(admins, p.cfg.EntryAgent, "",
			fmt.Sprintf("Automatic review paused on %d pull %s", paused, plural(paused, "request", "requests")),
			fmt.Sprintf("It paused on %s after %d pushes. A mention of the app on the pull request resumes it.", latest, AutoReviewPushes),
			action, "Review resumes on every paused pull request, or a week passes.")
	}
	return out, nil
}

// missingReviewers are the GitHub clients where automatic review is on, for
// the client or for a repository's settings, while the agent that reviews
// there is a Store agent the workspace has not installed.
func (p *Platform) missingReviewers(ctx context.Context, tenant string) (map[string]alerts.Alert, error) {
	out := map[string]alerts.Alert{}
	list, err := p.githubClients(tenant)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		c = p.withDefault(c)
		reviewers := []string{}
		if c.GitHub != nil && c.GitHub.AutoReview != nil {
			on := c.GitHub.AutoReview.Enabled != nil && *c.GitHub.AutoReview.Enabled
			for _, repoOn := range c.GitHub.AutoReview.Repositories {
				on = on || repoOn
			}
			if on {
				reviewers = append(reviewers, c.DefaultAgent)
			}
		}
		if p.RepoSettings != nil {
			items, err := p.RepoSettings.List(tenant, c.ID)
			if err != nil {
				return nil, err
			}
			for _, it := range items {
				repoClient, review := inRepo(c, it.Settings)
				if review.On() {
					reviewers = append(reviewers, repoClient.DefaultAgent)
				}
			}
		}
		for _, agent := range slices.Compact(slices.Sorted(slices.Values(reviewers))) {
			why := p.NotInstalled(ctx, tenant, agent)
			if why == "" {
				continue
			}
			admins, ok := p.admins(tenant)
			if !ok {
				return out, nil
			}
			action := "/agent-store"
			if l, ok := p.storeMember(agent); ok {
				action += "/" + l.name
			}
			if agent == BuiltinCodeReviewer {
				// Nothing to install: the connection names an agent that is gone.
				action = "/settings/apps/github/" + url.PathEscape(c.ID) + "/repositories"
			}
			out[workspaceAlertKey(causeReviewMissing, c.ID)] = p.workspaceAlert(admins, p.cfg.EntryAgent, "",
				"Automatic review is on, but @"+agent+" is not installed",
				c.Name+" has nobody to review pull requests. "+why+".",
				action, "The agent that reviews is installed, or automatic review is off.")
			break
		}
	}
	return out, nil
}
