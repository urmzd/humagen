package platform

import (
	"context"
	"fmt"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/wire"

	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/usage"
)

// Denied reports a run a billing policy refused. It carries the decision, so a
// caller can say which limit, whose, and how much was left.
type Denied struct {
	Decision policy.Decision
}

func (e *Denied) Error() string { return "platform: " + e.Decision.Reason }

// admit decides whether a run may start, and counts it if so. It is called
// with p.admission held, which is what makes the check and the count one step:
// two runs cannot both fit under a limit that only one of them fits under.
//
// Every run passes through here, whatever raised it: a person, a schedule, an
// eval, or another agent. Only the platform's own housekeeping is exempt, since
// refusing it would leave a conversation unnamed for a reason nobody chose.
//
// The run's agent must be available in its project (ErrNotAvailable), which
// is the one place availability is enforced.
//
// A run counts toward its project and every ancestor it is within, and is
// refused by the strictest of their limits, so nothing below a project escapes
// the project's limit.
func (p *Platform) admit(tag event.Envelope, edge call.Edge, project string, within []string, client string) error {
	if err := p.operationAdmissionTag(tag); err != nil {
		return err
	}
	if th, err := p.Threads.Get(tag.Tenant, wire.Meta(tag)[runs.MetaThread]); err == nil && th.ReadOnly {
		return ErrForbidden
	}
	tree := p.Projects.Tree(tag.Tenant)
	if tree.PendingFork(project) {
		return projects.ErrNotFound
	}
	if home, ok := tree.Home(tag.Agent); ok && tree.PendingFork(home) {
		return projects.ErrNotFound
	}
	// Resolve session authority from the recorded coordinator, never from
	// session metadata supplied by a caller.
	sessionID := ""
	if tree.Scope(tag.Agent).Kind == "session" {
		if edge.Parent == "" {
			return ErrNotAvailable
		}
		root, err := p.Runs.Get(tag.Tenant, runtime.RunID(tag.Tenant, edge.Root))
		if err != nil || root.Agent != p.cfg.EntryAgent || root.Thread == "" || p.scopeSession(tag.Tenant, root.Thread) != tree.Scope(tag.Agent).Session {
			return ErrNotAvailable
		}
		th, err := p.Threads.Get(tag.Tenant, root.Thread)
		if err != nil || th.Project != project || !p.entryRoot(context.Background(), tag.Tenant, th, root.Agent) {
			return ErrNotAvailable
		}
		sessionID = tree.Scope(tag.Agent).Session
	}
	if wire.Origin(tag) == runs.OriginSystem && tree.Scope(tag.Agent).Kind != "" && !tree.AvailableInSession(project, tag.Agent, sessionID) {
		return ErrNotAvailable
	}
	if wire.Origin(tag) == runs.OriginSystem {
		// Housekeeping serves a turn a person's run already answered to
		// the limits for. A triage run serves an alert, which nobody
		// asked for, so it is judged by the limits like any run
		// (alert_triage.go).
		if wire.Meta(tag)[metaHook] != hookTriage {
			return nil
		}
	} else {
		// The agent must be available where the run is filed, before any
		// limit is judged or anything counted.
		if err := p.admitAgent(tag, project, sessionID); err != nil {
			return err
		}
		if err := p.admitAssignment(tag); err != nil {
			return err
		}
	}
	now := p.now()
	entry := usage.Entry{Tenant: tag.Tenant, Project: project, Within: within, Agent: tag.Agent, Client: client, RunID: runtime.RunID(tag.Tenant, tag.ID), At: now}
	// The limits on what admission counts, runs started and runs in flight,
	// are quotas the ledger takes in the step that counts the run, so with
	// shared counters no other process admits past them. The judge decides
	// the rest (spend, tokens, a lease's size) and warns, on the counts as
	// they are.
	chain := chainOf(project, within)
	pols, err := p.Policies.For(tag.Tenant, chain, tag.Agent, client)
	if err != nil {
		return err
	}
	var d policy.Decision
	var applied []policy.Applied
	var roomErr error
	in, full, err := p.Usage.AdmitQuotas(entry, func(read usage.Reader) (bool, error) {
		var err error
		if applied, err = p.appliedBy(read, tag.Tenant, chain, tag.Agent, client, now); err != nil {
			return false, err
		}
		d = policy.Decide(applied, policy.Request{Lease: edge.Lease})
		if d.Verdict == policy.Deny || d.Verdict == policy.NeedsApproval {
			return false, nil
		}
		// A room's rate and a person's runs in flight, judged in the same
		// step (rooms.go). A quota that refuses the run afterwards hands
		// the person's place back below.
		roomErr = p.admitRoom(tag, edge, project)
		return roomErr == nil, nil
	}, quotasOf(pols, now))
	if roomErr != nil {
		return roomErr
	}
	if err != nil || !in {
		p.unadmitRoom(tag, edge)
	}
	if err != nil {
		// A run whose admission could not be kept is not let in: a restart
		// would forget it was counted.
		return fmt.Errorf("platform: the run could not be counted: %w", err)
	}
	if full != nil {
		d = fullDecision(applied, *full, edge.Lease)
	}
	if d.Policy != nil {
		entry.Scope, entry.Version, entry.Limit, entry.Reason = &d.Policy.Scope, d.Policy.Version, d.Limit, d.Reason
	}
	if !in {
		entry.Kind = usage.Refused
		p.appendUsage(entry)
		p.budgetAlert(tag.Tenant, d, alerts.Critical, "Runs are being refused: ", string(d.Verdict))
		p.log.Warn("platform: run refused by policy", "tenant", tag.Tenant, "agent", tag.Agent, "project", project, "reason", d.Reason)
		return &Denied{Decision: d}
	}
	if d.Verdict == policy.Warn {
		entry.Kind = usage.Warned
		p.appendUsage(entry)
		p.budgetAlert(tag.Tenant, d, alerts.Warning, "", string(d.Verdict))
	}
	return nil
}

// quotasOf is the limits of policies on what admission counts, as quotas.
func quotasOf(pols []policy.Policy, now time.Time) []usage.Quota {
	var out []usage.Quota
	for _, pol := range pols {
		if pol.MaxRuns > 0 {
			out = append(out, usage.Quota{Scope: pol.Scope, Kind: usage.QuotaRuns, Since: policy.PeriodStart(pol.Period, now), Max: pol.MaxRuns})
		}
		if pol.MaxConcurrent > 0 {
			out = append(out, usage.Quota{Scope: pol.Scope, Kind: usage.QuotaConcurrent, Max: pol.MaxConcurrent})
		}
	}
	return out
}

// fullDecision is the decision for a run a quota refused: the policy that
// set it, judged as it stands at its limit, so the reason and the verdict
// (a refusal, or one waiting on approval) are the policy's own.
func fullDecision(applied []policy.Applied, q usage.Quota, lease int64) policy.Decision {
	at := make([]policy.Applied, 0, 1)
	for _, a := range applied {
		if a.Policy.Scope != q.Scope {
			continue
		}
		switch {
		case q.Kind == usage.QuotaRuns && a.Policy.MaxRuns == q.Max:
			a.Usage.Runs = q.Max
		case q.Kind == usage.QuotaConcurrent && a.Policy.MaxConcurrent == q.Max:
			a.Usage.Concurrent = q.Max
		default:
			continue
		}
		at = append(at, a)
	}
	d := policy.Decide(at, policy.Request{Lease: lease})
	if d.Verdict != policy.Deny && d.Verdict != policy.NeedsApproval {
		// The policy changed between the quota and the judge's read: the
		// quota still refused the run.
		d = policy.Decision{Verdict: policy.Deny, Limit: policy.LimitRuns, Reason: fmt.Sprintf("%s has reached its limit", q.Scope)}
		if q.Kind == usage.QuotaConcurrent {
			d.Limit = policy.LimitConcurrent
		}
	}
	return d
}

// appendUsage appends an entry the platform has nobody to report a failed
// write to. One that could not be written is logged, and not kept.
func (p *Platform) appendUsage(e usage.Entry) {
	if _, err := p.Usage.Append(e); err != nil {
		p.log.Error("platform: usage entry could not be written", "kind", e.Kind, "run", e.RunID, "error", err)
	}
}

// applied is every policy a run in this place falls under, most specific
// first, with what its scope has used in the policy's current period. chain is
// the run's project and the ancestors it is within, nearest first.
func (p *Platform) applied(tenant string, chain []string, agent, client string, now time.Time) ([]policy.Applied, error) {
	return p.appliedBy(func(scope policy.Scope, since time.Time) (policy.Usage, error) {
		return p.Usage.Usage(tenant, scope, since)
	}, tenant, chain, agent, client, now)
}

// appliedBy is applied, with what each scope has used read by read.
func (p *Platform) appliedBy(read usage.Reader, tenant string, chain []string, agent, client string, now time.Time) ([]policy.Applied, error) {
	pols, err := p.Policies.For(tenant, chain, agent, client)
	if err != nil {
		return nil, err
	}
	var out []policy.Applied
	for _, pol := range pols {
		u, err := read(pol.Scope, policy.PeriodStart(pol.Period, now))
		if err != nil {
			return nil, err
		}
		out = append(out, policy.Applied{Policy: pol, Usage: u})
	}
	return out, nil
}

// placeOf is the project a run is filed under, the ancestors of that project
// it counts toward, and the external client that raised it. A run called by an
// agent has its root's of all three, pinned when the root was admitted, so a
// tree counts against the limits of whatever started it. Otherwise the
// ancestors are read from the tree now, and pinned with the run.
//
// A project the tree no longer holds has no ancestors to read, so a run filed
// there would count toward none of the limits it was under: it fails closed
// with ErrProjectDeleted. That covers the next turn of a conversation whose
// project was deleted, and a turn racing the delete of its project.
func (p *Platform) placeOf(tag event.Envelope, edge call.Edge) (project string, within []string, client string, err error) {
	project, client = runs.ProjectOf(tag), runs.ClientOf(tag)
	if edge.Parent != "" {
		if root, err := p.Runs.Get(tag.Tenant, runtime.RunID(tag.Tenant, edge.Root)); err == nil {
			return root.Project, root.Within, root.Client, nil
		}
	}
	tree := p.Projects.Tree(tag.Tenant)
	if !tree.Has(project) {
		return "", nil, "", projectDeleted(project)
	}
	return project, tree.Ancestors(project), client, nil
}

// chainOf is a run's project followed by the ancestors it is within, nearest
// first: the project scopes whose limits it falls under.
func chainOf(project string, within []string) []string {
	if project == "" {
		return nil
	}
	return append([]string{project}, within...)
}

// limitOf is the number a policy sets for one of its limits.
func limitOf(pol policy.Policy, l policy.Limit) int64 {
	switch l {
	case policy.LimitRuns:
		return int64(pol.MaxRuns)
	case policy.LimitConcurrent:
		return int64(pol.MaxConcurrent)
	case policy.LimitSpend:
		return pol.SpendLimit
	case policy.LimitTokens:
		return pol.MaxTokens
	}
	return pol.MaxLease
}

// budgetAlert raises one alert per scope, limit and what happened at it
// (warned, refused, stopped) while it stays open, and reports whether this
// call raised it.
func (p *Platform) budgetAlert(tenant string, d policy.Decision, severity alerts.Severity, lead, what string) bool {
	// Nearing a limit, being refused at it and being stopped at it are
	// different things to tell someone, so each has its own alert.
	key := fmt.Sprintf("budget: %s, %s, %s", d.Policy.Scope, d.Limit, what)
	a := alerts.Alert{Kind: alerts.Budget, Severity: severity, Title: lead + d.Reason, At: p.now()}
	if d.Policy.Scope.Kind == policy.Agent {
		a.Agent = d.Policy.Scope.Name
	}
	raised, ok, err := p.Alerts.Raise(tenant, key, a)
	if err != nil {
		p.log.Error("platform: alert could not be kept", "rule", key, "error", err)
	}
	if ok {
		p.log.Warn("platform: alert", "rule", key, "severity", severity, "title", a.Title)
		pol := d.Policy
		p.inboxAlert(tenant, raised, inbox.Part{Type: inbox.PartBudget, Budget: &inbox.BudgetPart{
			ScopeKind: string(pol.Scope.Kind), ScopeName: pol.Scope.Name, Limit: string(d.Limit),
			Period: string(pol.Period), Version: pol.Version, Used: limitOf(*pol, d.Limit) - d.Remaining, Max: limitOf(*pol, d.Limit),
			Refused: severity == alerts.Critical,
			Current: inbox.Limits{MaxRuns: pol.MaxRuns, MaxConcurrent: pol.MaxConcurrent, SpendLimit: pol.SpendLimit, MaxTokens: pol.MaxTokens},
		}})
		return true
	}
	return false
}
