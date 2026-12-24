package alerts

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/runs"
)

func TestTheRulesLabelARunFailureByItsError(t *testing.T) {
	cases := []struct {
		err, cause string
	}{
		{"context deadline exceeded", "time limit"},
		{"openai: 429 Too Many Requests", "rate limit"},
		{"anthropic: 401 invalid x-api-key", "credential"},
		{"402: the workspace spend limit is reached", "spend limit"},
		{"durable: orchestration.turn.agent.v2 (orchestration): max iterations reached", "ran out of steps"},
		{"tool github_read_file failed: not found", "tool"},
		{"boom", "boom"},
		// A nested error's cause is its last line, not the runtime's wrapping.
		{"durable: runtime: run r1: " + strings.Repeat("native: ", 60) + "\nprovider openai (status 400): prompt is too long", "lead failed: provider openai (status 400): prompt is too long"},
		// Digits inside an id are not a status code.
		{"durable: orchestration.turn r-4021a9: the model stopped", "the model stopped"},
	}
	for _, c := range cases {
		// By a rule, and from the message about a run no rule spoke for.
		for _, k := range []Kind{RunFailed, "failure"} {
			a := Alert{ID: "al-1", Kind: k, Severity: Warning, Agent: "lead", Title: "lead failed", At: t0}
			got := Suggest(a, c.err, nil, nil)
			if got.Source != TriageRules || got.Pending || !strings.Contains(strings.ToLower(got.Cause), c.cause) {
				t.Fatalf("%s %q: cause = %q, want it to name %q (%+v)", k, c.err, got.Cause, c.cause, got)
			}
			if got.NextStep == "" || got.Severity != SuggestWarning || !got.At.Equal(t0) {
				t.Fatalf("%s %q: triage = %+v", k, c.err, got)
			}
		}
	}
}

func TestTheRulesLabelEveryKind(t *testing.T) {
	for _, k := range []Kind{RunFailed, FailureRate, SlowRun, EvalBelow, Spend, Budget, Kind("session"), Kind("health"), Kind("approval"), Kind("clarification"), Kind("connection"), Kind("eval")} {
		got := Suggest(Alert{ID: "al-1", Kind: k, Severity: Warning, Title: "something", Body: "Details here.", At: t0}, "", nil, nil)
		if got.Cause == "" || got.NextStep == "" || got.validate() != nil {
			t.Fatalf("%s: triage = %+v (%v)", k, got, got.validate())
		}
	}
}

func TestTheRulesSuggestASeverityFromThePriorityAndRepeats(t *testing.T) {
	a := Alert{ID: "al-9", Rule: "fail", Kind: RunFailed, Severity: Warning, Agent: "lead", Title: "lead failed", At: t0}
	if got := Suggest(a, "", nil, nil).Severity; got != SuggestWarning {
		t.Fatalf("a lone warning = %s", got)
	}
	if got := Suggest(Alert{Kind: RunFailed, Severity: Critical, At: t0}, "", nil, nil).Severity; got != SuggestCritical {
		t.Fatalf("a critical alert = %s", got)
	}
	if got := Suggest(Alert{Kind: Kind("session"), Priority: Low, At: t0}, "", nil, nil).Severity; got != SuggestInfo {
		t.Fatalf("a low priority alert = %s", got)
	}
	var history []Alert
	for i, ago := range []time.Duration{time.Hour, 2 * time.Hour, 3 * time.Hour} {
		history = append(history, Alert{ID: "al-" + string(rune('1'+i)), Rule: "fail", Kind: RunFailed, Agent: "lead", Title: "lead failed", At: t0.Add(-ago)})
	}
	got := Suggest(a, "", history, nil)
	if got.Severity != SuggestCritical || len(got.Related) != 3 || !strings.Contains(got.Cause, "3") {
		t.Fatalf("a warning that repeats = %+v", got)
	}
	// Repeats count only alerts the alert's own readers read: the others
	// stay related, for whoever may read them, but say nothing here.
	unseen := Suggest(a, "", history, func(b Alert) bool { return b.ID == history[0].ID })
	if unseen.Severity != SuggestWarning || strings.Contains(unseen.Cause, "times") || len(unseen.Related) != 3 {
		t.Fatalf("a warning repeated where its readers cannot see = %+v", unseen)
	}
}

func TestRelatedAlertsAreRecentSimilarAndBounded(t *testing.T) {
	a := Alert{ID: "al-50", Rule: "fail", Kind: RunFailed, Agent: "lead", Project: "Field", RunID: "r-9", At: t0}
	var all []Alert
	for i := range 9 {
		all = append(all, Alert{ID: "al-" + strconv.Itoa(i+1), Rule: "fail", Kind: RunFailed, Agent: "lead", Title: "lead failed", At: t0.Add(-time.Duration(i+1) * time.Minute)})
	}
	all = append(all,
		a, // itself
		Alert{ID: "al-30", Rule: "other", Kind: SlowRun, Agent: "helper", Title: "unrelated", At: t0.Add(-time.Minute)},
		Alert{ID: "al-31", Rule: "fail", Kind: RunFailed, Agent: "lead", Title: "too old", At: t0.Add(-8 * 24 * time.Hour)},
		Alert{ID: "al-32", Rule: "fail", Kind: RunFailed, Agent: "lead", Title: "later", At: t0.Add(time.Minute)},
		Alert{ID: "al-33", Rule: "budget: x", Kind: Budget, RunID: "r-9", Title: "same run", At: t0.Add(-30 * time.Second)},
	)
	got := Related(a, all)
	if len(got) != MaxRelated {
		t.Fatalf("related = %+v, want %d", got, MaxRelated)
	}
	if got[0].ID != "al-33" || got[1].ID != "al-1" {
		t.Fatalf("related are newest first: %+v", got)
	}
	for _, r := range got {
		if r.ID == a.ID || r.ID == "al-30" || r.ID == "al-31" || r.ID == "al-32" {
			t.Fatalf("related holds %s: %+v", r.ID, got)
		}
	}
}

func TestATriageIsASuggestionThatChangesNothingElse(t *testing.T) {
	e := NewEngine()
	_ = e.AddRule("acme", Rule{Name: "any", Kind: RunFailed, Severity: Critical})
	a := must(e.Evaluate(ended("lead", runs.Failed, time.Second), nil))[0]
	before := must(e.Alert("acme", a.ID))
	got, err := e.UpdateTriage("acme", a.ID, func(cur *Triage) (Triage, bool) {
		return Suggest(before, "boom", nil, nil), true
	})
	if err != nil || got.Triage == nil || got.Triage.Source != TriageRules {
		t.Fatalf("update = %+v, %v", got, err)
	}
	after := must(e.Alert("acme", a.ID))
	after.Triage = nil
	if after.State != before.State || after.AckedBy != "" || after.ResolvedBy != "" || after.Severity != before.Severity || after.Priority != before.Priority || !after.Open() {
		t.Fatalf("a triage changed the alert: before %+v, after %+v", before, after)
	}
}

func TestATriageIsBounded(t *testing.T) {
	e := NewEngine()
	_ = e.AddRule("acme", Rule{Name: "any", Kind: RunFailed, Severity: Critical})
	a := must(e.Evaluate(ended("lead", runs.Failed, time.Second), nil))[0]
	for name, bad := range map[string]Triage{
		"a long cause":     {Source: TriageAgent, Agent: "triager", Cause: strings.Repeat("x", MaxTriageText+1), Severity: SuggestWarning, NextStep: "Look.", At: t0},
		"no next step":     {Source: TriageAgent, Agent: "triager", Cause: "Why.", Severity: SuggestWarning, At: t0},
		"a severity":       {Source: TriageAgent, Agent: "triager", Cause: "Why.", Severity: "page-everyone", NextStep: "Look.", At: t0},
		"no source":        {Cause: "Why.", Severity: SuggestWarning, NextStep: "Look.", At: t0},
		"an agent unnamed": {Source: TriageAgent, Cause: "Why.", Severity: SuggestWarning, NextStep: "Look.", At: t0},
		"many related":     {Source: TriageRules, Cause: "Why.", Severity: SuggestWarning, NextStep: "Look.", At: t0, Related: make([]TriageRef, MaxRelated+1)},
		"no time":          {Source: TriageRules, Cause: "Why.", Severity: SuggestWarning, NextStep: "Look."},
	} {
		if _, err := e.UpdateTriage("acme", a.ID, func(*Triage) (Triage, bool) { return bad, true }); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v, want invalid", name, err)
		}
	}
	if _, err := e.UpdateTriage("acme", "al-404", func(*Triage) (Triage, bool) { return Triage{}, true }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing alert: %v", err)
	}
	if _, err := e.UpdateTriage("globex", a.ID, func(*Triage) (Triage, bool) { return Triage{}, true }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another tenant's alert: %v", err)
	}
}

func TestAnUnchangedTriageWritesNothing(t *testing.T) {
	e := NewEngine()
	_ = e.AddRule("acme", Rule{Name: "any", Kind: RunFailed, Severity: Critical})
	a := must(e.Evaluate(ended("lead", runs.Failed, time.Second), nil))[0]
	got, err := e.UpdateTriage("acme", a.ID, func(cur *Triage) (Triage, bool) { return Triage{}, false })
	if err != nil || got.Triage != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestEveryRaisedAlertIsHandedToTheWatcherAfterItIsKept(t *testing.T) {
	e := NewEngine()
	var mu sync.Mutex
	var seen []string
	e.OnRaise(func(tenant string, a Alert) {
		// The alert is kept by the time the watcher hears of it.
		if _, err := e.Alert(tenant, a.ID); err != nil {
			t.Errorf("the watcher heard of %s before it was kept: %v", a.ID, err)
		}
		mu.Lock()
		seen = append(seen, tenant+"/"+a.ID)
		mu.Unlock()
	})
	_ = e.AddRule("acme", Rule{Name: "any", Kind: RunFailed, Severity: Critical})
	run := ended("lead", runs.Failed, time.Second)
	first := must(e.EvaluateOnce(run, nil))
	// A retry of the same completion raises nothing new.
	_ = must(e.EvaluateOnce(run, nil))
	raised, ok, err := e.Raise("acme", "budget: workspace", Alert{Kind: Budget, Severity: Warning, Title: "Close to a limit", At: t0})
	if err != nil || !ok {
		t.Fatal(err)
	}
	// One open alert per key: a second raise is quiet, and so is the watcher.
	if _, ok, _ := e.Raise("acme", "budget: workspace", Alert{Kind: Budget, Severity: Warning, Title: "Close to a limit", At: t0}); ok {
		t.Fatal("raised twice")
	}
	session, err := e.CreateSession("acme", Alert{Session: "s_1", Title: "Answer me", Priority: Normal, At: t0})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := e.ProjectSession("acme", "health:r-1", Alert{Session: "s_1", Title: "Checks failed", Kind: Kind("health"), At: t0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.ProjectSession("acme", "health:r-1", Alert{Session: "s_1", Title: "Checks failed", Kind: Kind("health"), At: t0}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"acme/" + first[0].ID, "acme/" + raised.ID, "acme/" + session.ID, "acme/" + projected.ID}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Fatalf("watcher heard %v, want %v", seen, want)
	}
}

// Use This Priority sets the alert's priority to the triage's and records
// who said so; Not Right records it and changes nothing else. A triage still
// waiting on its agent, or none, cannot be judged.
func TestAPersonJudgesATriage(t *testing.T) {
	e := NewEngine()
	_ = e.AddRule("acme", Rule{Name: "any", Kind: RunFailed, Severity: Warning})
	a := must(e.Evaluate(ended("lead", runs.Failed, time.Second), nil))[0]
	if _, err := e.JudgeTriage("acme", a.ID, "ana", TriageApplied, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("judging no triage = %v", err)
	}
	critical := Triage{Source: TriageRules, Cause: "Why.", Severity: SuggestCritical, NextStep: "Look.", At: t0}
	if _, err := e.UpdateTriage("acme", a.ID, func(*Triage) (Triage, bool) {
		pending := critical
		pending.Source, pending.Agent, pending.Pending = TriageAgent, "triager", true
		return pending, true
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.JudgeTriage("acme", a.ID, "ana", TriageWrong, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("judging a pending triage = %v", err)
	}
	if _, err := e.UpdateTriage("acme", a.ID, func(*Triage) (Triage, bool) { return critical, true }); err != nil {
		t.Fatal(err)
	}
	before := must(e.Alert("acme", a.ID))
	got, err := e.JudgeTriage("acme", a.ID, "ana", TriageWrong, t0.Add(time.Minute))
	if err != nil || got.Triage.Verdict != TriageWrong || got.Triage.JudgedBy != "ana" || got.Priority != before.Priority {
		t.Fatalf("not right = %+v, %v", got, err)
	}
	got, err = e.JudgeTriage("acme", a.ID, "bob", TriageApplied, t0.Add(2*time.Minute))
	if err != nil || got.Priority != Urgent || got.Triage.Verdict != TriageApplied || got.Triage.JudgedBy != "bob" || !got.Open() {
		t.Fatalf("use this priority = %+v, %v", got, err)
	}
	if _, err := e.JudgeTriage("acme", a.ID, "bob", "maybe", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an unknown verdict = %v", err)
	}
	if _, err := e.JudgeTriage("globex", a.ID, "bob", TriageWrong, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another tenant's alert = %v", err)
	}
}
