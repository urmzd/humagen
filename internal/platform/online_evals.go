package platform

import (
	"cmp"
	"context"
	"fmt"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/signals"
	"strings"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/feedback"
	"github.com/urmzd/humagen/pkg/prompts"
	"github.com/urmzd/humagen/pkg/runs"
)

func (p *Platform) scoreOnline(run runs.Run) error {
	if !run.Status.Terminal() || IsEvaluation(run) || run.Origin == runs.OriginSystem {
		return nil
	}
	// The accepted surface and prompt budget remain fixed across retries.
	slack := strings.HasPrefix(run.Tag().Channel, "slack://")
	budget := prompts.DefaultSlackWords
	if pin, ok, err := prompts.Read(wire.Meta(run.Tag())); err != nil {
		return err
	} else if ok {
		budget = pin.SlackWords
	}
	question := strings.ToLower(run.Text)
	detail := false
	for _, request := range []string{"in detail", "detailed", "go deep", "step by step", "comprehensive"} {
		detail = detail || strings.Contains(question, request)
	}
	result := evals.Online{Passed: true, Verdicts: []evals.Verdict{}}
	if slack {
		result = evals.CheckStyle(run.Answer, budget, detail)
	}
	if verdict, applicable := p.onlineFormat(run); applicable {
		result.Verdicts = append(result.Verdicts, verdict)
	}
	events, err := p.Journal.Events(run.Tenant, []string{run.ID})
	if err != nil {
		return err
	}
	result.Signals = signals.Fold(run.ID, events, nil)
	evidence := len(run.Citations) > 0 || strings.Contains(run.Answer, "https://") || strings.Contains(run.Answer, "http://")
	result.Verdicts = append(result.Verdicts, evals.CheckSignals(result.Signals, p.Settings(run.Tenant).EvalLimits, run.Status == runs.Completed, evidence)...)
	if run.Status == runs.Completed && run.Forced {
		// It completed, but its work did not: the answer was given at the
		// agent's step limit, with its tools withheld.
		result.Verdicts = append(result.Verdicts, evals.Verdict{Check: "step_limit", Passed: false, Reason: "The agent stopped at its step limit, so its answer may be incomplete"})
	}
	for _, v := range result.Verdicts {
		result.Passed = result.Passed && v.Passed
	}
	result.Run, result.Agent, result.Version, result.At = run.ID, run.Agent, run.Rev, run.UpdatedAt
	if err := p.Evals.SaveOnline(run.Tenant, result); err != nil {
		return err
	}
	if !result.Passed && run.Status == runs.Completed {
		return p.raiseOnlineHealth(run, result)
	}
	return nil
}

// RecordFeedbackCandidate is called only after the source feedback is saved.
// Its input remains under the source run's project and visibility checks.
func (p *Platform) RecordFeedbackCandidate(tenant string, record feedback.Record) error {
	p.RefreshGoodAsk(tenant, record.Run)
	if record.Rating != "down" || strings.TrimSpace(record.Reason) == "" {
		return nil
	}
	run, err := p.Runs.Get(tenant, record.Run)
	if err != nil {
		return err
	}
	if err := p.Evals.SaveCandidate(tenant, record.Subject, evals.Candidate{Run: run.ID, Agent: run.Agent, Project: run.Project, Input: run.Text, Reason: record.Reason, Comment: record.Comment, At: record.UpdatedAt}); err != nil {
		return err
	}
	// The agent's manager hears of it, in the background (workspace_maintenance.go).
	p.maintainSoon(tenant, flaggedAnswers{p}, run.Agent)
	return nil
}

// raiseOnlineHealth raises the alert for a run that failed its online checks.
// The alert sits on the answer that failed: its session and its run. Only
// the people who read that session see the alert, so nothing reaches anyone
// the answer did not. A run outside a session has no answer to point at; its
// alert gets a place of its own, as before.
func (p *Platform) raiseOnlineHealth(run runs.Run, result evals.Online) error {
	// The agent's manager hears of the failed check too, whatever becomes
	// of this alert (workspace_maintenance.go).
	defer p.maintainSoon(run.Tenant, flaggedAnswers{p}, run.Agent)
	checks := []string{}
	for _, v := range result.Verdicts {
		if !v.Passed {
			checks = append(checks, v.Check)
		}
	}
	owner := personOf(run.Actor)
	a := alerts.Alert{RunID: run.ID, Project: run.Project, Agent: run.Agent, Kind: alerts.Kind("eval"), Title: fmt.Sprintf("%s needs review: %s", run.Agent, strings.Join(checks, ", ")), Priority: alerts.Normal, State: alerts.OpenState, At: p.now(), Action: "review"}
	if th, err := p.Threads.Get(run.Tenant, run.Thread); err == nil && th.Session != nil {
		a.Session, a.Message, a.Project = th.ID, run.ID, th.Project
		if owner != "" {
			a.Who = []string{owner}
		}
	} else {
		if err := p.EnsureBuiltins(context.Background(), run.Tenant); err != nil {
			return err
		}
		// Private source content never reaches a shared builder session.
		if p.privateRun(run) && owner == "" {
			return nil
		}
		if !p.openWork(run.Tenant, run.Project)(run) && owner == "" {
			return nil
		}
		// With the agent that speaks for the project, else the one that failed.
		host, err := p.standIn(context.Background(), run.Tenant, run.Project, nil)
		if err != nil {
			return err
		}
		a.Session, err = p.EnsureAlertSession(context.Background(), run.Tenant, cmp.Or(host, run.Agent), run.Project, owner, "Agent health: "+run.Agent)
		if err != nil {
			return err
		}
	}
	_, err := p.Alerts.ProjectSession(run.Tenant, "online-eval:"+run.ID, a)
	return err
}
