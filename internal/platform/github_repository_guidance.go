package platform

import (
	"strings"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	github "github.com/urmzd/saige/orchestration/connectors/github"
	"github.com/urmzd/saige/orchestration/event"
)

// githubRepositoryGuidance reads the journal for the run that owns this
// connector's reply. The reply can name instructions from its own repository.
func (p *Platform) githubRepositoryGuidance(c clients.Client, v github.View) *event.ContextLoaded {
	if v.Tenant != c.Tenant || v.RunID == "" {
		return nil
	}
	repo, _, _, ok := channelRepository(v.Channel)
	if !ok {
		return nil
	}
	owner, _, _ := strings.Cut(repo, "/")
	run, err := p.Runs.Get(c.Tenant, v.RunID)
	current, enabled := p.currentInstallation(c)
	if err != nil || !enabled || !current.AllowsOutcomes() || !current.Routes(run.Agent) ||
		(current.Managed != clients.ManagedStatic && !current.Serves(owner)) {
		return nil
	}
	tag := run.Tag()
	if tag.Channel != v.Channel || wire.Origin(tag) != runs.OriginGitHub || runs.ClientOf(tag) != c.ID {
		return nil
	}
	if run.Thread != "" {
		thread, err := p.Threads.Get(c.Tenant, run.Thread)
		if err != nil || thread.Moves != 0 {
			return nil
		}
	}
	events, err := p.Journal.Events(c.Tenant, []string{run.ID})
	if err != nil {
		return nil
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Tenant != c.Tenant || e.Run != run.ID {
			continue
		}
		body, found, err := wire.RepositoryContextOf(e)
		if err != nil {
			return nil
		}
		if !found {
			continue
		}
		if !strings.EqualFold(body.Repository, "github.com/"+repo) {
			return nil
		}
		return &body
	}
	return nil
}
