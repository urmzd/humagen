package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/feedback"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/threads"
)

const suggesting = "acme"

// maintenanceClock is the clock of a test that moves time.
type maintenanceClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *maintenanceClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *maintenanceClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// maintained is a workspace with agents to suggest about, on a clock the
// test moves, and the people the test names, each holding the role given.
type maintained struct {
	t     *testing.T
	p     *Platform
	clock *maintenanceClock
	runs  int
}

func maintainedWorkspace(t *testing.T, cfg Config, agents ...string) *maintained {
	t.Helper()
	clock := &maintenanceClock{at: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	cfg.Workspace, cfg.Now = t.TempDir(), clock.now
	cfg.PreinstallBuiltins = true
	cfg.TestBuiltinProvider, cfg.TestBuiltinModel = "offline", "offline"
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.WaitMaintenance()
		p.triaging.Wait()
		_ = p.Close()
	})
	if err := p.EnsureBuiltins(t.Context(), suggesting); err != nil {
		t.Fatal(err)
	}
	for _, name := range agents {
		if _, err := p.Agents.Create(t.Context(), suggesting, wire.AgentSpec{Name: name, Provider: "offline", Model: "offline", SystemPrompt: "Help with " + name + "."}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	return &maintained{t: t, p: p, clock: clock}
}

// person puts someone in the workspace's directory holding roles.
func (m *maintained) person(subject string, roles ...string) {
	m.t.Helper()
	if _, err := m.p.People.Seen(suggesting, people.Sighting{Subject: subject, Name: subject, Roles: roles, Source: people.SignIn}, m.clock.now()); err != nil {
		m.t.Fatal(err)
	}
}

// manage names an agent's manager in Agent controls.
func (m *maintained) manage(agent, manager string) {
	m.t.Helper()
	c, err := m.p.Operations.Control(suggesting, agent)
	if err != nil {
		m.t.Fatal(err)
	}
	if _, err := m.p.Operations.SetControl(suggesting, agent, operations.Control{Manager: manager}, c.Version, "test", m.clock.now()); err != nil {
		m.t.Fatal(err)
	}
}

// answer records a run of an agent: in a private conversation of owner's
// when owner is set, else in the open at the workspace's root.
func (m *maintained) answer(agent, owner string) runs.Run {
	m.t.Helper()
	m.runs++
	id := fmt.Sprintf("run-%s-%d", agent, m.runs)
	meta := map[string]string{}
	if owner != "" {
		th, err := m.p.Threads.Create(suggesting, threads.Thread{ID: fmt.Sprintf("th-%016x", m.runs), Channel: "general", Visibility: threads.Private, CreatedBy: owner}, m.clock.now())
		if err != nil {
			m.t.Fatal(err)
		}
		meta[runs.MetaThread] = th.ID
	}
	tag := wire.NewEvent(wire.Raise{ID: id, Origin: runs.OriginAPI, Tenant: suggesting, Agent: agent, Actor: event.Actor{ID: owner}, At: m.clock.now(), Context: meta, Text: "SECRET QUESTION"})
	if err := m.p.Runs.Record(id, tag, 1); err != nil {
		m.t.Fatal(err)
	}
	r, err := m.p.Runs.Get(suggesting, id)
	if err != nil {
		m.t.Fatal(err)
	}
	return r
}

// rate rates a run down with a reason, as the route does once the rating is
// saved, and waits for the pass it starts.
func (m *maintained) rate(r runs.Run, rater, reason string) evals.Candidate {
	m.t.Helper()
	rec := feedback.Record{Run: r.ID, Subject: rater, Rating: "down", Reason: reason, Comment: "SECRET COMMENT", UpdatedAt: m.clock.now()}
	if err := m.p.RecordFeedbackCandidate(suggesting, rec); err != nil {
		m.t.Fatal(err)
	}
	m.p.WaitMaintenance()
	for _, c := range mustRead(m.p.Evals.OpenCandidates(suggesting, r.Agent)) {
		if c.Run == r.ID && c.Reason == reason {
			return c
		}
	}
	m.t.Fatalf("no candidate for %s", r.ID)
	return evals.Candidate{}
}

// pass is the leader's pass over every workspace.
func (m *maintained) pass() {
	m.t.Helper()
	if err := m.p.MaintainWorkspace(m.t.Context()); err != nil {
		m.t.Fatal(err)
	}
}

// open are the workspace's open suggestions, by agent.
func (m *maintained) open() map[string]alerts.Alert {
	m.t.Helper()
	out := map[string]alerts.Alert{}
	for _, a := range mustRead(m.p.Alerts.Alerts(suggesting)) {
		if a.Kind == alerts.Suggestion && a.Open() {
			if _, twice := out[a.Agent]; twice {
				m.t.Fatalf("two open suggestions about %s", a.Agent)
			}
			out[a.Agent] = a
		}
	}
	return out
}

func mustRead[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A rating with a reason raises a Low suggestion with no session for the
// agent's manager, who may approve changes and sees the agent: counts only,
// the agent's shown name, and the page that does the job. Without such a
// manager it is for admins. A failed check adds to the count, and when the
// manager changes, so does whom it is for.
func TestARatingWithAReasonRaisesASuggestionForTheManager(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot", "scout")
	m.person("ana", "manager")
	m.person("oli", "operator")
	m.person("cy", "manager")
	m.manage("helper-bot", "ana")

	// A rating up, or down with no reason, raises nothing.
	first := m.answer("helper-bot", "")
	if err := m.p.RecordFeedbackCandidate(suggesting, feedback.Record{Run: first.ID, Subject: "rae", Rating: "up", UpdatedAt: m.clock.now()}); err != nil {
		t.Fatal(err)
	}
	if err := m.p.RecordFeedbackCandidate(suggesting, feedback.Record{Run: first.ID, Subject: "rae", Rating: "down", UpdatedAt: m.clock.now()}); err != nil {
		t.Fatal(err)
	}
	m.p.WaitMaintenance()
	if got := m.open(); len(got) != 0 {
		t.Fatalf("a rating with no reason raised %+v", got)
	}

	m.rate(first, "rae", "incomplete")
	a, ok := m.open()["helper-bot"]
	if !ok {
		t.Fatal("a rating with a reason raised no suggestion")
	}
	if a.Kind != alerts.Suggestion || a.Priority != alerts.Low || a.Severity != alerts.Warning || a.Session != "" || a.Rule != "suggestion/agent.flagged/helper-bot" ||
		!slices.Equal(a.Who, []string{"ana"}) || a.Title != "Helper Bot: 1 flagged answer" || a.Body != "Incomplete 1" || a.Action != "/agents/helper-bot/evals" || a.Agent != "helper-bot" {
		t.Fatalf("the suggestion = %+v", a)
	}

	// A failed check on the agent's current revision adds to the count.
	second := m.answer("helper-bot", "")
	result := evals.Online{Run: second.ID, Agent: "helper-bot", Version: 1, Passed: false, Verdicts: []evals.Verdict{{Check: "completed", Passed: true}, {Check: "tool_errors", Passed: false}}, At: m.clock.now()}
	if err := m.p.Evals.SaveOnline(suggesting, result); err != nil {
		t.Fatal(err)
	}
	_ = m.p.raiseOnlineHealth(second, result)
	m.p.WaitMaintenance()
	if a := m.open()["helper-bot"]; a.Title != "Helper Bot: 2 flagged answers" || a.Body != "Failed check 1, Incomplete 1" || !slices.Equal(a.Who, []string{"ana"}) {
		t.Fatalf("after a failed check the suggestion = %+v", a)
	}

	// With no manager, or one who may not approve changes, it is for admins.
	m.rate(m.answer("scout", ""), "rae", "wrong")
	if a := m.open()["scout"]; !slices.Equal(a.Who, []string{"role:admin"}) || a.Title != "Scout: 1 flagged answer" {
		t.Fatalf("a suggestion about an agent with no manager = %+v", a)
	}
	m.manage("scout", "oli")
	m.pass()
	if a := m.open()["scout"]; !slices.Equal(a.Who, []string{"role:admin"}) {
		t.Fatalf("a manager who may not approve changes got %+v", a)
	}

	// When the manager changes, the open suggestion follows them.
	m.manage("helper-bot", "cy")
	m.pass()
	got := m.open()["helper-bot"]
	if !slices.Equal(got.Who, []string{"cy"}) || got.ID != a.ID || got.Title != "Helper Bot: 2 flagged answers" {
		t.Fatalf("after the manager changed the suggestion = %+v", got)
	}
}

// A count holds only the runs its reader may read in their own right; one
// for admins holds none in a private conversation. Nothing a person or an
// agent wrote reaches it, and a suggestion whose reader may read nothing is
// not raised.
func TestASuggestionCountsOnlyWhatItsReaderMayRead(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot", "scout", "hermit")
	m.person("ana", "manager")
	m.person("bob", "operator")
	m.manage("helper-bot", "ana")

	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	m.rate(m.answer("helper-bot", "bob"), "bob", "incomplete")
	m.rate(m.answer("scout", ""), "rae", "wrong")
	m.rate(m.answer("scout", "bob"), "bob", "wrong")
	open := m.open()
	if a := open["helper-bot"]; a.Title != "Helper Bot: 1 flagged answer" || a.Body != "Wrong 1" {
		t.Fatalf("ana's count holds a run in bob's private conversation: %+v", a)
	}
	if a := open["scout"]; a.Title != "Scout: 1 flagged answer" || a.Body != "Wrong 1" || !slices.Equal(a.Who, []string{"role:admin"}) {
		t.Fatalf("admins' count holds a run in a private conversation: %+v", a)
	}
	for _, a := range open {
		for _, text := range []string{"SECRET", "bob", "rae"} {
			if strings.Contains(a.Title+a.Body+a.ResolveWhen, text) {
				t.Fatalf("a suggestion says %q: %+v", text, a)
			}
		}
	}
	// An agent's list_alerts answers whoever the answer reaches, so it never
	// names a suggestion.
	if report := mustRead(m.p.alertsReport(suggesting, "")); strings.Contains(report, "flagged") {
		t.Fatalf("list_alerts names a suggestion: %s", report)
	}
	// Only runs nobody else may read: no suggestion at all.
	m.rate(m.answer("hermit", "bob"), "bob", "wrong")
	if a, ok := m.open()["hermit"]; ok {
		t.Fatalf("a suggestion counting nothing its reader may read was raised: %+v", a)
	}
}

// Deciding the rated-down answers on Agent > Evals takes the cause away: the
// count falls with the first decision, and the last resolves the suggestion
// as the entry agent, which keeps no dismissal.
func TestASuggestionResolvesWhenItsCandidatesAreDecided(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	one := m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	two := m.rate(m.answer("helper-bot", ""), "rae", "incomplete")
	a := m.open()["helper-bot"]
	if a.Title != "Helper Bot: 2 flagged answers" {
		t.Fatalf("the suggestion = %+v", a)
	}
	ana := auth.Principal{Tenant: suggesting, Subject: "ana", Kind: auth.User, Roles: []auth.Role{auth.Manager}}
	if err := m.p.AcceptEvalCandidate(ana, one, evals.Suite{Name: "helper-bot-cases"}, false); err != nil {
		t.Fatal(err)
	}
	m.p.WaitMaintenance()
	if got := m.open()["helper-bot"]; got.ID != a.ID || got.Title != "Helper Bot: 1 flagged answer" || got.Body != "Incomplete 1" {
		t.Fatalf("after one decision the suggestion = %+v", got)
	}
	if err := m.p.DismissEvalCandidate(ana, two); err != nil {
		t.Fatal(err)
	}
	m.p.WaitMaintenance()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("a suggestion with no cause stays open: %+v", got)
	}
	done := mustRead(m.p.Alerts.Alert(suggesting, a.ID)).View(m.clock.now())
	if done.State != alerts.Resolved || done.ResolvedBy != BuiltinEntry {
		t.Fatalf("the done suggestion = %+v", done)
	}
	if _, dismissed, _ := m.p.Alerts.Dismissal(suggesting, a.Rule, m.clock.now()); dismissed {
		t.Fatal("a suggestion done by the pass kept a dismissal")
	}
	// A new cause raises a new one.
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	if got, ok := m.open()["helper-bot"]; !ok || got.ID == a.ID {
		t.Fatalf("a new cause after done = %+v, %v", got, ok)
	}
}

// A person's dismissal keeps the key quiet: a pass with no newer evidence
// raises nothing, and a rating newer than the dismissal raises it again.
func TestADismissedSuggestionReturnsOnlyOnNewerEvidence(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	a := m.open()["helper-bot"]
	m.clock.add(time.Hour)
	if _, err := m.p.ChangeSuggestion(suggesting, a, "ana", alerts.Resolved, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if d, ok, _ := m.p.Alerts.Dismissal(suggesting, a.Rule, m.clock.now()); !ok || d.By != "ana" {
		t.Fatalf("dismissing kept %+v, %v", d, ok)
	}
	m.clock.add(time.Hour)
	m.pass()
	// A failed check from before the dismissal is not newer evidence.
	old := m.answer("helper-bot", "")
	if err := m.p.Evals.SaveOnline(suggesting, evals.Online{Run: old.ID, Agent: "helper-bot", Version: 1, Verdicts: []evals.Verdict{{Check: "completed", Passed: true}, {Check: "word_budget", Passed: false}}, At: m.clock.now().Add(-90 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("a dismissed suggestion returned with no newer evidence: %+v", got)
	}
	m.clock.add(time.Hour)
	m.rate(m.answer("helper-bot", ""), "rae", "incomplete")
	back, ok := m.open()["helper-bot"]
	if !ok || back.ID == a.ID || back.Title != "Helper Bot: 3 flagged answers" {
		t.Fatalf("a rating newer than the dismissal = %+v, %v", back, ok)
	}
}

// At most 3 open suggestions for each recipient, ranked by evidence and then
// age, and at most 20 in a workspace. Another waits until one closes.
func TestSuggestionsAreCapped(t *testing.T) {
	var agents []string
	for i := 1; i <= 4; i++ {
		agents = append(agents, fmt.Sprintf("ana-%d", i))
	}
	for mgr := 1; mgr <= 7; mgr++ {
		for i := 1; i <= 3; i++ {
			agents = append(agents, fmt.Sprintf("m%d-%d", mgr, i))
		}
	}
	m := maintainedWorkspace(t, Config{}, agents...)
	m.person("ana", "manager")
	for mgr := 1; mgr <= 7; mgr++ {
		m.person(fmt.Sprintf("m%d", mgr), "manager")
	}
	// ana-1's evidence is the oldest of all, and the least.
	for i := 1; i <= 4; i++ {
		agent := fmt.Sprintf("ana-%d", i)
		m.manage(agent, "ana")
		for range i {
			c := evals.Candidate{Run: m.answer(agent, "").ID, Agent: agent, Input: "q", Reason: "wrong", At: m.clock.now()}
			if err := m.p.Evals.SaveCandidate(suggesting, "rae", c); err != nil {
				t.Fatal(err)
			}
		}
		m.clock.add(time.Minute)
	}
	for mgr := 1; mgr <= 7; mgr++ {
		for i := 1; i <= 3; i++ {
			agent := fmt.Sprintf("m%d-%d", mgr, i)
			m.manage(agent, fmt.Sprintf("m%d", mgr))
			c := evals.Candidate{Run: m.answer(agent, "").ID, Agent: agent, Input: "q", Reason: "wrong", At: m.clock.now()}
			if err := m.p.Evals.SaveCandidate(suggesting, "rae", c); err != nil {
				t.Fatal(err)
			}
		}
		m.clock.add(time.Minute)
	}
	m.pass()
	open := m.open()
	if len(open) != maxOpenAll {
		t.Fatalf("%d open suggestions, want %d", len(open), maxOpenAll)
	}
	each := map[string][]string{}
	for agent, a := range open {
		each[recipientOf(a)] = append(each[recipientOf(a)], agent)
	}
	for who, list := range each {
		if len(list) > maxOpenEach {
			t.Fatalf("%s has %d open: %v", who, len(list), list)
		}
	}
	slices.Sort(each["ana"])
	if !slices.Equal(each["ana"], []string{"ana-2", "ana-3", "ana-4"}) {
		t.Fatalf("ana's open suggestions = %v, want the three with the most evidence", each["ana"])
	}
	// ana dismisses one: the one that waited takes its place.
	if _, err := m.p.ChangeSuggestion(suggesting, open["ana-4"], "ana", alerts.Resolved, time.Time{}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	open = m.open()
	if _, ok := open["ana-1"]; !ok || len(open) != maxOpenAll {
		t.Fatalf("after a dismissal, %d open and ana-1 open: %v", len(open), ok)
	}
	if _, ok := open["ana-4"]; ok {
		t.Fatal("the dismissed suggestion returned")
	}
}

// A suggestion open for 28 days expires: the pass resolves it and keeps its
// key quiet as for a dismissal, until newer evidence.
func TestASuggestionExpiresAfter28Days(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	a := m.open()["helper-bot"]
	m.clock.add(suggestionLife - time.Minute)
	m.pass()
	if _, ok := m.open()["helper-bot"]; !ok {
		t.Fatal("a suggestion expired before 28 days")
	}
	m.clock.add(time.Minute)
	m.pass()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("a suggestion open for 28 days stays open: %+v", got)
	}
	expired := mustRead(m.p.Alerts.Alert(suggesting, a.ID)).View(m.clock.now())
	if expired.State != alerts.Resolved || expired.ResolvedBy != BuiltinEntry {
		t.Fatalf("the expired suggestion = %+v", expired)
	}
	if d, ok, _ := m.p.Alerts.Dismissal(suggesting, a.Rule, m.clock.now()); !ok || d.By != BuiltinEntry {
		t.Fatalf("expiry kept %+v, %v", d, ok)
	}
	m.pass()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("an expired suggestion returned with no newer evidence: %+v", got)
	}
	m.clock.add(time.Hour)
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	if _, ok := m.open()["helper-bot"]; !ok {
		t.Fatal("newer evidence after expiry raised nothing")
	}
}

// workspace.suggestions turns a kind off: its open suggestions resolve and
// none is raised. A settings write that leaves the setting out keeps it, and
// a kind there is not is refused.
func TestTheSpecTurnsAKindOff(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	if s := m.p.Settings(suggesting).Suggestions; s == nil || !s.Enabled || s.Off == nil || len(s.Off) != 0 {
		t.Fatalf("a new workspace's suggestions = %+v", s)
	}
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	if _, ok := m.open()["helper-bot"]; !ok {
		t.Fatal("no suggestion while the kind is on")
	}
	set := func(s *Suggestions) error {
		next := m.p.Settings(suggesting)
		next.Suggestions = s
		return m.p.SetSettings(t.Context(), suggesting, next)
	}
	if err := set(&Suggestions{Enabled: true, Off: []string{spec.SuggestionFlagged}}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("a kind turned off keeps its suggestion open: %+v", got)
	}
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("a kind turned off raised %+v", got)
	}
	// A write that leaves the setting out keeps it.
	if err := set(nil); err != nil {
		t.Fatal(err)
	}
	if s := m.p.Settings(suggesting).Suggestions; !slices.Equal(s.Off, []string{spec.SuggestionFlagged}) {
		t.Fatalf("a write that left suggestions out changed them to %+v", s)
	}
	if err := set(&Suggestions{Enabled: true, Off: []string{"agent.bored"}}); !errors.Is(err, ErrSettings) {
		t.Fatalf("a kind there is not = %v, want ErrSettings", err)
	}
	if err := set(&Suggestions{Enabled: false, Off: []string{}}); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if got, ok := m.open()["helper-bot"]; ok {
		t.Fatalf("suggestions turned off raised %+v", got)
	}
	// On again, the cause still there raises it: turning a kind off is not a
	// dismissal.
	if err := set(DefaultSuggestions()); err != nil {
		t.Fatal(err)
	}
	m.pass()
	if _, ok := m.open()["helper-bot"]; !ok {
		t.Fatal("turned on again, the suggestion was not raised")
	}
}

// Triage labels every alert as it opens but a suggestion, which names its
// cause and next step itself.
func TestTriageSkipsSuggestions(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	budget, _, err := m.p.Alerts.Raise(suggesting, "budget: test", alerts.Alert{Kind: alerts.Budget, Severity: alerts.Warning, Title: "Close to a limit", At: m.clock.now()})
	if err != nil {
		t.Fatal(err)
	}
	m.p.triaging.Wait()
	if a := mustRead(m.p.Alerts.Alert(suggesting, budget.ID)); a.Triage == nil {
		t.Fatal("an alert that is not a suggestion was not labelled")
	}
	if a := m.open()["helper-bot"]; a.Triage != nil {
		t.Fatalf("a suggestion was labelled: %+v", a.Triage)
	}
}

// The pass a rating starts runs apart from it: when it fails, the rating and
// its candidate stand, and the next pass raises what it would have.
func TestAFailedPassNeverFailsTheRating(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	broken := errors.New("maintenance is down")
	m.p.maintenance.broken.Store(&broken)
	r := m.answer("helper-bot", "")
	if err := m.p.RecordFeedbackCandidate(suggesting, feedback.Record{Run: r.ID, Subject: "rae", Rating: "down", Reason: "wrong", UpdatedAt: m.clock.now()}); err != nil {
		t.Fatalf("a failed pass failed the rating: %v", err)
	}
	m.p.WaitMaintenance()
	if len(mustRead(m.p.Evals.OpenCandidates(suggesting, "helper-bot"))) != 1 {
		t.Fatal("the rating's candidate was lost")
	}
	if got := m.open(); len(got) != 0 {
		t.Fatalf("a failed pass raised %+v", got)
	}
	if err := m.p.MaintainWorkspace(t.Context()); !errors.Is(err, broken) {
		t.Fatalf("a failed pass over the workspace = %v", err)
	}
	m.p.maintenance.broken.Store(nil)
	m.pass()
	if _, ok := m.open()["helper-bot"]; !ok {
		t.Fatal("the next pass did not raise the suggestion")
	}
}

// A policy with no admin role leaves role:admin with nobody in it: a
// suggestion that would be for admins is not raised.
func TestASuggestionForAdminsNeedsAnAdminRole(t *testing.T) {
	pol, err := auth.ParsePolicy("test", `
role viewer { allow read on * }
role manager extends viewer { allow write on agents, knowledge, alerts, evals, runs }
`)
	if err != nil {
		t.Fatal(err)
	}
	m := maintainedWorkspace(t, Config{Policy: pol}, "helper-bot", "scout")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	m.rate(m.answer("helper-bot", ""), "rae", "wrong")
	m.rate(m.answer("scout", ""), "rae", "wrong")
	open := m.open()
	if _, ok := open["scout"]; ok {
		t.Fatalf("a suggestion for an admin role the policy lacks was raised: %+v", open["scout"])
	}
	if a, ok := open["helper-bot"]; !ok || !slices.Equal(a.Who, []string{"ana"}) {
		t.Fatalf("the manager's suggestion = %+v, %v", a, ok)
	}
}

// Every kind the spec names has a suggester, and none other is raised.
func TestEveryKindOfSuggestionIsOneTheSpecNames(t *testing.T) {
	p := &Platform{}
	var kinds []string
	for _, k := range p.suggesters() {
		kinds = append(kinds, k.kind())
	}
	if !slices.Equal(kinds, spec.SuggestionKinds()) {
		t.Fatalf("suggesters %v, the spec names %v", kinds, spec.SuggestionKinds())
	}
}

// The store lists candidates by a hash of their run, so a dismissed
// suggestion returns on the newest rating even when more ratings wait than
// a pass counts and the newest one's key sorts after all of them.
func TestADismissedSuggestionReturnsOnTheNewestRatingPastTheCount(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	m.person("ana", "manager")
	m.manage("helper-bot", "ana")
	key := func(run string) string {
		h := sha256.Sum256([]byte(run + "\x00rae"))
		return hex.EncodeToString(h[:])
	}
	// More old ratings than a pass counts, every one keyed below "8".
	for saved := 0; saved <= maxFlaggedCandidates; {
		r := m.answer("helper-bot", "")
		if key(r.ID) >= "8" {
			continue
		}
		if err := m.p.Evals.SaveCandidate(suggesting, "rae", evals.Candidate{Run: r.ID, Agent: "helper-bot", Input: "q", Reason: "wrong", At: m.clock.now()}); err != nil {
			t.Fatal(err)
		}
		saved++
	}
	m.pass()
	a, ok := m.open()["helper-bot"]
	if !ok {
		t.Fatal("no suggestion for the old ratings")
	}
	m.clock.add(time.Hour)
	if _, err := m.p.ChangeSuggestion(suggesting, a, "ana", alerts.Resolved, time.Time{}); err != nil {
		t.Fatal(err)
	}
	m.clock.add(time.Hour)
	// The newest rating is keyed above every old one.
	r := m.answer("helper-bot", "")
	for key(r.ID) < "8" {
		r = m.answer("helper-bot", "")
	}
	m.rate(r, "rae", "incomplete")
	if back, ok := m.open()["helper-bot"]; !ok || back.ID == a.ID {
		t.Fatalf("the newest rating past the count did not bring the suggestion back: %+v, %v", back, ok)
	}
}

// countingKind counts the passes that look for a target.
type countingKind struct{ finds *atomic.Int32 }

func (countingKind) kind() string { return spec.SuggestionFlagged }
func (countingKind) targets(context.Context, string) ([]string, error) {
	return nil, nil
}
func (k countingKind) find(context.Context, string, string) (suggestion, bool, error) {
	k.finds.Add(1)
	return suggestion{}, false, nil
}
func (countingKind) returns(suggestion, alerts.Dismissal) bool { return false }

// A burst of writes about one target while a pass holds the workspace costs
// one more pass, not one each: the pass waiting has read nothing yet.
func TestABurstOfWritesWaitsAsOnePass(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "helper-bot")
	var finds atomic.Int32
	k := countingKind{&finds}
	lock := m.p.maintenance.locks.of(suggesting, "")
	lock.Lock()
	for range 500 {
		m.p.maintainSoon(suggesting, k, "helper-bot")
	}
	m.p.maintainSoon(suggesting, k, "other-bot")
	lock.Unlock()
	m.p.WaitMaintenance()
	if got := finds.Load(); got != 2 {
		t.Fatalf("500 writes about one agent and one about another ran %d passes, want 2", got)
	}
	// A write after the burst is looked at again.
	m.p.maintainSoon(suggesting, k, "helper-bot")
	m.p.WaitMaintenance()
	if got := finds.Load(); got != 3 {
		t.Fatalf("a later write ran %d passes in all, want 3", got)
	}
}

// Three dismissals of one kind by one person in 90 days mute the kind for
// them: no suggestion of it is raised for them, and one open is closed.
// Turning it on again lets it return, and only dismissals after that count
// toward muting it again. Another person's dismissals count for them alone.
func TestThreeDismissalsOfAKindMuteItForThatPerson(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "a-bot", "b-bot", "c-bot", "d-bot")
	m.person("ana", "manager")
	for _, agent := range []string{"a-bot", "b-bot", "c-bot", "d-bot"} {
		m.manage(agent, "ana")
	}
	dismiss := func(agent string) {
		t.Helper()
		a, ok := m.open()[agent]
		if !ok {
			t.Fatalf("no suggestion about %s to dismiss", agent)
		}
		if _, err := m.p.ChangeSuggestion(suggesting, a, "ana", alerts.Resolved, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	muted := func() []string { return mustRead(m.p.Prefs.Get(suggesting, "ana")).MutedSuggestions }
	for _, agent := range []string{"a-bot", "b-bot"} {
		m.rate(m.answer(agent, ""), "rae", "wrong")
		dismiss(agent)
	}
	if got := muted(); len(got) != 0 {
		t.Fatalf("muted after two dismissals: %v", got)
	}
	m.rate(m.answer("d-bot", ""), "rae", "wrong")
	m.rate(m.answer("c-bot", ""), "rae", "wrong")
	dismiss("c-bot")
	if got := muted(); !slices.Equal(got, []string{spec.SuggestionFlagged}) {
		t.Fatalf("after three dismissals muted = %v", got)
	}
	// The open one about d-bot is closed, and nothing new is raised.
	m.pass()
	if got := m.open(); len(got) != 0 {
		t.Fatalf("a muted kind stays open: %+v", got)
	}
	// Turned on again, it returns; one more dismissal does not mute it.
	if _, err := m.p.Prefs.SetMutedSuggestions(suggesting, "ana", nil, m.clock.now()); err != nil {
		t.Fatal(err)
	}
	m.clock.add(time.Minute)
	m.pass()
	if _, ok := m.open()["d-bot"]; !ok {
		t.Fatal("turned on again, the kind did not return")
	}
	dismiss("d-bot")
	if got := muted(); len(got) != 0 {
		t.Fatalf("dismissals from before it was turned on muted it again: %v", got)
	}
}

// A triage an agent wrote that a person says is not right waits in that
// agent's Evals review as a rated-down answer, and its manager hears of it.
func TestATriageMarkedNotRightIsFeedbackForItsAgent(t *testing.T) {
	m := maintainedWorkspace(t, Config{}, "triager")
	m.person("ana", "manager")
	m.manage("triager", "ana")
	run := m.answer("triager", "")
	a, _, err := m.p.Alerts.Raise(suggesting, "rule/any", alerts.Alert{Kind: alerts.RunFailed, Priority: alerts.Normal, Severity: alerts.Warning, State: alerts.OpenState, Title: "lead failed", At: m.clock.now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.p.Alerts.UpdateTriage(suggesting, a.ID, func(*alerts.Triage) (alerts.Triage, bool) {
		return alerts.Triage{Source: alerts.TriageAgent, Agent: "triager", Run: run.ID, Cause: "Why.", Severity: alerts.SuggestCritical, NextStep: "Look.", At: m.clock.now()}, true
	}); err != nil {
		t.Fatal(err)
	}
	got, err := m.p.JudgeTriage(suggesting, a.ID, "ana", alerts.TriageWrong)
	if err != nil || got.Triage.Verdict != alerts.TriageWrong {
		t.Fatalf("not right = %+v, %v", got, err)
	}
	m.p.WaitMaintenance()
	candidates := mustRead(m.p.Evals.OpenCandidates(suggesting, "triager"))
	if len(candidates) != 1 || candidates[0].Run != run.ID || candidates[0].Reason != "wrong" {
		t.Fatalf("the triager's review = %+v", candidates)
	}
	if s, ok := m.open()["triager"]; !ok || !slices.Equal(s.Who, []string{"ana"}) {
		t.Fatalf("the triager's manager was not told: %+v, %v", s, ok)
	}
}
