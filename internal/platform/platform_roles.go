package platform

import (
	"context"

	"github.com/urmzd/humagen/internal/wire"
)

// An agent's job, as the agents list marks it.
const (
	// JobCoordinator is the entry agent, the one coordinator.
	JobCoordinator = "coordinator"
	// JobSpecialist is any other of the platform's agents (Built-in).
	JobSpecialist = "specialist"
	// JobCustom is an agent the workspace made.
	JobCustom = "custom"
)

// AgentJobs is each listed agent's job: the platform's own entry agent
// coordinates, any other the platform wrote first is a specialist, and every
// other is the workspace's own. Telling a built-in agent a person changed
// from one of the workspace's own reads its first revision, so a list reads
// at most one more record for each changed one.
func (p *Platform) AgentJobs(ctx context.Context, tenant string, revs []wire.Revision) map[string]string {
	out := make(map[string]string, len(revs))
	mine := map[string]bool{}
	for _, name := range p.PlatformAgents(ctx, tenant, revs) {
		mine[name] = true
	}
	for _, r := range revs {
		name := r.Spec.Name
		switch {
		case name == p.cfg.EntryAgent && p.isEntry(r):
			out[name] = JobCoordinator
		case mine[name]:
			out[name] = JobSpecialist
		default:
			out[name] = JobCustom
		}
	}
	return out
}
