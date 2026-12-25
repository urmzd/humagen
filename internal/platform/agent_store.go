package platform

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/join"
)

// Built-in is the platform's own agents as one package a workspace takes what
// it wants from: the coordinator, which answers when nobody is named and is
// the one agent a workspace needs, the helpers recommended with it, which
// keep the workspace in order, and the rest, each added when it is wanted
// (StoreAgent.Part). A workspace that wants others makes its own and installs
// none. The API still calls the package a store's.
//
// Whether it is installed is never stored: it is installed while any of its
// agents is in the workspace, not retired. An agent records the version it
// started from (wire.PackageBase), a newer version shows as an update to
// take or leave, and Reset returns it to its base. Installing adds what the
// workspace lacks and removing retires all of it; EnsureBuiltins only keeps
// an installed, platform-written agent at the current version, unless the
// deployment starts every workspace with the coordinator and what is
// recommended with it (Config.PreinstallBuiltins).

// ErrStoreConflict reports a store change the workspace's agents stand in
// the way of: a name one of its own agents holds, or an agent changed in the
// workspace that removing would retire. The message names them.
var ErrStoreConflict = errors.New("platform: store conflict")

// builtinWas are the packages Built-in took in, by the names older
// workspaces, scripts and links know them by, without their humagen/.
// Installing or opening one answers with Built-in; removing one is refused,
// since Built-in holds more.
var builtinWas = []string{"core", "review", "code"}

const (
	builtinTitle = "Built-in"
	// storeTitle is the console's page that adds and removes them.
	storeTitle         = "Agent Store"
	builtinDescription = "Humagen's own agents: a coordinator that answers and brings in the others, helpers that keep the workspace in order, and agents for writing, analysis, code and reviews."
)

// The parts an agent of Built-in plays in a workspace.
const (
	// PartCoordinator is the entry agent: it answers when nobody is named,
	// brings in the others and helps set up the rest. It is the one agent a
	// workspace needs.
	PartCoordinator = "coordinator"
	// PartRecommended are the agents the platform keeps a workspace in order
	// through: upkeep, and a look at approvals before a person's.
	PartRecommended = "recommended"
	// PartOptional are the rest, added when their work is wanted.
	PartOptional = "optional"
)

// builtinPart is the part one of the platform's agents plays.
func (p *Platform) builtinPart(agent string) string {
	switch agent {
	case p.cfg.EntryAgent:
		return PartCoordinator
	case BuiltinHousekeeper, BuiltinApprover:
		return PartRecommended
	}
	return PartOptional
}

// gives completes "add it from the Agent Store to ...", for an agent by the name it
// has now.
func (p *Platform) gives(agent string) string {
	switch agent {
	case p.cfg.EntryAgent:
		return "to have an agent that answers when nobody is named and brings in the others"
	case BuiltinWriter:
		return "to write documents, reports and tables"
	case BuiltinAnalyst:
		return "to answer questions about runs, failures, speed and spend"
	case BuiltinSecurityReviewer, BuiltinArchitectReviewer, BuiltinQAReviewer:
		return "to have a specialist check code"
	case BuiltinSkillRunner:
		return "to run skills that load when needed"
	case BuiltinApprover:
		return "to have an agent look at approvals before a person does"
	case BuiltinHousekeeper:
		return "to keep memory, summaries and alerts in order"
	}
	return "to write, test and review code"
}

// StorePackage is a package of agents as a workspace has it.
type StorePackage struct {
	// Name is the package's name, the one its agents record (built-in).
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Version is the package's current version. An agent records its own
	// (wire.PackageBase), so a change to one offers an update of that one.
	Version string `json:"version"`
	// Installed is true while any of its agents is in the workspace.
	Installed bool         `json:"installed"`
	Agents    []StoreAgent `json:"agents"`
	// Missing names the agents installing would add: those not in the
	// workspace, or retired. A taken name is never missing.
	Missing []string `json:"missing"`
}

// StoreAgent is one agent of a package, as the workspace has it.
type StoreAgent struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Part is what it is for in a workspace: the coordinator, recommended
	// with it, or optional.
	Part string `json:"part"`
	// Installed: the workspace has it, from this package.
	Installed bool `json:"installed"`
	// Customized: someone in the workspace changed it since the platform
	// last wrote it. Removing the package retires it with its changes,
	// which stay in its history.
	Customized bool `json:"customized"`
	// UpdateAvailable: a customized agent based on an older version.
	UpdateAvailable bool `json:"update_available"`
	// Taken: one of the workspace's own agents, or a person's handle, holds
	// the name. It stays theirs, and installing adds the package without
	// this agent.
	Taken bool `json:"taken"`

	// What follows is what installing grants the agent, read from the package
	// with this workspace's model choices. It is never read from an installed revision, so a
	// listing shows nothing a reader of agents could not already see. An
	// installed agent someone changed may differ: its own page says what it
	// has now.

	// ModelIssue explains why the workspace has no compatible model.
	ModelIssue string `json:"model_issue,omitempty"`
	// Provider and Model are the model it runs on, and Fallbacks the models
	// tried in order when that one fails.
	Provider  string          `json:"provider"`
	Model     string          `json:"model"`
	Fallbacks []wire.ModelRef `json:"fallbacks"`
	// Tools are the tools it is granted, as its spec names them. A tool
	// group is one name (wire.MCPGroupPrefix).
	Tools []string `json:"tools"`
	// ToolEffects is what each of Tools does, by its name.
	ToolEffects map[string]ToolEffect `json:"tool_effects"`
	// Access.Spawn names the agents it may call.
	Access wire.Access `json:"access"`
	// Connectors are the surfaces whose connection its tools act through
	// (github, slack), sorted. A tool works only once the workspace has
	// connected one.
	Connectors []string `json:"connectors"`
	// ToolServers are the tool servers its tool groups name, sorted.
	ToolServers []string `json:"tool_servers"`
}

// ToolEffect is what a tool can do, in the one word a list of tools is
// grouped by.
type ToolEffect string

const (
	// ToolReads only reads: a call changes nothing.
	ToolReads ToolEffect = "read"
	// ToolWrites creates or changes something.
	ToolWrites ToolEffect = "write"
	// ToolDestructive can change what a later call cannot put back: it runs
	// commands, or acts outside the workspace.
	ToolDestructive ToolEffect = "destructive"
)

// toolEffect is what the tool an agent is granted as name does, as the
// registry declares it (SystemTool.ReadOnly, SystemTool.Destructive), never
// read from its name. A tool group is what its grant admits, and a tool the
// registry does not hold is one that writes, so nothing is called safer than
// it is known to be.
func (p *Platform) toolEffect(name string) ToolEffect {
	if g, ok, err := wire.ParseMCPGrant(name); ok {
		if err == nil && !g.Write {
			return ToolReads
		}
		return ToolWrites
	}
	t, _ := p.runTool(name)
	switch {
	case t.Destructive:
		return ToolDestructive
	case t.ReadOnly:
		return ToolReads
	}
	return ToolWrites
}

// StoreInstall is what installing a package did.
type StoreInstall struct {
	Package StorePackage `json:"package"`
	// Added names the agents installing created or restored: none when the
	// workspace had them all.
	Added []string `json:"added"`
}

// StoreRemoval is what removing a package did.
type StoreRemoval struct {
	Package StorePackage `json:"package"`
	// Retired names the agents removing retired. Their history and pinned
	// revisions stay readable.
	Retired []string `json:"retired"`
	// Customized names those of them that had changes made in the
	// workspace, retired because the removal was forced.
	Customized []string `json:"customized"`
}

// packageNamed reports whether a person's name for the package is Built-in,
// and whether it is the name of one it took in.
func packageNamed(name string) (named, was bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	was = slices.Contains(builtinWas, strings.TrimPrefix(name, "humagen/"))
	return was || name == BuiltinPackage || name == "builtin", was
}

// storePackage is the current specs of the package a person calls name, and
// why any of them has no model here. A package this server ships no agents
// for (no built-in agents here) is not found.
func (p *Platform) storePackage(tenant, name string) ([]wire.AgentSpec, map[string]string, error) {
	if named, _ := packageNamed(name); named {
		specs, blocked, err := p.packageSpecs(tenant)
		if err != nil {
			return nil, nil, err
		}
		if len(specs) > 0 {
			return specs, blocked, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: there is no package %q", wire.ErrNotFound, strings.TrimSpace(name))
}

// packageSpecs are workspaceSpecs in the order a person reads them: the entry
// agent, which brings in the others, leads.
func (p *Platform) packageSpecs(tenant string) ([]wire.AgentSpec, map[string]string, error) {
	specs, blocked, err := p.workspaceSpecs(tenant)
	slices.SortStableFunc(specs, func(a, b wire.AgentSpec) int {
		return cmp.Compare(btoi(b.Name == p.cfg.EntryAgent), btoi(a.Name == p.cfg.EntryAgent))
	})
	return specs, blocked, err
}

// packageVersion is Built-in's version: the hash of its agents' versions.
func (p *Platform) packageVersion() string {
	return specVersion(p.builtinSpecs()...)
}

// storeAgent is one package agent as tenant has it, and the revision it is
// at when the workspace has it.
func (p *Platform) storeAgent(ctx context.Context, tenant string, spec wire.AgentSpec) (StoreAgent, wire.Revision, error) {
	a := StoreAgent{Name: spec.Name, Description: spec.Description, Part: p.builtinPart(spec.Name)}
	a.uses(spec)
	for _, tool := range a.Tools {
		a.ToolEffects[tool] = p.toolEffect(tool)
	}
	have, err := p.Catalog().Get(ctx, tenant, spec.Name, 0)
	switch {
	case errors.Is(err, wire.ErrNotFound):
		a.Taken = p.checkTag(tenant, spec.Name) != nil
		return a, wire.Revision{}, nil
	case err != nil:
		return a, wire.Revision{}, err
	}
	owns, err := p.ownsBuiltin(ctx, tenant, have)
	if err != nil {
		return a, wire.Revision{}, err
	}
	if !owns {
		a.Taken = true
		return a, have, nil
	}
	r := p.PackageRevision(have)
	a.Installed, a.Customized, a.UpdateAvailable = true, r.Customized, r.UpdateAvailable
	return a, have, nil
}

// uses fills what the agent is granted from the spec its package ships. The
// connectors and tool servers are worked out from its tools, not kept beside
// the package, so the spec stays the one place that says what an agent uses.
// The listing stays small without a cap of its own: the package is built in,
// a few agents each with a handful of tools.
func (a *StoreAgent) uses(spec wire.AgentSpec) {
	a.Provider, a.Model = spec.Provider, spec.Model
	a.Fallbacks = append([]wire.ModelRef{}, spec.Fallbacks...)
	a.Tools = append([]string{}, spec.Tools...)
	a.ToolEffects = make(map[string]ToolEffect, len(spec.Tools))
	a.Access = wire.Access{Spawn: append([]string{}, spec.Access.Spawn...)}
	a.Connectors, a.ToolServers = []string{}, []string{}
	for _, tool := range spec.Tools {
		if g, ok, err := wire.ParseMCPGrant(tool); ok {
			if err == nil && !slices.Contains(a.ToolServers, g.Provider) {
				a.ToolServers = append(a.ToolServers, g.Provider)
			}
			continue
		}
		for _, surface := range clients.Surfaces() {
			if slices.Contains(clients.ActionIDs(surface), tool) && !slices.Contains(a.Connectors, string(surface)) {
				a.Connectors = append(a.Connectors, string(surface))
			}
		}
	}
	slices.Sort(a.Connectors)
	slices.Sort(a.ToolServers)
}

// storeView is the package as tenant has it now.
func (p *Platform) storeView(ctx context.Context, tenant string, specs []wire.AgentSpec, blocked map[string]string) (StorePackage, error) {
	out := StorePackage{Name: BuiltinPackage, Title: builtinTitle, Description: builtinDescription, Version: p.packageVersion(), Agents: []StoreAgent{}, Missing: []string{}}
	for _, spec := range specs {
		a, _, err := p.storeAgent(ctx, tenant, spec)
		if err != nil {
			return StorePackage{}, err
		}
		if reason := blocked[spec.Name]; reason != "" {
			a.ModelIssue = reason
			a.Provider, a.Model, a.Fallbacks = "", "", []wire.ModelRef{}
		}
		out.Installed = out.Installed || a.Installed
		if !a.Installed && !a.Taken {
			out.Missing = append(out.Missing, a.Name)
		}
		out.Agents = append(out.Agents, a)
	}
	return out, nil
}

// StorePackages lists the packages a workspace may install and what tenant
// has of each: Built-in, or none on a server that ships no built-in agents.
func (p *Platform) StorePackages(ctx context.Context, tenant string) ([]StorePackage, error) {
	specs, blocked, err := p.packageSpecs(tenant)
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return []StorePackage{}, nil
	}
	v, err := p.storeView(ctx, tenant, specs, blocked)
	if err != nil {
		return nil, err
	}
	return []StorePackage{v}, nil
}

// packageMembers is the package's agents a person names, by any name each has
// had.
func packageMembers(specs []wire.AgentSpec, only []string) (map[string]bool, error) {
	want := map[string]bool{}
	for _, name := range only {
		current := builtinOf(wire.NormalizeName(strings.TrimPrefix(strings.TrimSpace(name), "@")))
		if !slices.ContainsFunc(specs, func(s wire.AgentSpec) bool { return s.Name == current }) {
			return nil, fmt.Errorf("%w: %s has no agent %q", wire.ErrNotFound, builtinTitle, name)
		}
		want[current] = true
	}
	return want, nil
}

// membersOf are the specs of the package's agents named in want.
func membersOf(specs []wire.AgentSpec, want map[string]bool) []wire.AgentSpec {
	return slices.DeleteFunc(slices.Clone(specs), func(s wire.AgentSpec) bool { return !want[s.Name] })
}

// InstallPackage adds a package's missing agents to who's workspace, each a
// platform revision at its current version: those named in only, or all of
// them. A name the workspace retired is revived: its versions continue and
// every pinned revision stays as it was.
//
// A name one of the workspace's own agents or a person holds stays theirs,
// and an agent no model here can run waits until one can. Asked for the whole
// package, the rest are added, and only an install that could add none of
// what is missing is refused, saying why. Asked for one by name, it comes
// with the agents it calls, as the code agent does with its reviewers, and
// one that cannot be added refuses the whole request, saying why.
func (p *Platform) InstallPackage(ctx context.Context, who auth.Principal, name string, only ...string) (StoreInstall, error) {
	if !who.Can(auth.AgentsWrite) {
		return StoreInstall{}, auth.ErrForbidden
	}
	return p.installPackage(ctx, who, name, only)
}

// installPackage is InstallPackage once who is known to be allowed it: by
// their role, or by the approval the coordinator's tool waits for.
func (p *Platform) installPackage(ctx context.Context, who auth.Principal, name string, only []string) (StoreInstall, error) {
	specs, blocked, err := p.storePackage(who.Tenant, name)
	if err != nil {
		return StoreInstall{}, err
	}
	named, err := packageMembers(specs, only)
	if err != nil {
		return StoreInstall{}, err
	}
	chosen := specs
	if len(only) > 0 {
		with := maps.Clone(named)
		for _, spec := range membersOf(specs, named) {
			for _, called := range spec.Access.Spawn {
				with[called] = true
			}
		}
		chosen = membersOf(specs, with)
	}
	p.storeMu.Lock()
	defer p.storeMu.Unlock()
	var add []wire.AgentSpec
	installed, noModel := false, ""
	for _, spec := range chosen {
		a, _, err := p.storeAgent(ctx, who.Tenant, spec)
		if err != nil {
			return StoreInstall{}, err
		}
		switch reason := blocked[spec.Name]; {
		case a.Installed:
			installed = true
		case a.Taken && named[spec.Name]:
			return StoreInstall{}, fmt.Errorf("%w: @%s is one of this workspace's own agents, or somebody's handle; rename it to add the platform's", ErrStoreConflict, spec.Name)
		case a.Taken:
		case reason != "" && named[spec.Name]:
			return StoreInstall{}, fmt.Errorf("%w: %s", ErrStoreConflict, reason)
		case reason != "":
			if noModel == "" {
				noModel = reason
			}
		default:
			add = append(add, spec)
		}
	}
	switch {
	case len(add) == 0 && noModel != "":
		return StoreInstall{}, fmt.Errorf("%w: %s", ErrStoreConflict, noModel)
	case len(add) == 0 && !installed:
		return StoreInstall{}, fmt.Errorf("%w: this workspace's own agents hold the names of all the %s agents; rename one to install the platform's", ErrStoreConflict, builtinTitle)
	}
	out := StoreInstall{Added: []string{}}
	if len(add) > 0 {
		for _, spec := range add {
			out.Added = append(out.Added, spec.Name)
		}
		version := p.packageVersion()
		attempt, err := p.BeginAudit(who, audit.Change{
			Route: "POST /api/store/packages/{name}/install", Rule: string(auth.AgentsWrite),
			Action: "agent.package.install", Resource: "agent_package", ID: BuiltinPackage, Scope: "workspace",
			After: map[string]string{"version": version, "added": strings.Join(out.Added, ","), "count": strconv.Itoa(len(out.Added))},
		})
		if err != nil {
			return StoreInstall{}, err
		}
		err = p.addPackageAgents(ctx, who.Tenant, add)
		if completion := attempt.Finish(err); completion != nil {
			p.LogAuditCompletionFailure(completion)
		}
		if err != nil {
			return StoreInstall{}, err
		}
		p.log.Info("platform: agent package installed", "tenant", who.Tenant, "package", BuiltinPackage, "version", version, "added", out.Added, "by", who.Subject)
	}
	// The entry agent may call what was added, and every agent has a home.
	if err := p.EnsureBuiltins(ctx, who.Tenant); err != nil {
		return StoreInstall{}, err
	}
	if out.Package, err = p.storeView(ctx, who.Tenant, specs, blocked); err != nil {
		return StoreInstall{}, err
	}
	return out, nil
}

// addPackageAgents creates each spec as a platform revision. Where the
// workspace had an agent under an old handle too (internal/legacy), and
// retired both, the handle comes back beside it, so saved runs, schedules
// and grants that name it answer again. One that calls others comes after
// them, and the entry agent, which may call any, last.
func (p *Platform) addPackageAgents(ctx context.Context, tenant string, specs []wire.AgentSpec) error {
	specs = slices.Clone(specs)
	slices.SortStableFunc(specs, func(a, b wire.AgentSpec) int {
		calls := func(s wire.AgentSpec) int {
			return 2*btoi(s.Name == p.cfg.EntryAgent) + btoi(len(s.Access.Spawn) > 0)
		}
		return cmp.Compare(calls(a), calls(b))
	})
	for _, spec := range specs {
		spec, err := p.withSpawn(ctx, tenant, spec)
		if err != nil {
			return err
		}
		for _, name := range append([]string{spec.Name}, aliasesOf(spec.Name)...) {
			want := spec
			want.Name = name
			if name != spec.Name {
				if _, err := p.Catalog().Get(ctx, tenant, name, 0); !errors.Is(err, wire.ErrNotFound) {
					continue
				}
				first, err := p.Catalog().Get(ctx, tenant, name, 1)
				if errors.Is(err, wire.ErrNotFound) || err == nil && first.CreatedBy != "platform" {
					continue
				}
				if err != nil {
					return err
				}
			}
			if _, err := p.Agents.Create(ctx, tenant, want, "platform"); err != nil && !errors.Is(err, wire.ErrExists) {
				return fmt.Errorf("platform: add %s: %w", name, err)
			}
		}
	}
	return nil
}

// aliasesOf are the other handles a current agent name may have, sorted: the
// names it was given before a rename (internal/legacy).
func aliasesOf(name string) []string {
	var out []string
	for old, current := range legacy.BuiltinAgents() {
		if current == name {
			out = append(out, old)
		}
	}
	if former := legacy.FormerAgent(name); former != "" {
		out = append(out, former)
	}
	slices.Sort(out)
	return out
}

// RemovePackage retires a package's agents in who's workspace, those named in
// only or all of them, and the old handles of each. Retiring keeps every revision readable: history, pinned
// revisions and the runs they answered stay. An agent someone in the
// workspace changed is retired only when force is set; without it nothing is
// retired and the conflict names them, so changes are never lost by
// surprise. A name one of the workspace's own agents holds is never
// retired. Removing a package that is not installed retires nothing.
func (p *Platform) RemovePackage(ctx context.Context, who auth.Principal, name string, force bool, only ...string) (StoreRemoval, error) {
	if !who.Can(auth.AgentsWrite) {
		return StoreRemoval{}, auth.ErrForbidden
	}
	specs, blocked, err := p.storePackage(who.Tenant, name)
	if err != nil {
		return StoreRemoval{}, err
	}
	// Someone who asks for the old package's few agents to go is not asking
	// for every agent of the one it is part of now.
	if _, was := packageNamed(name); was {
		return StoreRemoval{}, fmt.Errorf("%w: %s is part of %s now, and removing that retires all %d of its agents, the one that answers when nobody is named among them; remove %s to do so", ErrStoreConflict, strings.TrimSpace(name), builtinTitle, len(specs), BuiltinPackage)
	}
	chosen := append(slices.Clone(specs), p.formerSpecs(specs)...)
	if len(only) > 0 {
		named, err := packageMembers(chosen, only)
		if err != nil {
			return StoreRemoval{}, err
		}
		chosen = membersOf(chosen, named)
	}
	p.storeMu.Lock()
	defer p.storeMu.Unlock()
	type held struct {
		name string
		rev  int
	}
	var retire []held
	out := StoreRemoval{Retired: []string{}, Customized: []string{}}
	for _, spec := range chosen {
		a, have, err := p.storeAgent(ctx, who.Tenant, spec)
		if err != nil {
			return StoreRemoval{}, err
		}
		if !a.Installed {
			continue
		}
		retire = append(retire, held{a.Name, have.Rev})
		out.Retired = append(out.Retired, a.Name)
		if a.Customized {
			out.Customized = append(out.Customized, a.Name)
		}
	}
	if len(out.Customized) > 0 && !force {
		names := make([]string, len(out.Customized))
		for i, n := range out.Customized {
			names[i] = "@" + n
		}
		return StoreRemoval{}, fmt.Errorf("%w: %s %s changes made in this workspace; remove with force to retire %s too (%s history stays readable)", ErrStoreConflict, strings.Join(names, " and "), plural(len(names), "has", "have"), plural(len(names), "it", "them"), plural(len(names), "its", "their"))
	}
	if len(retire) > 0 {
		attempt, err := p.BeginAudit(who, audit.Change{
			Route: "DELETE /api/store/packages/{name}", Rule: string(auth.AgentsWrite),
			Action: "agent.package.remove", Resource: "agent_package", ID: BuiltinPackage, Scope: "workspace",
			After: map[string]string{"retired": strings.Join(out.Retired, ","), "customized": strings.Join(out.Customized, ","), "forced": strconv.FormatBool(force)},
		})
		if err != nil {
			return StoreRemoval{}, err
		}
		err = func() error {
			for _, h := range retire {
				if err := p.retireAgent(ctx, who.Tenant, h.name, h.rev); err != nil {
					return err
				}
				for _, old := range aliasesOf(h.name) {
					have, err := p.Catalog().Get(ctx, who.Tenant, old, 0)
					if errors.Is(err, wire.ErrNotFound) {
						continue
					}
					if err != nil {
						return err
					}
					if owns, err := p.ownsBuiltin(ctx, who.Tenant, have); err != nil {
						return err
					} else if !owns {
						continue
					}
					if err := p.retireAgent(ctx, who.Tenant, old, have.Rev); err != nil {
						return err
					}
				}
			}
			return nil
		}()
		if completion := attempt.Finish(err); completion != nil {
			p.LogAuditCompletionFailure(completion)
		}
		if err != nil {
			return StoreRemoval{}, err
		}
		p.log.Info("platform: agent package removed", "tenant", who.Tenant, "package", BuiltinPackage, "retired", out.Retired, "customized", out.Customized, "by", who.Subject)
	}
	// The entry agent no longer lists what was retired.
	if err := p.EnsureBuiltins(ctx, who.Tenant); err != nil {
		return StoreRemoval{}, err
	}
	if out.Package, err = p.storeView(ctx, who.Tenant, specs, blocked); err != nil {
		return StoreRemoval{}, err
	}
	return out, nil
}

// retireAgent retires name at rev, the revision removal read: a revision
// written since is a conflict, so a change made meanwhile is never retired
// unseen. One already retired is left as it is.
func (p *Platform) retireAgent(ctx context.Context, tenant, name string, rev int) error {
	unlock, err := p.lockSetupRevision(tenant, name)
	if err != nil {
		return err
	}
	defer unlock()
	if err := p.Agents.Delete(ctx, tenant, name, rev); err != nil && !errors.Is(err, wire.ErrNotFound) {
		return fmt.Errorf("platform: retire %s: %w", name, err)
	}
	return nil
}

// NotInstalled says what to install for one of the platform's agents that
// tenant does not have: "@coder is not installed: add it from the Agent Store to
// write, test and review code". It is "" for any other agent, and for one
// the workspace has. Admission asks it of every run, so any other agent is
// told apart without a read.
func (p *Platform) NotInstalled(ctx context.Context, tenant, agent string) string {
	name := wire.NormalizeName(agent)
	current := builtinOf(name)
	if !p.ships(current) {
		return ""
	}
	if _, err := p.Catalog().Get(ctx, tenant, name, 0); !errors.Is(err, wire.ErrNotFound) {
		return ""
	}
	if name == BuiltinCodeReviewer {
		// No package adds it now: the code agent reviews.
		coder, err := p.builtinName(ctx, tenant, BuiltinCoder)
		if err != nil {
			coder = BuiltinCoder
		}
		why := fmt.Sprintf("@%s is not installed: @%s reviews code now", name, coder)
		if missing := p.NotInstalled(ctx, tenant, coder); missing != "" {
			why += "; " + missing
		}
		return why
	}
	// The other of a renamed agent's two names may be the one it goes by here.
	for _, other := range append([]string{current}, aliasesOf(current)...) {
		if other == name {
			continue
		}
		if held, err := p.holdsBuiltin(ctx, tenant, other); err == nil && held {
			return fmt.Sprintf("@%s is not in this workspace: it is @%s here", name, other)
		}
	}
	return fmt.Sprintf("@%s is not installed: add it from the %s %s", name, storeTitle, p.gives(current))
}

// notInstalledFor is the NotInstalled line for a message, for the entry
// agent: the platform's agent that tenant does not have and that matches the
// message best, when it matches strongly (join.Search). A weak match adds
// nothing, and neither does an agent the workspace has. The agents the
// platform works through are never named. The entry agent is told it with
// its hints (entryHints): words it may pass on and an agent it may offer to
// add, never one it may call, so its spec and its version stay as they are.
func (p *Platform) notInstalledFor(ctx context.Context, tenant, message string) []string {
	specs, _, err := p.workspaceSpecs(tenant)
	if err != nil {
		return nil
	}
	var cs []join.Candidate
	for _, spec := range specs {
		switch spec.Name {
		case p.cfg.EntryAgent, BuiltinSkillRunner, BuiltinApprover, BuiltinHousekeeper:
			continue
		}
		cs = append(cs, join.Candidate{Name: spec.Name, Description: spec.Description, Prompt: spec.SystemPrompt})
	}
	for _, m := range join.Search(cs, message, len(cs)) {
		if !m.Strong {
			continue
		}
		if why := p.NotInstalled(ctx, tenant, m.Name); why != "" {
			return []string{why}
		}
	}
	return nil
}

// notInstalledHint is the part of the entry agent's hints that names what to
// install: "" when nothing is missing.
func notInstalledHint(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "\nNot installed, so you cannot call them. When one would do what the person asks, tell them so in these words and offer to add it with " + ToolAddBuiltin + ":\n" + strings.Join(lines, "\n") + "\n"
}

// ships reports whether this server has a built-in agent called name, by the
// name it has now. The server's agents are the same for its life, so they are
// worked out once.
func (p *Platform) ships(name string) bool {
	p.shipsOnce.Do(func() {
		p.shipped = map[string]bool{}
		for _, spec := range p.keptSpecs() {
			p.shipped[spec.Name] = true
		}
	})
	return p.shipped[name]
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
