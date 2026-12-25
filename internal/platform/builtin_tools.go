package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// The tools behind the platform's analyst and builder.
//
// The analyst's tools read: what ran, how it ended, what it cost, and what
// the alert rules are watching. They read only the tenant the run is in, and
// any agent a person grants them to may use them.
//
// The builder's tools change the workspace's agents, so they are held
// tighter: save_agent works only for the builder itself, every call waits for
// a manager or an admin to approve it, and what it may grant is a short list
// that does not include itself.
const (
	ToolRunsSummary = "runs_summary"
	ToolListAlerts  = "list_alerts"
	ToolListAgents  = "list_agents"
	ToolReadAgent   = "read_agent"
	ToolSaveAgent   = "save_agent"
)

// AnalystTools are the read-only tools about how the workspace is doing.
func AnalystTools() []string { return []string{ToolRunsSummary, ToolListAlerts, ToolProjectChanges} }

// BuilderTools are the tools for reading and changing agents.
func BuilderTools() []string {
	return []string{ToolListAgents, ToolReadAgent, ToolSaveAgent, ToolAddBuiltin, ToolPauseAgent, ToolRetireAgent, ToolWriteEval, ToolRunEval, ToolReadEvals, ToolPreviewChange, ToolApplyChange, ToolRecordEval, ToolConnections, ToolConnect, ToolWorkspacePrompt, ToolPreviewWorkspacePrompt, ToolApplyWorkspacePrompt}
}

// toolAskPerson is the runtime's tool for asking a person something.
const toolAskPerson = "ask_person"

// grantable is what the builder may propose for human approval. Personal
// tools still require the initiating person's reviewed connection and policy.
// Never grant the builder's own tools, the analyst's, or calls to agents.
func grantable() []string {
	return append(append(append(append(append(FileTools(), ArtifactTools()...), WebTools()...), BackgroundTools()...), ScheduleTools()...), toolAskPerson, "person_tools")
}

func builderGrantable(name string) bool {
	return name == personToolsGrant || slices.Contains(grantable(), name)
}

// isHelper reports whether agent is the workspace's helper, the entry agent,
// which builds and changes agents with a person's approval: by its name, or
// by the name the builder had (internal/legacy).
func (p *Platform) isHelper(agent string) bool {
	return legacy.BuiltinAgent(wire.NormalizeName(agent)) == p.cfg.EntryAgent
}

// helperProtected reports whether the helper may not change name: itself,
// the platform's analyst, and the approval agent, which decide what others
// may do. An analyst the workspace made is an agent like any other; one that
// cannot be told apart is protected.
func (p *Platform) helperProtected(tenant, name string) bool {
	name = wire.NormalizeName(name)
	switch builtinOf(name) {
	case p.cfg.EntryAgent, BuiltinApprover:
		return true
	case BuiltinAnalyst:
		held, err := p.holdsBuiltin(context.Background(), tenant, name)
		return err != nil || held
	}
	return false
}

// MaxSummaryHours bounds how far back runs_summary looks.
const MaxSummaryHours = 30 * 24

// ErrBuilder reports a change the builder may not make.
var ErrBuilder = errors.New("platform: builder")

// builtinTool is one of the analyst's and the builder's own tools for one
// turn: runs_summary, list_alerts, list_agents, read_agent or save_agent.
func (p *Platform) builtinTool(name string, req runtime.Request) sdktypes.Tool {
	tool := func(name, desc string, params sdktypes.ParameterSchema, fn func(ctx context.Context, args map[string]any) (string, error)) sdktypes.Tool {
		return &sdktypes.ToolFunc{Def: sdktypes.ToolDef{Name: name, Description: desc, Parameters: params}, Fn: fn}
	}
	switch name {
	case ToolRunsSummary:
		return tool(ToolRunsSummary,
			"Summarize the workspace's runs over the last hours: how many ran, completed, failed and were stopped, durations (p50 and p95), tokens and spend, by agent and by origin, and the slowest runs. Use it before answering any question about how agents are doing.",
			integers(schema(nil, map[string]string{
				"hours":   fmt.Sprintf("How many hours back to look, 1 to %d. Defaults to 24", MaxSummaryHours),
				"agent":   "Only this agent's runs. Leave out for every agent",
				"project": "A project's name: only the runs filed in it and the projects below it. Leave out for the whole workspace. Members-only projects other than this conversation's, and private threads, are never read",
			}), "hours"),
			func(_ context.Context, args map[string]any) (string, error) {
				hours := 24
				if h := numArg(args, "hours"); h != "" {
					n, err := strconv.Atoi(h)
					if err != nil || n < 1 || n > MaxSummaryHours {
						return "", fmt.Errorf("hours must be a whole number from 1 to %d", MaxSummaryHours)
					}
					hours = n
				}
				scope, err := p.summaryScope(req.Tenant, p.ownProject(req.Tenant, req.RunID), strings.TrimSpace(arg(args, "project")))
				if err != nil {
					return "", err
				}
				return p.runsSummary(req.Tenant, time.Duration(hours)*time.Hour, strings.TrimSpace(arg(args, "agent")), scope)
			})
	case ToolListAlerts:
		return tool(ToolListAlerts,
			"List the alert rules the workspace has, what each watches for, and the alerts that are still open.",
			schema(nil, nil),
			func(context.Context, map[string]any) (string, error) {
				return p.alertsReport(req.Tenant, p.ownProject(req.Tenant, req.RunID))
			})
	case ToolListAgents:
		return tool(ToolListAgents,
			"List the workspace's agents: name, description, model, tools and revision. The built-in agents it does not have follow, marked not_installed.",
			schema(nil, nil),
			func(ctx context.Context, _ map[string]any) (string, error) {
				return p.agentsReport(ctx, req.Tenant, p.ownProject(req.Tenant, req.RunID))
			})
	case ToolReadAgent:
		return tool(ToolReadAgent,
			"Read one agent's latest revision in full, system prompt included.",
			schema([]string{"name"}, map[string]string{"name": "The agent's name"}),
			func(ctx context.Context, args map[string]any) (string, error) {
				name := strings.TrimSpace(arg(args, "name"))
				open := p.agentOpenFor(req.Tenant, p.ownProject(req.Tenant, req.RunID))
				if !open(name) {
					return "", fmt.Errorf("%w: %q", wire.ErrNotFound, name)
				}
				rev, err := p.Catalog().Get(ctx, req.Tenant, name, 0)
				if err != nil {
					return "", err
				}
				// Nor are the agents it may call named past what everyone
				// the answer reaches may read.
				rev = revisionShown(rev, open)
				b, _ := json.MarshalIndent(map[string]any{"rev": rev.Rev, "spec": rev.Spec}, "", "  ")
				return string(b), nil
			})
	case ToolSaveAgent:
		return tool(ToolSaveAgent,
			"Create an agent, or revise one, after a person approves. Give the whole system prompt and the whole list of tools each time. Only "+strings.Join(grantable(), ", ")+" may be granted.",
			schema([]string{"name", "description", "system_prompt"}, map[string]string{
				"name":          "Lowercase letters, digits and dashes, such as release-notes",
				"description":   "One line on what the agent does, shown wherever it can be picked",
				"system_prompt": "The agent's instructions, in full",
				"tools":         "Comma-separated tools to grant, from: " + strings.Join(grantable(), ", ") + ". Leave out for none",
			}),
			func(ctx context.Context, args map[string]any) (string, error) {
				if !p.isHelper(req.Agent()) {
					return "", fmt.Errorf("%w: only %s saves agents", ErrBuilder, p.cfg.EntryAgent)
				}
				rev, created, err := p.saveAgent(ctx, req.Tenant, args)
				if err != nil {
					return "", err
				}
				verb := "Revised"
				if created {
					verb = "Created"
				}
				return fmt.Sprintf("%s %s, now at revision %d.", verb, rev.Spec.Name, rev.Rev), nil
			})
	}
	return nil
}

// runsSummary is runs_summary's answer: compact JSON a model can read and
// quote. It reads only runs the answer may read (scope), and a run names the
// agent that ran it, so its rows name that agent, even one moved since into
// a project the readers may not read.
func (p *Platform) runsSummary(tenant string, window time.Duration, agent string, scope runs.SummaryQuery) (string, error) {
	until := p.now()
	bucket := time.Hour
	if window > 7*24*time.Hour {
		bucket = 24 * time.Hour
	}
	scope.Since, scope.Until, scope.Bucket = until.Add(-window), until, bucket
	s, err := p.Runs.SummarizeWhere(tenant, scope)
	if err != nil {
		return "", err
	}
	type group struct {
		Name        string  `json:"name"`
		Runs        int     `json:"runs"`
		Completed   int     `json:"completed"`
		Failed      int     `json:"failed"`
		Stopped     int     `json:"stopped"`
		Active      int     `json:"active"`
		FailureRate float64 `json:"failure_rate_pct"`
		P50         int64   `json:"p50_ms"`
		P95         int64   `json:"p95_ms"`
		Tokens      int64   `json:"tokens"`
		SpendUSD    float64 `json:"spend_usd"`
	}
	of := func(g runs.Group) group {
		rate := 0.0
		if ended := g.Completed + g.Failed; ended > 0 {
			rate = float64(g.Failed*1000/ended) / 10
		}
		return group{
			Name: g.Name, Runs: g.Runs, Completed: g.Completed, Failed: g.Failed, Stopped: g.Stopped, Active: g.Active,
			FailureRate: rate, P50: g.P50, P95: g.P95, Tokens: g.Usage.Tokens, SpendUSD: float64(g.Usage.Spend) / 1_000_000,
		}
	}
	out := struct {
		Since   time.Time `json:"since"`
		Until   time.Time `json:"until"`
		Total   group     `json:"total"`
		ByAgent []group   `json:"by_agent"`
		Origins []group   `json:"by_origin"`
		Slowest []struct {
			ID     string `json:"id"`
			Agent  string `json:"agent"`
			Status string `json:"status"`
			Ms     int64  `json:"duration_ms"`
		} `json:"slowest"`
		Note string `json:"note,omitempty"`
	}{Since: s.Since, Until: s.Until, Total: of(s.Total)}
	for _, g := range s.ByAgent {
		if agent == "" || g.Name == agent {
			out.ByAgent = append(out.ByAgent, of(g))
		}
	}
	if agent != "" {
		if len(out.ByAgent) == 0 {
			out.Note = "No runs of " + agent + " in this window."
		} else {
			out.Total = out.ByAgent[0]
		}
	} else {
		for _, g := range s.ByOrigin {
			out.Origins = append(out.Origins, of(g))
		}
	}
	sort.SliceStable(out.ByAgent, func(i, j int) bool { return out.ByAgent[i].Runs > out.ByAgent[j].Runs })
	out.ByAgent = out.ByAgent[:min(len(out.ByAgent), 20)]
	for _, r := range s.Slowest {
		if agent != "" && r.Agent != agent {
			continue
		}
		if len(out.Slowest) == 5 {
			break
		}
		out.Slowest = append(out.Slowest, struct {
			ID     string `json:"id"`
			Agent  string `json:"agent"`
			Status string `json:"status"`
			Ms     int64  `json:"duration_ms"`
		}{r.ID, r.Agent, string(r.Status), r.UpdatedAt.Sub(r.CreatedAt).Milliseconds()})
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// alertsReport is list_alerts' answer for a run filed in own: the rules, then
// the open alerts, newest first. What is read is what the answer may be read
// for by everyone it reaches (openFor): a rule or an alert of a members-only
// project other than own, of an agent that lives in one, or of a run in a
// private thread, is left out.
func (p *Platform) alertsReport(tenant, own string) (string, error) {
	type rule struct {
		Name, Kind, Severity, Description, Agent, Project string
		Paused                                            bool `json:",omitempty"`
	}
	type alert struct {
		ID, Rule, Severity, Title, Agent string
		At                               time.Time
	}
	out := struct {
		Rules []rule  `json:"rules"`
		Open  []alert `json:"open_alerts"`
	}{Rules: []rule{}, Open: []alert{}}
	open, tree := p.openFor(tenant, own), p.ProjectTree(tenant)
	agentOpen := func(name string) bool {
		home, homed := tree.Home(name)
		return name == "" || !homed || open(home)
	}
	// A person-created alert need not have a run. Its session and every
	// context-bearing parent must be readable by the answer's whole audience.
	sessionOpen := func(id string) bool {
		for depth := 0; depth <= 64; depth++ {
			th, err := p.Threads.Get(tenant, id)
			if err != nil || th.Session == nil || th.Visibility != threads.Shared || !open(th.Project) || tree.PendingFork(th.Project) || !agentOpen(th.Session.Agent) {
				return false
			}
			if !threads.SessionParent(th.Session.Parent) {
				return true
			}
			id = th.Session.Parent
		}
		return false
	}
	rules, err := p.Alerts.Rules(tenant)
	if err != nil {
		return "", err
	}
	for _, r := range rules {
		if open(r.Project) && agentOpen(r.Agent) {
			out.Rules = append(out.Rules, rule{r.Name, string(r.Kind), string(r.Severity), r.Description, r.Agent, r.Project, r.Paused})
		}
	}
	all, err := p.Alerts.Alerts(tenant)
	if err != nil {
		return "", err
	}
	for i := len(all) - 1; i >= 0 && len(out.Open) < 50; i-- {
		a := all[i]
		// A suggestion is for its recipients alone, never an answer's
		// whole audience (workspace_maintenance.go).
		if !a.Open() || isSuggestion(a) || !open(a.Project) || !agentOpen(a.Agent) {
			continue
		}
		if a.Session != "" && !sessionOpen(a.Session) {
			continue
		}
		if at, ok := p.placeOfRunID(tenant, a.RunID); a.RunID != "" && ok && (!open(at.Project) || p.privateThread(tenant, at.Thread)) {
			continue
		}
		out.Open = append(out.Open, alert{a.ID, a.Rule, string(a.Severity), a.Title, a.Agent, a.At})
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// agentOpenFor reports, for a tool of a run filed in own, whether an agent
// may be read for everyone its answer reaches: the one rule a recap names
// agents by (agentsEveryoneReads), a platform agent or one that lives in a
// project everyone who reads own reads, own's chain included. Any other
// reads as one that is not there.
func (p *Platform) agentOpenFor(tenant, own string) func(name string) bool {
	return p.agentsEveryoneReads(tenant, own)
}

// agentsReport is list_agents' answer for a run filed in own, bounded to the
// first 200 agents it may read (agentOpenFor).
func (p *Platform) agentsReport(ctx context.Context, tenant, own string) (string, error) {
	type agent struct {
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		Model       string   `json:"model,omitempty"`
		Tools       []string `json:"tools,omitempty"`
		Rev         int      `json:"rev,omitempty"`
		Builtin     bool     `json:"builtin,omitempty"`
		// NotInstalled: a built-in agent the workspace does not have, which
		// add_builtin_agent adds.
		NotInstalled bool `json:"not_installed,omitempty"`
	}
	out := []agent{}
	open := p.agentOpenFor(tenant, own)
	page := wire.Page{Size: 100}
	for len(out) < 200 {
		revs, next, err := p.AgentDirectory(ctx, tenant, page)
		if err != nil {
			return "", err
		}
		mine := p.PlatformAgents(ctx, tenant, revs)
		for _, r := range revs {
			if !open(r.Spec.Name) || len(out) >= 200 {
				continue
			}
			out = append(out, agent{Name: r.Spec.Name, Description: r.Spec.Description, Model: r.Spec.Provider + "/" + r.Spec.Model, Tools: r.Spec.Tools, Rev: r.Rev, Builtin: slices.Contains(mine, r.Spec.Name)})
		}
		if next == "" {
			break
		}
		page.Token = next
	}
	packages, err := p.StorePackages(ctx, tenant)
	if err != nil {
		return "", err
	}
	for _, pkg := range packages {
		for _, a := range pkg.Agents {
			if slices.Contains(pkg.Missing, a.Name) {
				out = append(out, agent{Name: a.Name, Description: a.Description, Builtin: true, NotInstalled: true})
			}
		}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// saveAgent creates or revises an agent from save_agent's arguments. A
// revision changes only the description, the prompt and the grantable
// tools: what a person set elsewhere (model, calls, approvals of other
// tools, sources) stays as it was. An agent that lives in a project is its
// home's owners' to change, in its own routes, so the builder, whose save a
// manager approves without owning anything, never revises one; and a new
// agent's name is held to what the agents route holds it to.
func (p *Platform) prepareBuilderAgent(ctx context.Context, tenant string, args map[string]any) (wire.AgentSpec, wire.Revision, bool, error) {
	name := strings.TrimSpace(arg(args, "name"))
	if p.helperProtected(tenant, name) {
		return wire.AgentSpec{}, wire.Revision{}, false, ErrBuilder
	}
	if home, homed := p.ProjectTree(tenant).Home(wire.NormalizeName(name)); homed && home != projects.Root {
		return wire.AgentSpec{}, wire.Revision{}, false, fmt.Errorf("%w: %s lives in a project, so only that project's owners change it", ErrBuilder, name)
	}
	var tools []string
	for t := range strings.SplitSeq(arg(args, "tools"), ",") {
		t = strings.TrimSpace(t)
		if t == personToolsGrant {
			t = "person_tools"
		}
		if t == "" || slices.Contains(tools, t) {
			continue
		}
		if !slices.Contains(grantable(), t) {
			return wire.AgentSpec{}, wire.Revision{}, false, fmt.Errorf("%w: %q cannot be granted; choose from %s", ErrBuilder, t, strings.Join(grantable(), ", "))
		}
		tools = append(tools, t)
	}
	description := strings.TrimSpace(arg(args, "description"))
	prompt := strings.TrimSpace(arg(args, "system_prompt"))
	if prompt == "" {
		return wire.AgentSpec{}, wire.Revision{}, false, fmt.Errorf("%w: a system prompt is required", ErrBuilder)
	}

	have, err := p.Catalog().Get(ctx, tenant, name, 0)
	switch {
	case errors.Is(err, wire.ErrNotFound):
		if err := p.CheckAgentName(tenant, name); err != nil {
			return wire.AgentSpec{}, wire.Revision{}, false, fmt.Errorf("%w: %w", ErrBuilder, err)
		}
		// A new agent starts on the builder's own models, and the person
		// approving the save sees them. They change them afterwards on the
		// agent's Model tab.
		builder, ok := p.builderModels(ctx, tenant)
		if !ok {
			return wire.AgentSpec{}, wire.Revision{}, false, fmt.Errorf("%w: the builder has no model to start an agent on", ErrBuilder)
		}
		spec := wire.AgentSpec{
			Name: name, Description: description, SystemPrompt: prompt, Tools: tools,
			Provider: builder.Provider, Model: builder.Model,
			Fallbacks: slices.Clone(builder.Fallbacks), FallbackOn: slices.Clone(builder.FallbackOn),
		}
		if err := p.CheckAgentModel(tenant, spec); err != nil {
			return wire.AgentSpec{}, wire.Revision{}, false, err
		}
		return spec, wire.Revision{}, true, nil
	case err != nil:
		return wire.AgentSpec{}, wire.Revision{}, false, err
	}
	spec := have.Spec
	spec.Description, spec.SystemPrompt = description, prompt
	// Tools the builder cannot grant stay; the grantable ones are what was asked.
	kept := slices.DeleteFunc(slices.Clone(spec.Tools), builderGrantable)
	spec.Tools = append(kept, tools...)
	// An approval of a tool the agent no longer holds would stop it from starting.
	spec.Approvals = slices.DeleteFunc(slices.Clone(spec.Approvals), func(t string) bool {
		return builderGrantable(t) && !slices.Contains(tools, t)
	})
	if len(spec.Approvals) == 0 {
		spec.Approvers, spec.SelfApproval = nil, false
	}
	return spec, have, false, nil
}

func (p *Platform) saveAgent(ctx context.Context, tenant string, args map[string]any) (wire.Revision, bool, error) {
	spec, have, created, err := p.prepareBuilderAgent(ctx, tenant, args)
	if err != nil {
		return wire.Revision{}, false, err
	}
	if !created && !have.Spec.SameContent(spec) {
		if _, err := p.checkAgentEvals(ctx, tenant, have.Spec, spec); err != nil {
			return wire.Revision{}, false, err
		}
	}
	if created {
		rev, err := p.Agents.Create(ctx, tenant, spec, "agent:"+p.cfg.EntryAgent)
		return rev, err == nil, err
	}
	rev, err := p.Agents.Revise(ctx, tenant, spec, have.Rev, "agent:"+p.cfg.EntryAgent)
	return rev, false, err
}

// builderModels are the models a new agent the helper makes starts on: the
// helper's own as the workspace has it, else as the platform ships it.
func (p *Platform) builderModels(ctx context.Context, tenant string) (wire.AgentSpec, bool) {
	if have, err := p.Catalog().Get(ctx, tenant, p.cfg.EntryAgent, 0); err == nil {
		return have.Spec, true
	}
	specs, blocked, err := p.workspaceSpecs(tenant)
	if err != nil {
		return wire.AgentSpec{}, false
	}
	for _, spec := range specs {
		if spec.Name == p.cfg.EntryAgent && blocked[spec.Name] == "" {
			return spec, true
		}
	}
	return wire.AgentSpec{}, false
}
