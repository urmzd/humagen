package platform

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
)

// The names a workspace has its built-in agents under.
//
// The writer, the analyst and the code agent were humagen-writer,
// humagen-analyst and humagen-coder (legacy.RenamedAgents). What a workspace
// set for one of them, such as a pause, an action policy or the projects it
// may answer in, is kept under its name, so a rename that moved the agent and
// not the rest would drop a limit someone set. A workspace therefore keeps
// the former name, and everything here goes on under it, until
// `humagenctl migrate builtin-names` moves both together (builtin_rename.go).
// After that the former name is another handle of the agent: sessions, links
// and mentions that hold it still answer, and no list shows it.

// agentNames is which of its two names a workspace has each renamed agent
// under.
type agentNames struct {
	// former holds, by its name now, the former name of each agent the
	// workspace still has under it.
	former map[string]string
	// handles are the former names that stand beside an agent the workspace
	// has under its name now.
	handles map[string]bool
}

// agentNamesRead keeps each workspace's agentNames as last read, so a list of
// agents or an admission reads them once and not for every name it meets.
type agentNamesRead struct {
	mu sync.Mutex
	by map[string]agentNamesAt
}

type agentNamesAt struct {
	names  agentNames
	at     time.Time
	writes uint64
}

// agentNames reads which names tenant has its renamed agents under. It is
// read again after any write to the workspace's agents through this process,
// and within BuiltinsRecheck of one made by another.
func (p *Platform) agentNames(ctx context.Context, tenant string) (agentNames, error) {
	now, writes := p.now(), p.builtinsRead.writes(tenant)
	// Only wire.Agents tells of its writes (builtinsRead.forget).
	_, told := p.Agents.(*wire.Agents)
	p.namesRead.mu.Lock()
	last, ok := p.namesRead.by[tenant]
	p.namesRead.mu.Unlock()
	if told && ok && last.writes == writes && now.Sub(last.at) < BuiltinsRecheck {
		return last.names, nil
	}
	names := agentNames{former: map[string]string{}, handles: map[string]bool{}}
	for former, current := range legacy.RenamedAgents() {
		held, err := p.holdsBuiltin(ctx, tenant, former)
		if err != nil {
			return agentNames{}, err
		}
		if !held {
			continue
		}
		renamed, err := p.holdsBuiltin(ctx, tenant, current)
		if err != nil {
			return agentNames{}, err
		}
		if renamed {
			names.handles[former] = true
		} else {
			names.former[current] = former
		}
	}
	p.namesRead.mu.Lock()
	defer p.namesRead.mu.Unlock()
	if p.namesRead.by == nil {
		p.namesRead.by = map[string]agentNamesAt{}
	}
	p.namesRead.by[tenant] = agentNamesAt{names: names, at: now, writes: writes}
	return names, nil
}

// holdsBuiltin reports whether tenant has an agent called name that the
// platform made, not one of its own under that name.
func (p *Platform) holdsBuiltin(ctx context.Context, tenant, name string) (bool, error) {
	have, err := p.Catalog().Get(ctx, tenant, name, 0)
	if errors.Is(err, wire.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return p.ownsBuiltin(ctx, tenant, have)
}

// ownsBuiltin reports whether have is an agent the platform made, whoever
// changed it since, and not one of the workspace's own under a name the
// platform also gives an agent.
func (p *Platform) ownsBuiltin(ctx context.Context, tenant string, have wire.Revision) (bool, error) {
	name := have.Spec.Name
	if !IsBuiltin(name) && name != p.cfg.EntryAgent {
		return false, nil
	}
	if have.CreatedBy == "platform" {
		return true, nil
	}
	// These names are newer than packages, and a revision of a package's
	// agent keeps its package: one without is the workspace's own, even
	// where it took over a name the package once had here.
	if have.Spec.Package == nil && legacy.FormerAgent(name) != "" {
		return false, nil
	}
	first, err := p.Catalog().Get(ctx, tenant, name, 1)
	if err != nil {
		return false, err
	}
	return first.CreatedBy == "platform", nil
}

// currentAgent is the name what a workspace set for an agent is kept under:
// a former handle's agent, and any other name itself. It fails rather than
// guess, since a pause or a policy may be what is asked for.
func (p *Platform) currentAgent(tenant, name string) (string, error) {
	current, renamed := legacy.RenamedAgents()[name]
	if !renamed {
		return legacy.BuiltinAgent(name), nil
	}
	names, err := p.agentNames(context.Background(), tenant)
	if err != nil {
		return "", err
	}
	if names.handles[name] {
		return current, nil
	}
	return name, nil
}

// NotesAgent is the agent whose memory a run as name reads and adds to, and
// whether that memory is on: under a former handle, the agent it is. A name
// that cannot be looked up is itself, which holds no notes where they moved.
func (p *Platform) NotesAgent(tenant, name string) string {
	current, err := p.currentAgent(tenant, name)
	if err != nil {
		p.log.Warn("platform: which agent's memory a run has could not be read", "tenant", tenant, "agent", name, "error", err)
		return name
	}
	return current
}

// formerHandle reports whether name is only another handle of an agent tenant
// has under its name now, which lists and choices leave out. A name that
// cannot be looked up is shown.
func (p *Platform) formerHandle(tenant, name string) bool {
	current, err := p.currentAgent(tenant, name)
	return err == nil && current != name
}

// builtinName is the name tenant has a built-in agent under, or would have it
// under once it is installed.
func (p *Platform) builtinName(ctx context.Context, tenant, current string) (string, error) {
	names, err := p.agentNames(ctx, tenant)
	if err != nil {
		return "", err
	}
	if former := names.former[current]; former != "" {
		return former, nil
	}
	return current, nil
}

// builtinOf is the built-in agent a name is or was given to, under the name
// it has now. Any other name is itself.
func builtinOf(name string) string {
	if current, ok := legacy.RenamedAgents()[name]; ok {
		return current
	}
	return legacy.BuiltinAgent(name)
}

// PlatformAgents are the names of the platform's own agents among revs, for a
// list that marks them: an agent the workspace made is not one, whatever it
// is called.
func (p *Platform) PlatformAgents(ctx context.Context, tenant string, revs []wire.Revision) []string {
	out := []string{}
	for _, r := range revs {
		if owns, err := p.ownsBuiltin(ctx, tenant, r); err == nil && owns {
			out = append(out, r.Spec.Name)
		}
	}
	return out
}
