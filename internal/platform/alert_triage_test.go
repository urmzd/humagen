package platform_test

import (
	"strings"
	"testing"

	"github.com/urmzd/saige/agent/agenttest"
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/flow/event"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
)

// triaged stages a workspace whose lead fails every run, with a rule that
// raises an alert for each failure, and the triage agent triager scripted
// as says has it (nil leaves it out). triageAgent is the workspace's
// setting.
func triaged(t *testing.T, triager [][]saigetypes.Delta, errs []error, tools []string, triageAgent string) (*platform.Platform, *cast) {
	t.Helper()
	c := &cast{
		says:  map[string][][]saigetypes.Delta{"lead": {say("never")}},
		errs:  map[string][]error{"lead": modelFails(saigetypes.ErrorKindContextLength)},
		tools: map[string][]string{},
	}
	if triager != nil || errs != nil {
		c.says["triager"] = triager
		c.errs["triager"] = errs
		c.tools["triager"] = tools
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}, OfflineHooks: true})
	if err := p.Alerts.AddRule(tenant, alerts.Rule{Name: "failures", Kind: alerts.RunFailed, Severity: alerts.Warning}); err != nil {
		t.Fatal(err)
	}
	if triageAgent != "" {
		if err := p.SetSettings(t.Context(), tenant, platform.Settings{TriageAgent: triageAgent}); err != nil {
			t.Fatal(err)
		}
	}
	return p, c
}

// fail starts a run of lead that fails and returns it once it has.
func fail(t *testing.T, p *platform.Platform, id, text string) runs.Run {
	t.Helper()
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: id, Agent: "lead", Text: text, Actor: event.Actor{ID: admin.Subject}})
	if err != nil {
		t.Fatal(err)
	}
	return await(t, p, r.ID, runs.Failed)
}

// alertOf is the alert a run raised, once its triage satisfies ok.
func alertOf(t *testing.T, p *platform.Platform, run string, what string, ok func(alerts.Triage) bool) alerts.Alert {
	t.Helper()
	var got alerts.Alert
	within(t, what, func() bool {
		for _, a := range kept(p.Alerts.Alerts(tenant)) {
			if a.RunID == run && a.Triage != nil && ok(*a.Triage) {
				got = a
				return true
			}
		}
		return false
	})
	return got
}

// Off by default: every alert is labelled by the rules, and no agent is asked.
func TestAnAlertIsLabelledByTheRulesWhenTheWorkspaceChoseNoTriageAgent(t *testing.T) {
	p, c := triaged(t, nil, nil, nil, "")
	if got := p.Settings(tenant).TriageAgent; got != "" {
		t.Fatalf("the triage agent is %q by default, want none", got)
	}
	r := fail(t, p, "api-1", "Hi")
	a := alertOf(t, p, r.ID, "the rules labelled the alert", func(tr alerts.Triage) bool { return tr.Source == alerts.TriageRules })
	if a.Triage.Pending || a.Triage.Agent != "" || a.Triage.Cause == "" || a.Triage.NextStep == "" || a.Triage.Severity != alerts.SuggestWarning {
		t.Fatalf("triage = %+v", a.Triage)
	}
	if v := a.View(a.At); v.State != alerts.OpenState || !a.Open() {
		t.Fatalf("labelling changed the alert: %+v", a)
	}
	p.WaitTriage()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.instances["triager"] != 0 {
		t.Fatal("an agent was asked with no triage agent chosen")
	}
}

// A chosen triage agent labels the alert with its own suggestion, naming
// only related alerts it was shown, and is never sent the run's words.
func TestTheTriageAgentLabelsAnAlertAsASuggestionOnly(t *testing.T) {
	// The first failure raises al-1, which the second's triage may name.
	answer := `Here is my triage: {"cause": "The model's context window was exceeded.", "severity": "Critical", "next_step": "Shorten the history the agent is sent.", "related": ["al-1", "al-999"]}`
	p, c := triaged(t, [][]saigetypes.Delta{say(answer)}, nil, nil, "")
	// The first failure is labelled by the rules alone.
	first := fail(t, p, "api-1", "secret question one")
	earlier := alertOf(t, p, first.ID, "the first alert was labelled", func(tr alerts.Triage) bool { return tr.Source == alerts.TriageRules })
	if earlier.ID != "al-1" {
		t.Fatalf("the first alert is %s", earlier.ID)
	}
	if err := p.SetSettings(t.Context(), tenant, platform.Settings{TriageAgent: "ghost"}); err == nil {
		t.Fatal("a triage agent that does not exist was accepted")
	}
	// Any spelling names it, and it is kept by its own name.
	if err := p.SetSettings(t.Context(), tenant, platform.Settings{TriageAgent: "Triager"}); err != nil {
		t.Fatal(err)
	}
	if got := p.Settings(tenant).TriageAgent; got != "triager" {
		t.Fatalf("triage agent = %q", got)
	}

	second := fail(t, p, "api-2", "secret question two")
	a := alertOf(t, p, second.ID, "the triage agent labelled the alert", func(tr alerts.Triage) bool { return tr.Source == alerts.TriageAgent })
	tr := a.Triage
	if tr.Agent != "triager" || tr.Pending || tr.Note != "" || tr.Severity != alerts.SuggestCritical ||
		tr.Cause != "The model's context window was exceeded." || tr.NextStep != "Shorten the history the agent is sent." {
		t.Fatalf("triage = %+v", tr)
	}
	if len(tr.Related) != 1 || tr.Related[0].ID != earlier.ID {
		t.Fatalf("related = %+v, want only %s", tr.Related, earlier.ID)
	}
	// A suggestion: the alert is as it was raised.
	if v := a.View(a.At); v.State != alerts.OpenState || a.Severity != alerts.Warning || a.AckedBy != "" {
		t.Fatalf("the triage changed the alert: %+v", a)
	}
	triage, err := p.Runs.Get(tenant, tr.Run)
	if err != nil || triage.Origin != runs.OriginSystem || triage.Agent != "triager" {
		t.Fatalf("the triage run = %+v, %v", triage, err)
	}
	c.mu.Lock()
	sent := strings.Join(c.sent["triager"], "\n")
	c.mu.Unlock()
	if !strings.Contains(sent, a.ID) || !strings.Contains(sent, earlier.ID) {
		t.Fatalf("the triage agent was not sent the alert and its related alerts: %s", sent)
	}
	if strings.Contains(sent, "secret question") {
		t.Fatalf("the triage agent was sent the run's words: %s", sent)
	}
}

// A triage agent that fails leaves the rules' suggestion with a note, and
// the alert its own failure raises is labelled by the rules alone.
func TestATriageAgentThatFailsLeavesTheRulesSuggestion(t *testing.T) {
	p, c := triaged(t, [][]saigetypes.Delta{say("never")}, modelFails(saigetypes.ErrorKindContextLength), nil, "triager")
	r := fail(t, p, "api-1", "Hi")
	a := alertOf(t, p, r.ID, "the note says the agent did not answer", func(tr alerts.Triage) bool { return tr.Note != "" })
	if a.Triage.Source != alerts.TriageRules || a.Triage.Pending || a.Triage.Agent != "triager" || !strings.Contains(a.Triage.Note, "did not answer") {
		t.Fatalf("triage = %+v", a.Triage)
	}
	// The triage run failed too, and the rule raised an alert for it.
	own := alertOf(t, p, a.Triage.Run, "the triage run's own alert was labelled", func(tr alerts.Triage) bool { return true })
	if own.Triage.Source != alerts.TriageRules || own.Triage.Pending || own.Triage.Run != "" {
		t.Fatalf("the triage agent was asked about its own failure: %+v", own.Triage)
	}
	p.WaitTriage()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.instances["triager"] != 1 {
		t.Fatalf("the triage agent was asked %d times, want once", c.instances["triager"])
	}
}

// An answer that is not in the expected shape leaves the rules' suggestion.
func TestAnUnreadableTriageAnswerLeavesTheRulesSuggestion(t *testing.T) {
	p, _ := triaged(t, [][]saigetypes.Delta{say("Probably the network, I would check it.")}, nil, nil, "triager")
	r := fail(t, p, "api-1", "Hi")
	a := alertOf(t, p, r.ID, "the note says the answer was unread", func(tr alerts.Triage) bool { return tr.Note != "" })
	if a.Triage.Source != alerts.TriageRules || !strings.Contains(a.Triage.Note, "could not be read") {
		t.Fatalf("triage = %+v", a.Triage)
	}
}

// The triage run acts for nobody, so the alert tools refuse it even when its
// agent holds them: it cannot resolve the alert it labels.
func TestTheTriageAgentCannotResolveAnAlert(t *testing.T) {
	p, _ := triaged(t, [][]saigetypes.Delta{
		agenttest.ToolCallResponse("resolve-1", platform.ToolAlertResolve, map[string]any{"id": "al-1"}),
		say(`{"cause": "Unknown.", "severity": "warning", "next_step": "Look.", "related": []}`),
	}, nil, []string{platform.ToolAlertResolve}, "triager")
	r := fail(t, p, "api-1", "Hi")
	a := alertOf(t, p, r.ID, "the triage agent answered", func(tr alerts.Triage) bool { return tr.Source == alerts.TriageAgent })
	if a.ID != "al-1" || !a.Open() || a.View(a.At).State != alerts.OpenState {
		t.Fatalf("the triage agent resolved the alert: %+v", a)
	}
	for _, e := range kept(p.Journal.Events(tenant, []string{a.Triage.Run})) {
		if done, ok := e.Data.(event.ToolDone); ok && done.Name == platform.ToolAlertResolve && done.Error == "" {
			t.Fatalf("alert_resolve succeeded for the triage run: %+v", done)
		}
	}
}
