package platform

import (
	"context"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
)

// An agent's job, as the agents list marks it.
const (
	// JobCoordinator is the entry agent, the one coordinator.
	JobCoordinator = "coordinator"
	// JobSpecialist is an agent of one of the store's packages.
	JobSpecialist = "specialist"
	// JobCustom is an agent the workspace made.
	JobCustom = "custom"
)

// AgentJobs is each listed agent's job: the platform's own entry agent
// coordinates, a platform-written built-in or an agent of a store
// package the platform wrote first is a specialist, and every other is the
// workspace's own. Telling a store agent a person changed from one of the
// workspace's own reads its first revision, so a list reads at most one
// more record for each customized store agent.
func (p *Platform) AgentJobs(ctx context.Context, tenant string, revs []wire.Revision) map[string]string {
	out := make(map[string]string, len(revs))
	for _, r := range revs {
		name := r.Spec.Name
		switch {
		case name == p.cfg.EntryAgent && p.isEntry(r):
			out[name] = JobCoordinator
		case (p.isStoreAgent(name) || IsBuiltin(name)) && p.checkBuiltinOwner(ctx, tenant, r) == nil:
			out[name] = JobSpecialist
		default:
			out[name] = JobCustom
		}
	}
	return out
}

// isStoreAgent reports whether name is one of the store's agents.
func (p *Platform) isStoreAgent(name string) bool {
	_, ok := p.storeMember(legacy.BuiltinAgent(name))
	return ok
}
