package platform

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/connectors/cron"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// scheduledRun records one ended run a schedule raised.
func (m *maintained) scheduledRun(schedule, agent string, status runs.Status) {
	m.t.Helper()
	m.runs++
	id := fmt.Sprintf("cron-%s-%d", schedule, m.runs)
	tag := wire.NewEvent(wire.Raise{ID: id, Origin: "cron", Tenant: suggesting, Agent: agent, Actor: event.Actor{ID: "cron"}, At: m.clock.now(),
		Context: map[string]string{wire.MetaCronSchedule: schedule}, Text: "Report"})
	if err := m.p.Runs.Record(id, tag, 1); err != nil {
		m.t.Fatal(err)
	}
	if _, ok := m.p.Runs.End(suggesting, id, status, "", "it broke", m.clock.now()); !ok {
		m.t.Fatalf("run %s did not end", id)
	}
	m.clock.add(time.Minute)
}

// A schedule whose last 3 runs failed is told to whoever wrote it, in a
// Normal workspace alert in their alert session, and the alert resolves
// itself once a run of it ends without failing.
func TestASchedulesFailuresInARowAreToldToItsAuthor(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	sc := cron.Schedule{Name: "nightly", Expression: "0 2 * * *", Agent: "scout", Text: "Report", Tenant: suggesting, Context: map[string]string{"created_by": "00u-ana"}}
	if err := m.p.Schedules.Add(sc, About{}); err != nil {
		t.Fatal(err)
	}
	key := workspaceAlertKey(causeScheduleFailing, "nightly")
	for range 2 {
		m.scheduledRun("nightly", "scout", runs.Failed)
	}
	m.pass()
	if a, open := m.openWith(key); open {
		t.Fatalf("told after 2 failures: %+v", a)
	}
	m.scheduledRun("nightly", "scout", runs.Failed)
	m.pass()
	a, open := m.openWith(key)
	if !open || a.Kind != alerts.Workspace || a.Priority != alerts.Normal || !slices.Equal(a.Who, []string{"00u-ana"}) ||
		a.Title != "Schedule nightly failed 3 times in a row" || a.Action != "/schedules/nightly" || a.Agent != "scout" {
		t.Fatalf("the schedule's alert = %+v (open %v)", a, open)
	}
	m.pass()
	if again := mustRead(m.p.Alerts.Alerts(suggesting)); len(slices.DeleteFunc(again, func(x alerts.Alert) bool { return x.Rule != key })) != 1 {
		t.Fatalf("a second pass raised another: %+v", again)
	}
	m.scheduledRun("nightly", "scout", runs.Completed)
	m.pass()
	if _, open := m.openWith(key); open {
		t.Fatal("the alert stays open after a run that did not fail")
	}
}

// A housekeeping job whose last 3 runs failed is told to admins, and the
// alert resolves itself once the job answers again or nobody is assigned it.
// One an admin resolves while the cause stays returns after a day.
func TestAHousekeepingJobThatKeepsFailingIsToldToAdmins(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetSettings(t.Context(), suggesting, Settings{MemoryAgent: "scout"}); err != nil {
		t.Fatal(err)
	}
	for range failuresInARow {
		if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, true, false); err != nil {
			t.Fatal(err)
		}
	}
	key := workspaceAlertKey(causeHousekeepingFailing, HousekeepingMemory)
	m.pass()
	a, open := m.openWith(key)
	if !open || !slices.Equal(a.Who, []string{"role:admin"}) || a.Title != "Memory notes keep failing" || a.Action != "/settings/events/turn.ended" || a.Priority != alerts.Normal {
		t.Fatalf("the housekeeping alert = %+v (open %v)", a, open)
	}
	// It sits in the admins' alert session, where it counts in the badge.
	if a.Session == "" {
		t.Fatal("the alert has no session to count in the badge")
	}
	if _, err := m.p.AckAlert(suggesting, a.ID, "00u-ana"); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if _, open := m.openWith(key); open {
		t.Fatal("an alert an admin resolved returned at once")
	}
	m.clock.add(25 * time.Hour)
	m.pass()
	if _, open := m.openWith(key); !open {
		t.Fatal("an alert an admin resolved did not return after a day while its cause stayed")
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if _, open := m.openWith(key); open {
		t.Fatal("the alert stays open once the job answers")
	}
}

// Automatic review that paused in the last week, and automatic review on
// while the agent that reviews is not installed, are told to admins, and
// each alert resolves itself once its cause is gone.
func TestAutomaticReviewTroubleIsToldToAdmins(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	on := true
	gh := clients.Client{ID: "gh", Name: "Acme GitHub", Surface: clients.GitHub, Enabled: true, DefaultAgent: BuiltinCodeReviewer, Identity: clients.Identity{Owners: []string{"acme"}},
		GitHub: &clients.GitHubOptions{AutoReview: &clients.AutoReview{Enabled: &on}}}
	gh, err := m.p.Clients.Create(suggesting, gh, clients.DefaultCaps(), m.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.p.pullReviews.Put(suggesting, pullReviewKey("gh", "acme/app", 12), PullReview{Paused: true, PausedAt: m.clock.now(), Pushes: AutoReviewPushes}); err != nil {
		t.Fatal(err)
	}
	// One that paused before pauses were dated tells nobody.
	if err := m.p.pullReviews.Put(suggesting, pullReviewKey("gh", "acme/old", 3), PullReview{Paused: true}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	paused, open := m.openWith(workspaceAlertKey(causeReviewPaused, "gh"))
	if !open || !slices.Equal(paused.Who, []string{"role:admin"}) || paused.Title != "Automatic review paused on 1 pull request" ||
		paused.Action != "/settings/apps/github/gh/repositories/acme/app" {
		t.Fatalf("the paused review's alert = %+v (open %v)", paused, open)
	}
	missing, open := m.openWith(workspaceAlertKey(causeReviewMissing, "gh"))
	if !open || missing.Title != "Automatic review is on, but @code-reviewer is not installed" || missing.Action != "/settings/apps/github/gh/repositories" {
		t.Fatalf("the missing reviewer's alert = %+v (open %v)", missing, open)
	}
	if err := m.p.resumeAutoReview(gh, "acme/app", 12, "ana", 7); err != nil {
		t.Fatal(err)
	}
	ana := auth.Principal{Subject: "00u-ana", Tenant: suggesting, Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	if _, err := m.p.InstallPackage(t.Context(), ana, BuiltinPackage); err != nil {
		t.Fatal(err)
	}
	// The connection names an agent no pack adds now, so it is pointed at
	// the one that reviews.
	gh.DefaultAgent = BuiltinCoder
	if _, err := m.p.Clients.Update(suggesting, gh, m.clock.now()); err != nil {
		t.Fatal(err)
	}
	m.pass()
	for _, cause := range []string{causeReviewPaused, causeReviewMissing} {
		if a, open := m.openWith(workspaceAlertKey(cause, "gh")); open {
			t.Fatalf("%s stays open once its cause is gone: %+v", cause, a)
		}
	}
}

// heldOnce counts the alerts, open or not, a held day raised under key.
func (m *maintained) heldOnce(key string) int {
	m.t.Helper()
	n := 0
	for _, a := range mustRead(m.p.Alerts.Alerts(suggesting)) {
		if a.Rule == key {
			n++
		}
	}
	return n
}

// The day's housekeeping ceiling, once reached, is told to admins as the
// first job is held, once that UTC day however many jobs are held, and the
// alert resolves itself as the day ends. One an admin resolves does not
// return the same day.
func TestAHeldHousekeepingDayIsToldToAdminsOnce(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 2, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 10, false, false); err != nil {
			t.Fatal(err)
		}
	}
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	for _, job := range []string{HousekeepingApproval, HousekeepingNaming, HousekeepingMemory, HousekeepingSummaries, HousekeepingApproval} {
		if why := m.p.housekeepingHeld(suggesting, "", "scout", job); why == "" {
			t.Fatalf("%s is not held at the ceiling", job)
		}
	}
	a, open := m.openWith(key)
	if !open || a.Kind != alerts.Workspace || a.Priority != alerts.Normal || !slices.Equal(a.Who, []string{"role:admin"}) ||
		a.Title != "Housekeeping is held for today" || a.Action != "/settings/workspace" || a.Session == "" ||
		!strings.HasPrefix(a.Body, "The workspace's housekeeping has started its 2 runs for the day.") ||
		!strings.Contains(a.Body, "Auto approvals wait for a person") || !strings.Contains(a.Body, "workspace.housekeeping") {
		t.Fatalf("the held day's alert = %+v (open %v)", a, open)
	}
	m.pass()
	if n := m.heldOnce(key); n != 1 {
		t.Fatalf("the held day raised %d alerts, want 1", n)
	}
	// An admin resolves it: more held jobs and passes that day raise nothing.
	if _, err := m.p.AckAlert(suggesting, a.ID, "00u-ana"); err != nil {
		t.Fatal(err)
	}
	m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingMemory)
	m.pass()
	if n := m.heldOnce(key); n != 1 {
		t.Fatalf("a resolved held day raised again: %d alerts", n)
	}
	// The next day, spend holds it: a new alert, resolved as that day ends.
	m.clock.add(24 * time.Hour)
	if err := m.p.countHousekeeping(suggesting, HousekeepingApproval, "", 1_000_000, false, false); err != nil {
		t.Fatal(err)
	}
	m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingNaming)
	next := workspaceAlertKey(causeHousekeepingHeld, "2026-12-02")
	if a, open := m.openWith(next); !open || !strings.HasPrefix(a.Body, "The workspace's housekeeping has spent its $1.00 for the day.") {
		t.Fatalf("the second day's alert = %+v (open %v)", a, open)
	}
	m.clock.add(24 * time.Hour)
	m.pass()
	if _, open := m.openWith(next); open {
		t.Fatal("a held day's alert stays open after the day ended")
	}
}

// When the day's tally cannot keep that it was told, the process that held
// a job keeps it, so the alert is still raised once.
func TestAHeldDayIsToldOnceWhenItsTallyCannotKeepIt(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 1, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	fault := statetest.NewFaulty(state.NewMemory())
	meter := m.p.meter()
	days := mustRead(meter.days.Lookup(suggesting, dayKey(m.clock.now())))
	meter.days = state.NewTable[housekeepingDay](fault, "housekeeping-days")
	if err := meter.days.Put(suggesting, dayKey(m.clock.now()), days.Value); err != nil {
		t.Fatal(err)
	}
	fault.Fail(statetest.ErrInjected)
	for range 3 {
		if why := m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval); why == "" {
			t.Fatal("approval is not held at the ceiling")
		}
	}
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	m.pass()
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 1 {
		t.Fatalf("a held day whose tally cannot keep it raised %d alerts (open %v)", m.heldOnce(key), open)
	}
}

// pausedWrites holds the first write it lets through, once armed, until
// release is closed, and closes written when it has committed.
type pausedWrites struct {
	state.Store
	armed            atomic.Bool
	once             sync.Once
	written, release chan struct{}
}

func (s *pausedWrites) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	err := s.Store.Write(ctx, namespace, ops...)
	if err == nil && s.armed.Load() {
		s.once.Do(func() {
			close(s.written)
			<-s.release
		})
	}
	return err
}

// A job that lost the write of the day's tally to another tells nothing,
// and the job that won still tells it.
func TestTheJobThatKeepsTheHeldDayTellsIt(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 1, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	paused := &pausedWrites{Store: state.NewMemory(), written: make(chan struct{}), release: make(chan struct{})}
	meter := m.p.meter()
	day := mustRead(meter.days.Lookup(suggesting, dayKey(m.clock.now())))
	meter.days = state.NewTable[housekeepingDay](paused, "housekeeping-days")
	if err := meter.days.Put(suggesting, dayKey(m.clock.now()), day.Value); err != nil {
		t.Fatal(err)
	}
	paused.armed.Store(true)
	why := "the workspace's housekeeping has started its 1 runs for the day"
	won := make(chan struct{})
	go func() {
		defer close(won)
		m.p.heldForTheDay(suggesting, why, false)
	}()
	<-paused.written
	// It finds the day already held, after the winner wrote it and before
	// the winner told it.
	m.p.heldForTheDay(suggesting, why, false)
	close(paused.release)
	<-won
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 1 {
		t.Fatalf("the held day raised %d alerts (open %v), want 1 open", m.heldOnce(key), open)
	}
}

// Many jobs held at once raise the held day's alert once.
func TestJobsHeldAtOnceTellTheDayOnce(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 1, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if why := m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval); why == "" {
				t.Error("approval is not held at the ceiling")
			}
		})
	}
	wg.Wait()
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 1 {
		t.Fatalf("jobs held at once raised %d alerts (open %v), want 1 open", m.heldOnce(key), open)
	}
}

// brokenTally fails every Lookup while fail is set, and counts writes.
type brokenTally struct {
	*statetest.Faulty
	fail   atomic.Bool
	writes atomic.Int32
}

func (s *brokenTally) Lookup(ctx context.Context, namespace, tenant, key string) (state.Record, error) {
	if s.fail.Load() {
		return state.Record{}, statetest.ErrInjected
	}
	return s.Faulty.Lookup(ctx, namespace, tenant, key)
}

func (s *brokenTally) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	s.writes.Add(1)
	return s.Faulty.Write(ctx, namespace, ops...)
}

// overTally moves the day's tally onto a store the test breaks, as it is.
func (m *maintained) overTally() *brokenTally {
	m.t.Helper()
	st := &brokenTally{Faulty: statetest.NewFaulty(state.NewMemory())}
	meter := m.p.meter()
	day, err := meter.days.Lookup(suggesting, dayKey(m.clock.now()))
	meter.days = state.NewTable[housekeepingDay](st, "housekeeping-days")
	if err == nil {
		if err := meter.days.Put(suggesting, dayKey(m.clock.now()), day.Value); err != nil {
			m.t.Fatal(err)
		}
	}
	st.writes.Store(0)
	return st
}

// A tally that could not be read holds housekeeping and tells it, and the
// alert resolves once the tally reads again under the ceiling.
func TestAHeldDayResolvesOnceItsTallyReadsAgain(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	st := m.overTally()
	st.fail.Store(true)
	if why := m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval); why != "the day's housekeeping could not be read" {
		t.Fatalf("an unread tally held approval for %q", why)
	}
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	if _, open := m.openWith(key); !open {
		t.Fatal("an unread tally was not told")
	}
	st.fail.Store(false)
	if why := m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval); why != "" {
		t.Fatalf("a tally that reads again under the ceiling held approval for %q", why)
	}
	m.pass()
	if a, open := m.openWith(key); open {
		t.Fatalf("the alert stays open once the tally reads again: %+v", a)
	}
}

// Raising the ceiling mid-day resolves the held day's alert and lets the
// tally forget the hold, so a later hold that day is told again, once.
func TestRaisingTheCeilingResolvesTheHeldDay(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 1, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval)
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	// A run that ends while the day is held keeps the hold in the tally.
	if err := m.p.countHousekeeping(suggesting, HousekeepingTriage, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval)
	m.pass()
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 1 {
		t.Fatalf("the held day raised %d alerts (open %v), want 1 open", m.heldOnce(key), open)
	}
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 3, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if a, open := m.openWith(key); open {
		t.Fatalf("the alert stays open once the ceiling is raised: %+v", a)
	}
	if day := mustRead(m.p.meter().days.Lookup(suggesting, dayKey(m.clock.now()))); day.Value.Held != "" {
		t.Fatalf("the tally still holds the day: %+v", day.Value)
	}
	if why := m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval); why != "" {
		t.Fatalf("approval is held under the raised ceiling: %q", why)
	}
	// The day reaches the new ceiling: told again, once however many jobs.
	for range 2 {
		if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingNaming)
	}
	m.pass()
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 2 {
		t.Fatalf("a second hold raised %d alerts in all (open %v), want 2", m.heldOnce(key), open)
	}
}

// While the tally cannot be written, a held job neither writes it again nor
// says so again, this process keeps only today's holds, and the
// maintenance pass writes the hold once the tally takes it.
func TestAHeldDayIsNotWrittenAgainWhileItsTallyFails(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 1, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	m.p.maintenance.heldDays.Store(suggesting+"/2026-11-29", "old")
	m.p.maintenance.heldDays.Store("other/2026-11-30", "old")
	st := m.overTally()
	st.Fail(statetest.ErrInjected)
	for range 5 {
		m.p.housekeepingHeld(suggesting, "", "scout", HousekeepingApproval)
	}
	if n := st.writes.Load(); n != 1 {
		t.Fatalf("held jobs wrote the failing tally %d times, want 1", n)
	}
	var kept []string
	m.p.maintenance.heldDays.Range(func(k, _ any) bool {
		kept = append(kept, k.(string))
		return true
	})
	if !slices.Equal(kept, []string{suggesting + "/2026-12-01"}) {
		t.Fatalf("this process keeps the holds %v, want only today's", kept)
	}
	st.Fail(nil)
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	m.pass()
	if _, open := m.openWith(key); !open || m.heldOnce(key) != 1 {
		t.Fatalf("the held day raised %d alerts (open %v), want 1 open", m.heldOnce(key), open)
	}
	if day := mustRead(m.p.meter().days.Lookup(suggesting, dayKey(m.clock.now()))); day.Value.Held == "" {
		t.Fatal("the pass did not write the hold once the tally took it")
	}
	if _, ok := m.p.maintenance.heldDays.Load(suggesting + "/2026-12-01"); ok {
		t.Fatal("this process still keeps a hold the tally now keeps")
	}
}

// A start given back at the ceiling takes the day below it only until the
// next job takes the place again, so it does not resolve the held day's
// alert: the hold is told once, not once for each start given back.
func TestAStartGivenBackAtTheCeilingKeepsTheHeldDay(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "scout")
	m.person("00u-ana", "admin")
	if err := m.p.SetHousekeeping(suggesting, Housekeeping{DailyRuns: 2, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.countHousekeeping(suggesting, HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	key := workspaceAlertKey(causeHousekeepingHeld, "2026-12-01")
	for range 3 {
		why, _, release := m.p.startHousekeeping(suggesting, "", "scout", HousekeepingMemory)
		if why != "" {
			t.Fatalf("the second place was not let through: %q", why)
		}
		if why, _, _ := m.p.startHousekeeping(suggesting, "", "scout", HousekeepingApproval); why == "" {
			t.Fatal("a third run started under a ceiling of 2")
		}
		// The run that took the place never started.
		release()
		m.pass()
		if _, open := m.openWith(key); !open {
			t.Fatal("a start given back at the ceiling resolved the held day")
		}
	}
	if n := m.heldOnce(key); n != 1 {
		t.Fatalf("the held day raised %d alerts, want 1", n)
	}
}
