package platform

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/callpolicy"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/knowledge"
	"github.com/urmzd/humagen/pkg/orchestration"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// The agents a record names, as a reader is shown them.
//
// Besides the agents routes, these records name agents: a client (its
// default, its list, its bots and its event rules), a project's lists of
// agents, the workspace's settings (its title and memory agents), an agent's
// spec (the agents it may call, and the approvals of those calls), an
// agent's call policy (the callers it admits and trusts), and a thread (its
// default, its participants, its tags and who answers it). A reader is shown
// a name in them only when they may read the agent (Seer.Agent): one that
// lives in a project they may not read is left out, as if it were not there.
// A change they send keeps what they were not shown, and a name they may not
// read is refused exactly as one that names no agent, so writing learns
// nothing either.
//
// A run is what happened, not a record of who may act, so it names the
// agent that ran it: the reader reads where it ran, and the agent was
// available there when it did, even one moved since. So does what is built
// only from runs the reader may read: a conversation's agents, a thread's
// participants who answered there, analytics and the analyst's summaries by
// agent and their slowest runs, a recap's rows of what was done, and a
// filter of runs by agent. What names an agent as configuration or as a
// choice going forward leaves it out: a spec, a call policy, a default (a
// client's, a project's, a channel's or a thread's), a participant added by
// name who never answered there, a tag in a turn, a list of agents
// available, a project's history, and a refusal that names a home.

// shownNames is names, each one the reader may read, in order. "*" is no
// agent, so it stays.
func (s *Seer) shownNames(names []string) []string {
	if names == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n != clients.AnyAgent && !s.Agent(n) })
}

// agentsNamed is every agent a client names: its default, its list without
// "*", its bots and its event rules, in that order, the maps by key.
func agentsNamed(c clients.Client) []string {
	var out []string
	if c.DefaultAgent != "" {
		out = append(out, c.DefaultAgent)
	}
	for _, a := range c.Agents {
		if a != clients.AnyAgent {
			out = append(out, a)
		}
	}
	for _, ext := range slices.Sorted(maps.Keys(c.Bots)) {
		out = append(out, c.Bots[ext])
	}
	if c.GitHub != nil {
		for _, rule := range c.GitHub.Automations {
			out = append(out, rule.Agent)
		}
	}
	return out
}

// Client is a client as the reader is shown it: its home left out when it is
// in a project they may not read, and every agent it names that they may not
// read left out of its default, its list, its bots and its automations. The
// machine that hosts the client's surface is shown every agent it names, as
// it routes by them, just as it reads every thread on that surface.
func (s *Seer) Client(c clients.Client) clients.Client {
	if c.Home != nil && !s.Project(c.HomeOf().Project) {
		c.Home = nil
	}
	if machineOf(c, s.who) {
		return c
	}
	if c.DefaultAgent != "" && !s.Agent(c.DefaultAgent) {
		c.DefaultAgent = ""
	}
	c.Agents = s.shownNames(c.Agents)
	c.Bots = s.shownMap(c.Bots)
	if c.GitHub != nil {
		g := *c.GitHub
		g.Automations = nil
		for _, rule := range c.GitHub.Automations {
			if s.Agent(rule.Agent) {
				g.Automations = append(g.Automations, rule)
			}
		}
		c.GitHub = &g
	}
	return c
}

// ClientDefault is who answers what a client raises that names no agent, as
// the reader is shown it (Platform.ClientDefault): nil for nobody, and for an
// agent they may not read, unless they host the client's surface.
func (s *Seer) ClientDefault(c clients.Client) *Nearer {
	d := s.p.ClientDefault(c)
	if d.Agent == "" || d.Agent != Open && !s.Agent(d.Agent) && !machineOf(c, s.who) {
		return nil
	}
	return &d
}

// shownMap is a map to agents, keeping only the entries whose agent the
// reader may read.
func (s *Seer) shownMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, a := range m {
		if s.Agent(a) {
			out[k] = a
		}
	}
	return out
}

// noAgent refuses a name that is no agent the writer may read, in the same
// words whether it lives in a project they may not read or does not exist.
func noAgent(kind error, name string) error {
	return fmt.Errorf("%w: there is no agent called %q", kind, name)
}

// ClientWrittenBy settles the agents a client names as who writes it,
// against old, the record it replaces, nil for a new client.
//
// Every agent it names must be one that exists and that who may read, or a
// name old already holds that who is shown, or auto; any other is refused with
// clients.ErrInvalid, as no agent, whether it lives in a project who may not
// read or does not exist. What old names that who is not shown is kept: its
// default, unless who names another, the agents of its list, unless who
// writes "*", which reaches them too, and its bots and event rules, unless
// who maps the same bot or label, and for a repository the client still
// serves. An agent who is not shown that the client routed to stays one it
// routes to, so a bot or a label kept for it still stands.
func (p *Platform) ClientWrittenBy(ctx context.Context, who auth.Principal, old *clients.Client, c clients.Client) (clients.Client, error) {
	seer := p.Seer(who)
	shown := seer.Agent
	if old != nil && machineOf(*old, who) {
		shown = func(string) bool { return true }
	}
	held := map[string]bool{}
	var hidden []string
	if old != nil {
		for _, a := range agentsNamed(*old) {
			switch {
			case shown(a):
				held[a] = true
			case !slices.Contains(hidden, a):
				hidden = append(hidden, a)
			}
		}
	}
	if err := p.EnsureBuiltins(ctx, who.Tenant); err != nil {
		p.log.Warn("platform: built-in agents", "error", err)
	}
	for _, a := range agentsNamed(c) {
		// Everyone is no agent, nor is auto as written before. Each name is
		// looked up once.
		if held[a] || a == Open || a == legacy.AutoDefault {
			continue
		}
		rev, err := p.Catalog().Get(ctx, who.Tenant, a, 0)
		if err != nil || rev.Spec.Name != a || !seer.Agent(a) {
			return clients.Client{}, noAgent(clients.ErrInvalid, a)
		}
		held[a] = true
	}
	if len(hidden) == 0 {
		return c, nil
	}

	c.Agents = slices.Clone(c.Agents)
	if c.DefaultAgent == "" && old.DefaultAgent != "" && !shown(old.DefaultAgent) {
		c.DefaultAgent = old.DefaultAgent
	}
	if !slices.Contains(c.Agents, clients.AnyAgent) {
		for _, a := range old.Agents {
			if a != clients.AnyAgent && !shown(a) && !slices.Contains(c.Agents, a) {
				c.Agents = append(c.Agents, a)
			}
		}
	}
	for ext, a := range old.Bots {
		if _, mapped := c.Bots[ext]; !mapped && !shown(a) {
			if c.Bots == nil {
				c.Bots = map[string]string{}
			}
			c.Bots[ext] = a
		}
	}
	if old.GitHub != nil {
		for _, rule := range old.GitHub.Automations {
			owner, _, _ := strings.Cut(rule.Repository, "/")
			if !shown(rule.Agent) && c.Serves(owner) {
				if c.GitHub == nil {
					c.GitHub = &clients.GitHubOptions{}
				}
				if !slices.ContainsFunc(c.GitHub.Automations, func(a clients.GitHubAutomation) bool { return a.Name == rule.Name }) {
					c.GitHub.Automations = append(c.GitHub.Automations, rule)
				}
			}
		}
	}
	for _, a := range hidden {
		if !c.Routes(a) {
			c.Agents = append(c.Agents, a)
		}
	}
	return c, nil
}

// ProjectAgents is a project's lists as the reader is shown them, each name
// of an agent they may not read left out. An allow list stays a list, so one
// whose every name is left out reads as an empty one, which lets nothing the
// reader is shown run, as it does.
func (s *Seer) ProjectAgents(a projects.Agents) projects.Agents {
	out := projects.Agents{Enable: s.shownNames(a.Enable), Default: a.Default}
	if a.Allow != nil {
		out.Allow = s.shownNames(a.Allow)
	}
	if out.Default != "" && out.Default != Open && !s.Agent(out.Default) {
		out.Default = ""
	}
	return out
}

// AgentsView is a project's agents as the reader is shown them: its lists
// as ProjectAgents leaves them, what is available there and the agents homed
// there without any agent they may not read, and no resolved default naming
// one. What is available comes from the allow lists, which may name an agent
// homed where the reader does not read.
func (s *Seer) AgentsView(v ProjectAgents) ProjectAgents {
	shown := s.ProjectAgents(projects.Agents{Enable: v.Enable, Allow: v.Allow, Default: v.Default})
	v.Enable, v.Allow, v.Default = shown.Enable, shown.Allow, shown.Default
	if v.Enable == nil {
		v.Enable = []string{}
	}
	v.Available.Names = s.shownNames(v.Available.Names)
	if v.Available.Names == nil {
		v.Available.Names = []string{}
	}
	v.Homes = s.shownNames(v.Homes)
	if v.Homes == nil {
		v.Homes = []string{}
	}
	if d := v.DefaultResolved; d != nil && d.Agent != Open && !s.Agent(d.Agent) {
		v.DefaultResolved = nil
	}
	return v
}

// Change is a project's change as the reader is shown it: its record before
// and after with their lists as ProjectAgents and Sources leave them, a
// channel before and after as Seer.Channel leaves it, and the agent a
// change of home is about left out when they may not read it.
func (s *Seer) Change(c projects.Change) projects.Change {
	for _, pr := range []**projects.Project{&c.Before, &c.After} {
		if *pr != nil {
			shown := s.ProjectOrigin(**pr)
			shown.Agents = s.ProjectAgents(shown.Agents)
			shown.Knowledge = s.Sources(shown.Knowledge)
			shown.Skills = projects.BriefSkills(shown.Skills)
			*pr = &shown
		}
	}
	if c.Channel != nil {
		ch := *c.Channel
		for _, cr := range []**projects.Channel{&ch.Before, &ch.After} {
			if *cr != nil {
				shown := s.Channel(**cr)
				*cr = &shown
			}
		}
		c.Channel = &ch
	}
	if c.Agent != "" && !s.Agent(c.Agent) {
		c.Agent = ""
	}
	return c
}

// ProjectAgentsWrittenBy settles the lists who writes to a project against
// what the project holds. Every name in them must be an agent that exists
// and that who may read; any other is refused as no agent, in the words
// SetProjectAgents uses for one that does not exist. The names in its allow
// list that who is not shown are kept, as a change keeps what its writer was
// not shown. They let nothing run here or below while those agents live
// where they do: only an owner writes the lists, an owner here owns every
// project below, and so every agent that lives below is one who reads. They
// would if one came to live below. An enable entry or a default never names
// an agent who may not read: an agent that lives in a project is never
// enabled (projects' checkAgents), and a default is available where it is
// set, so its agent lives on this project's chain, which who reads.
func (p *Platform) ProjectAgentsWrittenBy(ctx context.Context, who auth.Principal, project string, in AgentsInput) (AgentsInput, error) {
	seer := p.Seer(who)
	if err := p.EnsureBuiltins(ctx, who.Tenant); err != nil {
		p.log.Warn("platform: built-in agents", "error", err)
	}
	for _, n := range slices.Concat(in.Enable, in.Allow, []string{in.Default}) {
		if n == "" || n == projects.Everyone || n == legacy.AutoDefault {
			continue
		}
		if _, err := p.Catalog().Get(ctx, who.Tenant, n, 0); err != nil || !seer.Agent(n) {
			return AgentsInput{}, noAgent(projects.ErrInvalid, n)
		}
	}
	pr, ok := p.Projects.Tree(who.Tenant).Get(projects.NameOf(project))
	if !ok || in.Allow == nil {
		return in, nil
	}
	in.Allow = slices.Clone(in.Allow)
	for _, a := range pr.Agents.Allow {
		if _, err := p.Catalog().Get(ctx, who.Tenant, a, 0); err == nil && !seer.Agent(a) {
			in.Allow = append(in.Allow, a)
		}
	}
	return in, nil
}

// Settings is the workspace's settings as the reader is shown them: a title
// or memory agent they may not read is left out, as if none were set.
func (s *Seer) Settings(st Settings) Settings {
	if st.TitleAgent != "" && !s.Agent(st.TitleAgent) {
		st.TitleAgent = ""
	}
	if st.MemoryAgent != "" && !s.Agent(st.MemoryAgent) {
		st.MemoryAgent = ""
	}
	if st.TriageAgent != "" && !s.Agent(st.TriageAgent) {
		st.TriageAgent = ""
	}
	if len(st.Events) > 0 {
		events := make(map[string]EventSetting, len(st.Events))
		for k, v := range st.Events {
			if v.Agent != "" && !s.Agent(v.Agent) {
				v.Agent = ""
			}
			events[k] = v
		}
		st.Events = events
	}
	return st
}

// SetSettingsBy replaces a workspace's settings as who writes them. A title
// or memory agent who may not read is refused as one that does not exist,
// and one they are not shown is kept when they name none in its place. A
// model policy an agent they may not read runs on is not removed, and the
// refusal does not name it.
func (p *Platform) SetSettingsBy(ctx context.Context, who auth.Principal, next Settings) error {
	seer := p.Seer(who)
	for _, name := range []string{next.TitleAgent, next.MemoryAgent, next.TriageAgent} {
		if name == "" {
			continue
		}
		if _, err := p.Catalog().Get(ctx, who.Tenant, name, 0); err != nil || !seer.Agent(name) {
			return fmt.Errorf("%w: %q", ErrNoBaseline, name)
		}
	}
	stored := p.Settings(who.Tenant)
	// The router has a route of its own, which takes clients:write
	// (SetRouter): a person's settings write keeps it as it is.
	next.Router = stored.Router
	if next.TitleAgent == "" && !seer.Agent(stored.TitleAgent) {
		next.TitleAgent = stored.TitleAgent
	}
	if next.MemoryAgent == "" && !seer.Agent(stored.MemoryAgent) {
		next.MemoryAgent = stored.MemoryAgent
	}
	if next.TriageAgent == "" && !seer.Agent(stored.TriageAgent) {
		next.TriageAgent = stored.TriageAgent
	}
	// An event's agent is held to the same: one the writer may not read is
	// refused, and one they are not shown is kept when they name none.
	if next.Events != nil {
		events := make(map[string]EventSetting, len(next.Events))
		for k, v := range next.Events {
			if v.Agent != "" {
				if _, err := p.Catalog().Get(ctx, who.Tenant, v.Agent, 0); err != nil || !seer.Agent(v.Agent) {
					return fmt.Errorf("%w: %q", ErrNoBaseline, v.Agent)
				}
			} else if held := stored.Events[k].Agent; held != "" && !seer.Agent(held) {
				v.Agent = held
			}
			events[k] = v
		}
		next.Events = events
	}
	// A writer who cannot see an assigned agent cannot change its requirements.
	if next.AutomationRules != nil {
		rules := *next.AutomationRules
		if next.TitleAgent == stored.TitleAgent && stored.TitleAgent != "" && !seer.Agent(stored.TitleAgent) {
			rules.Title = stored.AutomationRules.forHook(hookTitle)
		}
		if next.MemoryAgent == stored.MemoryAgent && stored.MemoryAgent != "" && !seer.Agent(stored.MemoryAgent) {
			rules.Memory = stored.AutomationRules.forHook(hookMemory)
		}
		if next.TriageAgent == stored.TriageAgent && stored.TriageAgent != "" && !seer.Agent(stored.TriageAgent) {
			rules.Triage = stored.AutomationRules.forHook(hookTriage)
		}
		next.AutomationRules = &rules
	}
	return p.setSettings(ctx, who.Tenant, next, seer.Agent)
}

// tagTool is how an approval names the calls to one agent a spec may call:
// "tag_<agent>". No tool has that name any more; the agent tool holds the
// calls to that agent (heldCallee).
const tagTool = legacy.TagToolPrefix

// Revision is an agent's revision as the reader is shown it: every agent they
// may not read left out of the agents it may call (access.spawn), and the
// approval of a call to one left out of its approvals, and who may approve
// (approvers, self_approval) too when every approval is. When anything is left
// out, its hash is the hash of what is shown, so it confirms no guess at what
// is not.
func (s *Seer) Revision(rev wire.Revision) wire.Revision {
	rev = revisionShown(rev, s.Agent)
	sources := slices.DeleteFunc(slices.Clone(rev.Spec.Sources), func(src wire.Source) bool { return !s.p.SourceVisible(s.who, src.Name) })
	if len(sources) != len(rev.Spec.Sources) {
		rev = rev.Clone()
		rev.Spec.Sources = sources
		rev.Hash = rev.Spec.Hash()
	}
	return rev
}

// revisionShown is a revision with every agent that shown does not keep left
// out of its spawn list and its approvals, hashed as Seer.Revision says.
func revisionShown(rev wire.Revision, shown func(string) bool) wire.Revision {
	spawn := rev.Spec.Access.Spawn
	if spawn != nil {
		spawn = slices.DeleteFunc(slices.Clone(spawn), func(a string) bool { return !shown(a) })
	}
	approvals := slices.DeleteFunc(slices.Clone(rev.Spec.Approvals), func(t string) bool {
		a, isCall := strings.CutPrefix(t, tagTool)
		return isCall && !shown(a)
	})
	workflows := slices.DeleteFunc(slices.Clone(rev.Spec.Workflows), func(w orchestration.Workflow) bool { return !workflowVisible(w, shown) })
	if len(spawn) == len(rev.Spec.Access.Spawn) && len(approvals) == len(rev.Spec.Approvals) && len(workflows) == len(rev.Spec.Workflows) {
		return rev
	}
	hideWorkflowTool := len(workflows) == 0 && len(rev.Spec.Workflows) > 0
	rev = rev.Clone()
	rev.Spec.Access.Spawn, rev.Spec.Approvals, rev.Spec.Workflows = spawn, approvals, workflows
	if hideWorkflowTool {
		// A workflow grant is meaningful only together with its definitions.
		rev.Spec.Tools = removeWorkflowTool(rev.Spec.Tools)
		rev.Spec.Approvals = removeWorkflowTool(rev.Spec.Approvals)
	}
	if len(rev.Spec.Access.Spawn) == 0 {
		rev.Spec.Access.Spawn = nil
	}
	if len(rev.Spec.Approvals) == 0 {
		// Who may approve applies only to approvals, so with every one left
		// out it is left out too, as a spec with none reads.
		rev.Spec.Approvals, rev.Spec.Approvers, rev.Spec.SelfApproval = nil, nil, false
	}
	rev.Hash = rev.Spec.Hash()
	return rev
}

func workflowVisible(w orchestration.Workflow, shown func(string) bool) bool {
	if w.Swarm != nil {
		return !slices.ContainsFunc(w.Swarm.Members, func(agent string) bool { return !shown(agent) })
	}
	return !slices.ContainsFunc(w.Graph, func(n orchestration.Node) bool { return !shown(n.Agent) })
}

func removeWorkflowTool(names []string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return name == orchestration.ToolName })
}

// Revisions is Revision of each.
func (s *Seer) Revisions(revs []wire.Revision) []wire.Revision {
	out := make([]wire.Revision, len(revs))
	for i, rev := range revs {
		out[i] = s.Revision(rev)
	}
	return out
}

// SpecWrittenBy settles the agents a spec may call as who writes it, against
// old, the revision it replaces, nil for a new agent.
//
// Every agent its spawn list names must be one that exists and that who may
// read, or one old already names that who is shown; any other is refused
// with wire.ErrInvalidAgent, as no agent, whether it lives in a project who
// may not read or does not exist. The spec as written must then hold on its
// own, so an approval of a call to an agent who may not read is refused as
// one of a call the spec does not grant, as it is for an agent that does
// not exist. What old names that who is not shown is kept: those agents in
// its spawn list, and the approvals of calls to them, and who may approve
// (approvers and self_approval) when who was shown none of the approvals or
// wrote none, unless the spec written names approvers or self_approval of
// its own. The spec as kept is validated again.
func (p *Platform) SpecWrittenBy(ctx context.Context, who auth.Principal, old *wire.Revision, spec wire.AgentSpec) (wire.AgentSpec, error) {
	// A chain read back with a provider name since renamed is written with
	// the new one.
	spec = p.readChain(who.Tenant, spec)
	// An editor can retain unread references already present, but cannot probe
	// or newly grant a source they cannot read.
	sources := slices.Clone(spec.Sources)
	for _, src := range sources {
		previously := old != nil && slices.ContainsFunc(old.Spec.Sources, func(prior wire.Source) bool { return reflect.DeepEqual(prior, src) })
		if !previously && !p.SourceVisible(who, src.Name) {
			return wire.AgentSpec{}, knowledge.ErrNotFound
		}
	}
	if old != nil {
		for _, src := range old.Spec.Sources {
			if !p.SourceVisible(who, src.Name) && !slices.ContainsFunc(sources, func(candidate wire.Source) bool { return reflect.DeepEqual(candidate, src) }) {
				sources = append(sources, src)
			}
		}
	}
	spec.Sources = sources

	seer := p.Seer(who)
	shown := map[string]bool{}
	var hidden []string
	if old != nil {
		for _, a := range old.Spec.Access.Spawn {
			if seer.Agent(a) {
				shown[a] = true
			} else {
				hidden = append(hidden, a)
			}
		}
	}
	if err := p.EnsureBuiltins(ctx, who.Tenant); err != nil {
		p.log.Warn("platform: built-in agents", "error", err)
	}
	for _, written := range spec.Access.Spawn {
		a := wire.NormalizeName(written)
		if shown[a] {
			continue
		}
		if _, err := p.Catalog().Get(ctx, who.Tenant, a, 0); err != nil || !seer.Agent(a) {
			return wire.AgentSpec{}, noAgent(wire.ErrInvalidAgent, written)
		}
		shown[a] = true
	}
	if err := spec.Normalize().ValidateWith(p.agentProviders(who.Tenant)); err != nil {
		return wire.AgentSpec{}, err
	}
	if err := p.checkChosenModels(who.Tenant, spec.Normalize()); err != nil {
		return wire.AgentSpec{}, err
	}
	if len(hidden) == 0 {
		return spec, nil
	}
	shownNone := len(old.Spec.Approvals) > 0 && len(revisionShown(*old, seer.Agent).Spec.Approvals) == 0
	writtenNone := len(spec.Approvals) == 0
	spec = spec.Clone()
	spec.Access.Spawn = append(spec.Access.Spawn, hidden...)
	kept := false
	for _, w := range old.Spec.Workflows {
		if workflowVisible(w, seer.Agent) {
			continue
		}
		if slices.ContainsFunc(spec.Workflows, func(candidate orchestration.Workflow) bool { return candidate.Name == w.Name }) {
			return wire.AgentSpec{}, fmt.Errorf("%w: workflow name is unavailable", wire.ErrInvalidAgent)
		}
		spec.Workflows = append(spec.Workflows, w)
		if !slices.Contains(spec.Tools, orchestration.ToolName) {
			spec.Tools = append(spec.Tools, orchestration.ToolName)
		}
		if slices.Contains(old.Spec.Approvals, orchestration.ToolName) && !slices.Contains(spec.Approvals, orchestration.ToolName) {
			spec.Approvals = append(spec.Approvals, orchestration.ToolName)
			kept = true
		}
	}
	for _, t := range old.Spec.Approvals {
		if a, isCall := strings.CutPrefix(t, tagTool); isCall && slices.Contains(hidden, a) && !slices.Contains(spec.Approvals, t) {
			spec.Approvals = append(spec.Approvals, t)
			kept = true
		}
	}
	// Who may approve guards the approvals kept too. When who was shown
	// none of it (every approval was left out, Seer.Revision), or wrote no
	// approvals, which leaves them none to name it with, a spec written with
	// no approvers and no self_approval keeps the old ones, so a kept
	// approval is never opened to anyone by a write that could not see it.
	if kept && (shownNone || writtenNone) && len(spec.Approvers) == 0 && !spec.SelfApproval {
		spec.Approvers, spec.SelfApproval = slices.Clone(old.Spec.Approvers), old.Spec.SelfApproval
	}
	// The spec as written held on its own; the spec as kept must too.
	if err := spec.Normalize().ValidateWith(p.agentProviders(who.Tenant)); err != nil {
		return wire.AgentSpec{}, err
	}
	return spec, nil
}

// agentProviders are the providers an agent's spec may name in tenant's
// workspace: those the deployment declares, the workspace's own, a model
// policy, and the kinds an administrator may enable (anthropic, google,
// openai), which an agent may name before one is: it runs once one is
// (resolveModel). orchestration's offline counts only when the platform is not held
// to configured models (Config.ConfiguredModelsOnly).
func (p *Platform) agentProviders(tenant string) []string {
	s := p.Settings(tenant)
	s.ModelProviders = slices.DeleteFunc(s.ModelProviders, func(m ModelProvider) bool { return m.Disabled })
	return p.providersIn(s)
}

// providersIn is the provider names a workspace recognizes, including
// disabled providers whose names still refer to their stored setup.
func (p *Platform) providersIn(s Settings) []string {
	out := append([]string{PolicyProvider}, p.cfg.Ext.ProviderNames()...)
	out = append(out, ModelProviderKinds()...)
	if !p.cfg.ConfiguredModelsOnly {
		out = append(out, wire.KnownProviders()...)
	}
	for _, m := range s.ModelProviders {
		out = append(out, m.Name)
	}
	return out
}

// modelNames are the providers a model policy or routing may name in
// tenant's workspace: agentProviders without the policy provider.
func (p *Platform) modelNames(tenant string) []string {
	return slices.DeleteFunc(p.agentProviders(tenant), func(n string) bool { return n == PolicyProvider })
}

// CallPolicy is an agent's call policy as the reader is shown it: every agent
// they may not read left out of the callers it admits and of those it
// trusts. A list stays a list, so one whose every name is left out reads as
// an empty one, which admits or trusts no agent the reader is shown, as it
// does.
func (s *Seer) CallPolicy(pol callpolicy.Policy) callpolicy.Policy {
	pol.Allow, pol.Trusted = s.shownNames(pol.Allow), s.shownNames(pol.Trusted)
	return pol
}

// SetCallPolicyBy is SetCallPolicy as who writes it. An agent who may not
// read is refused in the words for one that is not an agent. The callers in
// the stored policy that who is not shown are kept in its lists while the
// written policy still has them: in allow while it admits only the agents
// it lists, and in trusted while it holds every caller it does not trust. A
// policy that admits anyone, or no one, reaches them too.
func (p *Platform) SetCallPolicyBy(ctx context.Context, who auth.Principal, agent string, pol callpolicy.Policy, expected *callpolicy.Policy) (callpolicy.Policy, error) {
	if _, err := p.Catalog().Get(ctx, who.Tenant, agent, 0); err != nil {
		return callpolicy.Policy{}, err
	}
	seer := p.Seer(who)
	agent, err := p.currentAgent(who.Tenant, agent)
	if err != nil {
		return callpolicy.Policy{}, err
	}
	pol.Agent = agent
	written := pol.Normalize()
	if err := written.ValidateShape(func(name string) bool {
		_, err := p.Catalog().Get(ctx, who.Tenant, name, 0)
		return err == nil && seer.Agent(name)
	}); err != nil {
		return callpolicy.Policy{}, err
	}
	// What who was not shown is read and kept under the store's lock, and
	// counts toward no limit they are told of (callpolicy.PutKeeping).
	// A kept caller that no longer exists is not kept, as it would not be
	// shown to anyone.
	// Which stored names are hidden is read before the lock, so the
	// registry is not read under it but for a name stored since.
	hiddenName := map[string]bool{}
	isHidden := func(a string) bool {
		h, known := hiddenName[a]
		if !known {
			_, err := p.Catalog().Get(ctx, who.Tenant, a, 0)
			h = err == nil && !seer.Agent(a)
			hiddenName[a] = h
		}
		return h
	}
	before, _, err := p.CallPolicies.Get(who.Tenant, agent)
	if err != nil {
		return callpolicy.Policy{}, err
	}
	for _, a := range slices.Concat(before.Allow, before.Trusted) {
		isHidden(a)
	}
	hiddenOf := func(names []string) []string {
		var out []string
		for _, a := range names {
			if isHidden(a) {
				out = append(out, a)
			}
		}
		return out
	}
	known := func(name string) bool {
		_, err := p.Catalog().Get(ctx, who.Tenant, name, 0)
		return err == nil
	}
	return p.CallPolicies.PutKeepingAt(who.Tenant, written, expected, known, func(stored callpolicy.Policy) ([]string, []string) {
		return hiddenOf(stored.Allow), hiddenOf(stored.Trusted)
	}, who.Subject, p.now())
}

// threadAgents is which agents the reader is shown in a thread: every one to
// the machine that hosts the surface the thread is on, which routes by them
// as it does by its client's, and otherwise the ones they may read.
func (s *Seer) threadAgents(th threads.Thread) func(string) bool {
	if th.Surface != nil && s.hosting(th.Surface.Client) {
		return func(string) bool { return true }
	}
	return s.Agent
}

// Thread is a thread's record as the reader is shown it: a default naming an
// agent they may not read left out, as if none were set, and every such
// agent left out of its participants unless it answered there. One that
// answered is named by its runs, which the reader reads.
func (s *Seer) Thread(th threads.Thread) threads.Thread {
	if th.Fork != nil && th.Fork.Sources != nil {
		f := *th.Fork
		names := slices.DeleteFunc(slices.Clone(*f.Sources), func(name string) bool { return !s.p.SourceVisible(s.who, name) })
		if names == nil {
			names = []string{}
		}
		f.Sources = &names
		th.Fork = &f
	}
	shown := s.participantShown(th)
	if th.Default != "" && !s.threadAgents(th)(th.Default) {
		th.Default = ""
	}
	// A selected agent the reader may not read is left out, as if not
	// selected, and a mode means nothing with fewer than two.
	th.Agents = slices.DeleteFunc(slices.Clone(th.Agents), func(a string) bool { return !s.threadAgents(th)(a) })
	if len(th.Agents) == 0 {
		th.Agents = nil
	}
	if len(th.Agents) < 2 {
		th.Mode = ""
	}
	th.Participants = slices.DeleteFunc(slices.Clone(th.Participants), func(pt threads.Participant) bool {
		return pt.Kind == threads.Agent && !shown(pt.Name)
	})
	return th
}

// participantShown is which agent participants of a thread the reader is
// shown: the agents threadAgents shows, and any agent that answered a turn
// there, since the turn names it. The thread's runs are read only when a
// participant is not otherwise shown.
func (s *Seer) participantShown(th threads.Thread) func(string) bool {
	shown := s.threadAgents(th)
	var answered map[string]bool
	return func(agent string) bool {
		if shown(agent) {
			return true
		}
		if answered == nil {
			answered = s.answeredIn(th)
		}
		return answered[agent]
	}
}

// participantShownNow is participantShown with the thread's runs read now,
// so it reads nothing more when asked, as under another store's lock.
func (s *Seer) participantShownNow(th threads.Thread) func(string) bool {
	shown, answered := s.threadAgents(th), s.answeredIn(th)
	return func(agent string) bool { return shown(agent) || answered[agent] }
}

// answeredIn is the agents that answered a turn in a thread.
func (s *Seer) answeredIn(th threads.Thread) map[string]bool {
	answered := map[string]bool{}
	turns, _ := s.p.Runs.Conversation(s.who.Tenant, th.ID)
	for _, r := range turns {
		answered[r.Agent] = true
	}
	return answered
}

// mentions are a message's tags as the reader is shown them: a tag of an
// agent they may not read that started nothing reads as one that names no
// one, as tagging an agent that does not exist does (threads.NoOne). A tag
// that started a run is kept: the run, in the same thread, names its agent.
func mentions(ms []threads.Mention, shown func(string) bool) []threads.Mention {
	if ms == nil {
		return nil
	}
	out := slices.Clone(ms)
	for i, m := range out {
		if m.Kind == threads.Agent && m.Run == "" && !shown(m.Name) {
			out[i] = threads.NoOne(m.Name)
		}
	}
	return out
}

// Turns is a page of a thread's turns as the reader is shown them: each
// message's tags as mentions leaves them. A run is what happened, and names
// the agent that ran it.
func (s *Seer) Turns(th threads.Thread, turns []ThreadTurn) []ThreadTurn {
	shown := s.threadAgents(th)
	out := make([]ThreadTurn, len(turns))
	for i, t := range turns {
		if t.Run != nil {
			// A snapshot answers from what it has read; one that holds its
			// reads back asks afresh, as each run is shown on its own.
			var run runs.Run
			if s.records != nil && s.held == nil {
				run = s.shownRun(*t.Run)
			} else {
				run = s.p.ShownRunAs(s.who, *t.Run)
			}
			t.Run = &run
		}
		if t.Message != nil {
			m := *t.Message
			m.Mentions = mentions(m.Mentions, shown)
			t.Message = &m
		}
		out[i] = t
	}
	return out
}

// Posted is what a message did as its poster is shown it: the thread as
// Thread leaves it, and its tags, refused ones included, as mentions leaves
// them.
func (s *Seer) Posted(posted Posted) Posted {
	shown := s.threadAgents(posted.Thread)
	posted.Thread = s.Thread(posted.Thread)
	posted.Message.Mentions = mentions(posted.Message.Mentions, shown)
	posted.Refused = mentions(posted.Refused, shown)
	return posted
}

// DefaultForAs is DefaultFor as the reader is shown it: a default nearer
// than the project that names an agent they may not read is passed over, as
// if unset (placeSeen), so who answers reads exactly as it would were that
// default not set, as it is for them when they post.
func (p *Platform) DefaultForAs(who auth.Principal, id, project, channel string) (threads.Default, string, error) {
	th := threads.Thread{Project: projects.NameOf(project), Channel: cmp.Or(channel, projects.General)}
	if id != "" {
		var err error
		if th, err = p.ThreadRecord(who.Tenant, id); err != nil {
			return threads.Default{}, "", err
		}
	}
	d, unavailable := p.defaultOf(who.Tenant, th, p.Seer(who).threadAgents(th))
	return d, unavailable, nil
}

// Channel is a channel as the reader is shown it: a default naming an agent
// they may not read left out, as if none were set. The machine that hosts
// the client its Slack channel is bound to is shown it, as it is a thread's
// there.
func (s *Seer) Channel(c projects.Channel) projects.Channel {
	if c.Default != "" && c.Default != Open && !s.channelAgents(c)(c.Default) {
		c.Default = ""
	}
	return c
}

// channelAgents is which agents the reader is shown in a channel, as
// threadAgents is for a thread.
func (s *Seer) channelAgents(c projects.Channel) func(string) bool {
	if c.Slack != nil && s.hosting(c.Slack.Client) {
		return func(string) bool { return true }
	}
	return s.Agent
}

// maxMerges bounds how many times ReviseBy merges again after another
// revision lands between its read and its write.
const maxMerges = 3

// ReviseBy revises an agent as who writes it, its spawn list settled by
// SpecWrittenBy against the latest revision. That revision is the one the
// write expects, so a hidden entry another writer adds between the read and
// the write is never lost: with expectedRev set, the write is refused
// (wire.ErrConflict) unless it is the latest, as for any revision; with
// expectedRev 0, which takes whatever is latest, the spec is merged again
// with the newer one.
func (p *Platform) ReviseBy(ctx context.Context, who auth.Principal, spec wire.AgentSpec, expectedRev int) (wire.Revision, error) {
	unlock, err := p.lockSetupRevision(who.Tenant, spec.Name)
	if err != nil {
		return wire.Revision{}, err
	}
	defer unlock()
	p.skillDefaultsMu.Lock()
	defer p.skillDefaultsMu.Unlock()
	for merges := 0; ; merges++ {
		old, err := p.Catalog().Get(ctx, who.Tenant, spec.Name, 0)
		if err != nil {
			return wire.Revision{}, err
		}
		kept, err := p.SpecWrittenBy(ctx, who, &old, spec)
		if err != nil {
			return wire.Revision{}, err
		}
		expect := expectedRev
		if expect == 0 {
			expect = old.Rev
		}
		if !old.Spec.SameContent(kept) {
			if _, err := p.checkAgentEvals(ctx, who.Tenant, old.Spec, kept); err != nil {
				return wire.Revision{}, err
			}
		}
		rev, err := p.Agents.Revise(ctx, who.Tenant, kept, expect, who.Subject)
		if expectedRev == 0 && errors.Is(err, wire.ErrConflict) && merges < maxMerges {
			continue
		}
		return rev, err
	}
}

// ProjectOrigin is a project with what is said of where it came from as the
// reader is shown it: lineage identities are left out when the source project
// is hidden, and so is which of its members an outside place gave it, which
// is the platform's own bookkeeping.
func (s *Seer) ProjectOrigin(pr projects.Project) projects.Project {
	if pr.MadeFor != nil {
		place := *pr.MadeFor
		place.People = nil
		pr.MadeFor = &place
	}
	if pr.Fork == nil {
		return pr
	}
	origin := *pr.Fork
	if !s.Project(origin.Source) {
		origin.Source = ""
		origin.By = ""
	} else {
		origin.By = s.p.Names(s.who.Tenant).Key(origin.By)
	}
	pr.Fork = &origin
	return pr
}
