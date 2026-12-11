package platform

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	saigetypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/usage"
)

// pricedNamer is a model that names a session and reports what it used, on
// a rate card of $1 a million tokens in and $5 out.
type pricedNamer struct{}

func (pricedNamer) Stream(context.Context, saigetypes.Request) (<-chan saigetypes.Delta, error) {
	ch := make(chan saigetypes.Delta, 3)
	ch <- saigetypes.PartDelta{Text: "Harbour sentences"}
	ch <- saigetypes.UsageDelta{PromptTokens: 1000, CompletionTokens: 10}
	close(ch)
	return ch, nil
}

func (pricedNamer) Capabilities() saigetypes.ModelCapabilities {
	return saigetypes.ModelCapabilities{Pricing: saigetypes.Pricing{Currency: "USD", InputPerMTok: 1, OutputPerMTok: 5}}
}

// meteredPlatform is a platform on a clock the test reads.
func meteredPlatform(t *testing.T) (*Platform, *maintenanceClock) {
	t.Helper()
	clock := &maintenanceClock{at: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}
	p, err := New(Config{Workspace: t.TempDir(), Now: clock.now, Limits: call.Limits{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, clock
}

// A session's naming is metered: each model call is counted in the usage
// ledger toward the workspace and the session's agent, priced on the
// provider's rate card, and the naming is one run of the naming job.
func TestSessionNamingIsMeteredAsAHousekeepingJob(t *testing.T) {
	p, clock := meteredPlatform(t)
	var spent int64
	titler := modelTitler{
		models: []titleModel{{build: func(native.Spec) (saigetypes.Provider, error) { return pricedNamer{}, nil }, spec: native.Spec{Name: "lead", Provider: KindAnthropic, Model: "claude-haiku-5-5"}}},
		meter: func(prov saigetypes.Provider, _ string, u saigetypes.UsageDelta) {
			spent += p.meterModelCall("acme", "", "lead", HousekeepingNaming, prov, u).Micros
		},
	}
	title, err := titler.Title(t.Context(), TitleInput{Message: "Write four sentences about the harbour"})
	if err != nil || title != "Harbour sentences" {
		t.Fatalf("title = %q, %v", title, err)
	}
	// 1,000 tokens in at $1 a million and 10 out at $5: 1,050 micro-USD.
	if spent != 1050 {
		t.Fatalf("naming spent %d micro-USD, want 1050", spent)
	}
	day := clock.now().Truncate(24 * time.Hour)
	for _, scope := range []policy.Scope{{Kind: policy.Tenant}, {Kind: policy.Agent, Name: "lead"}} {
		u, err := p.Usage.Usage("acme", scope, day)
		if err != nil || u.Spend != 1050 || u.ModelCalls != 1 || u.Tokens != 1010 {
			t.Fatalf("%s's usage = %+v, %v", scope, u, err)
		}
	}
	if err := p.countHousekeeping("acme", HousekeepingNaming, "", spent, false, false); err != nil {
		t.Fatal(err)
	}
	got, err := p.HousekeepingUsage("acme")
	if err != nil {
		t.Fatal(err)
	}
	if got.TodayRuns != 1 || got.TodaySpendMicros != 1050 || got.DailyRuns != 2000 || got.DailySpendMicros != 5_000_000 || len(got.Jobs) != 5 {
		t.Fatalf("housekeeping usage = %+v", got)
	}
	if j := got.Jobs[0]; j.Job != HousekeepingNaming || j.Runs != 1 || j.SpendMicros != 1050 || !j.Capped {
		t.Fatalf("the naming line = %+v", j)
	}
	if j := got.Jobs[4]; j.Job != HousekeepingTriage || j.Capped {
		t.Fatalf("the triage line = %+v", j)
	}
}

// The day's ceiling holds every capped job once it is reached, by runs or
// by spend, and triage is never held by it. A new UTC day starts afresh,
// and the week keeps the days before it.
func TestHousekeepingIsHeldAtItsDailyCeiling(t *testing.T) {
	p, clock := meteredPlatform(t)
	if err := p.SetHousekeeping("acme", Housekeeping{DailyRuns: 2, DailySpendMicros: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetHousekeeping("acme", Housekeeping{DailyRuns: -1}); !errors.Is(err, ErrSettings) {
		t.Fatalf("a ceiling below zero = %v", err)
	}
	if why := p.housekeepingHeld("acme", "", "lead", HousekeepingMemory); why != "" {
		t.Fatalf("held before anything ran: %s", why)
	}
	for range 2 {
		if err := p.countHousekeeping("acme", HousekeepingMemory, "", 10, false, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, job := range []string{HousekeepingNaming, HousekeepingMemory, HousekeepingSummaries, HousekeepingApproval} {
		if why := p.housekeepingHeld("acme", "", "lead", job); why == "" {
			t.Fatalf("%s is not held at 2 runs", job)
		}
	}
	if why := p.housekeepingHeld("acme", "", "lead", HousekeepingTriage); why != "" {
		t.Fatalf("triage is held by the ceiling: %s", why)
	}
	// Tomorrow starts afresh, but spend counts as runs do.
	clock.add(24 * time.Hour)
	if why := p.housekeepingHeld("acme", "", "lead", HousekeepingMemory); why != "" {
		t.Fatalf("held on a new day: %s", why)
	}
	if err := p.countHousekeeping("acme", HousekeepingApproval, "", 1000, false, false); err != nil {
		t.Fatal(err)
	}
	if why := p.housekeepingHeld("acme", "", "lead", HousekeepingNaming); why == "" {
		t.Fatal("naming is not held at the day's spend")
	}
	got, err := p.HousekeepingUsage("acme")
	if err != nil {
		t.Fatal(err)
	}
	if got.TodayRuns != 1 || got.TodaySpendMicros != 1000 || got.Jobs[1].Runs != 2 || got.Jobs[3].Runs != 1 {
		t.Fatalf("the week = %+v", got)
	}
	// A settings write leaves the ceiling as the file set it.
	s := p.Settings("acme")
	s.Housekeeping = &Housekeeping{DailyRuns: 9999, DailySpendMicros: 9999}
	if err := p.SetSettings(t.Context(), "acme", s); err != nil {
		t.Fatal(err)
	}
	if h := p.Settings("acme").Housekeeping; *h != (Housekeeping{DailyRuns: 2, DailySpendMicros: 1000}) {
		t.Fatalf("a settings write changed the ceiling: %+v", h)
	}
}

// A spend limit the place falls under holds housekeeping before the daily
// ceiling does.
func TestASpendLimitHoldsHousekeeping(t *testing.T) {
	p, clock := meteredPlatform(t)
	if _, err := p.Policies.Put("acme", policy.Policy{Scope: policy.Scope{Kind: policy.Tenant}, Period: policy.Day, SpendLimit: 100, Action: policy.Block}, "ada", clock.now()); err != nil {
		t.Fatal(err)
	}
	if why := p.housekeepingHeld("acme", "", "lead", HousekeepingMemory); why != "" {
		t.Fatalf("held under the limit: %s", why)
	}
	if _, _, err := p.Usage.Record(usage.Entry{Kind: usage.Spent, Key: "call-1", Tenant: "acme", Agent: "lead", At: clock.now(), Spend: &usage.Spend{Micros: 101, ModelCalls: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, job := range []string{HousekeepingNaming, HousekeepingMemory, HousekeepingTriage} {
		if why := p.housekeepingHeld("acme", "", "lead", job); why == "" {
			t.Fatalf("%s is not held past the workspace's spend limit", job)
		}
	}
	// A spend limit is the place's own and has its budget alerts: the held
	// day's workspace alert is only for the housekeeping ceiling.
	for _, a := range mustRead(p.Alerts.Alerts("acme")) {
		if workspaceCauseOf(a.Rule) == causeHousekeepingHeld {
			t.Fatalf("a spend limit's hold raised %+v", a)
		}
	}
}

// A job's failures in a row are kept until it answers again; a stopped run
// is neither.
func TestAHousekeepingJobsFailuresAreCountedInARow(t *testing.T) {
	p, _ := meteredPlatform(t)
	for _, failed := range []bool{true, true, true} {
		if err := p.countHousekeeping("acme", HousekeepingMemory, "", 0, failed, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.countHousekeeping("acme", HousekeepingMemory, "", 0, false, true); err != nil {
		t.Fatal(err)
	}
	failing, err := p.failingJobs("acme", 3)
	if err != nil || len(failing) != 1 || failing[HousekeepingMemory].IsZero() {
		t.Fatalf("failing = %v, %v", failing, err)
	}
	if err := p.countHousekeeping("acme", HousekeepingMemory, "", 0, false, false); err != nil {
		t.Fatal(err)
	}
	if failing, err := p.failingJobs("acme", 3); err != nil || len(failing) != 0 {
		t.Fatalf("failing after an answer = %v, %v", failing, err)
	}
}

// Runs that start together cannot all pass the day's ceiling: each start is
// kept in the same write that checks it, an ended run trades its start for
// a run, and a start given back frees its place.
func TestHousekeepingStartsTogetherStayUnderTheCeiling(t *testing.T) {
	p, _ := meteredPlatform(t)
	if err := p.SetHousekeeping("acme", Housekeeping{DailyRuns: 3, DailySpendMicros: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	var (
		mu       sync.Mutex
		let      int
		releases []func()
		wg       sync.WaitGroup
	)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if why, _, release := p.startHousekeeping("acme", "", "lead", HousekeepingMemory); why == "" {
				mu.Lock()
				let++
				releases = append(releases, release)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if let != 3 {
		t.Fatalf("%d of 20 starts were let through under a ceiling of 3", let)
	}
	// One ends and is counted, one never started: two places stay taken.
	if err := p.countHousekeeping("acme", HousekeepingMemory, "", 10, false, false); err != nil {
		t.Fatal(err)
	}
	releases[1]()
	if why, _, _ := p.startHousekeeping("acme", "", "lead", HousekeepingNaming); why != "" {
		t.Fatalf("a start given back did not free its place: %s", why)
	}
	if why, _, _ := p.startHousekeeping("acme", "", "lead", HousekeepingNaming); why == "" {
		t.Fatal("a fourth run started under a ceiling of 3")
	}
}

// A run that crosses UTC midnight gives its start back on the day it was
// kept on, so neither day holds a place for it once it has ended.
func TestARunAcrossMidnightGivesItsStartBackOnItsDay(t *testing.T) {
	p, clock := meteredPlatform(t)
	clock.add(9*time.Hour - time.Minute) // 23:59 UTC
	before := clock.now()
	why, day, _ := p.startHousekeeping("acme", "", "lead", HousekeepingMemory)
	if why != "" || day != "2026-12-09" {
		t.Fatalf("start = %q on %q", why, day)
	}
	clock.add(2 * time.Minute)
	if err := p.countHousekeeping("acme", HousekeepingMemory, day, 10, false, false); err != nil {
		t.Fatal(err)
	}
	started := mustRead(p.meter().days.Lookup("acme", dayKey(before))).Value.Jobs[HousekeepingMemory]
	ended := mustRead(p.meter().days.Lookup("acme", dayKey(clock.now()))).Value.Jobs[HousekeepingMemory]
	if started.Going != 0 || ended.Going != 0 || ended.Runs != 1 || ended.Micros != 10 {
		t.Fatalf("the day it started on = %+v, the day it ended on = %+v", started, ended)
	}
}
