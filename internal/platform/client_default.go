package platform

import (
	"context"
	"slices"

	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/threads"
)

// inherited is the default a client that names none follows, wherever its
// message is filed: the workspace's ("project:~"), else the agent that answers
// where the workspace names none (FromEntry). That is the entry agent, or in
// a workspace set up without one, the first of its agents for a chat app
// allowed any of them. An app nobody has said that of answers with none of
// them until someone chooses who does, and so does a GitHub app, which
// reviews what nobody asked it to.
//
// It is held to the client's list as a default it names is: a client that
// lists agents and leaves this one out has none, and is never given another
// from its list. A client that lists none routes to it, as it does to its
// own. It is the zero Nearer when nothing answers.
func (p *Platform) inherited(c clients.Client) Nearer {
	out := Nearer{}
	if named, from := p.Projects.Tree(c.Tenant).NamedDefault(projects.Root); named != "" {
		out = Nearer{Agent: named, From: fromProject(from)}
	} else if r, err := p.Catalog().Get(context.Background(), c.Tenant, p.cfg.EntryAgent, 0); err == nil && p.isEntry(r) {
		out = Nearer{Agent: r.Spec.Name, From: FromEntry}
	}
	if out.Agent == "" && c.Surface != clients.GitHub && slices.Contains(c.Agents, clients.AnyAgent) {
		if first, err := p.standIn(context.Background(), c.Tenant, projects.Root, nil); err == nil && first != "" {
			return Nearer{Agent: first, From: FromEntry}
		}
	}
	if len(c.Agents) > 0 && !c.Routes(out.Agent) {
		return Nearer{}
	}
	return out
}

// ClientDefaultIn is the agent that answers what a client files in a project
// and that names no agent: the client's own default ("client"), else the one
// it inherits, where the project allows it. A client files in more places
// than its home (a linked channel or repository), so what decides who answers
// a message names the project the message is in.
func (p *Platform) ClientDefaultIn(c clients.Client, project string) Nearer {
	if c.DefaultAgent != "" {
		return Nearer{Agent: c.DefaultAgent, From: threads.FromClient}
	}
	out := p.inherited(c)
	if out.Agent == "" || !p.Projects.Tree(c.Tenant).IsAvailable(project, out.Agent) {
		return Nearer{}
	}
	return out
}

// ClientDefault is ClientDefaultIn the client's home, which is what the
// client is shown to follow.
func (p *Platform) ClientDefault(c clients.Client) Nearer {
	return p.ClientDefaultIn(c, c.HomeOf().Project)
}

// withDefault is c with the default it inherits in place of one it does not
// name, so what reads the record reads who answers. It is for deciding, never
// for writing: the record keeps no default of its own, so it follows the
// workspace's when that changes. Whether that agent is available is decided
// where the run is filed, as it is for a default the client names.
func (p *Platform) withDefault(c clients.Client) clients.Client {
	if c.DefaultAgent == "" {
		c.DefaultAgent = p.inherited(c).Agent
	}
	return c
}

// clientRoutes reports whether a client may raise or carry a run of an
// agent, the default it inherits included.
func (p *Platform) clientRoutes(c clients.Client, agent string) bool {
	return c.Routes(agent) || agent != "" && c.DefaultAgent == "" && p.inherited(c).Agent == agent
}
