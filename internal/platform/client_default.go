package platform

import (
	"context"

	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/threads"
)

// ClientDefault is the agent that answers what a client raises that names no
// agent, and where it is set: the client's own default ("client"), else the
// workspace's ("project:~"), else the entry agent (FromEntry), which answers
// where the workspace names none.
//
// A default the client inherits is held to its list as one it names is: a
// client that lists agents and leaves the inherited one out has none, and is
// never given another from its list. A client that lists none routes to the
// default it inherits, as it does to its own. It is the zero Nearer when
// nothing answers.
func (p *Platform) ClientDefault(c clients.Client) Nearer {
	if c.DefaultAgent != "" {
		return Nearer{Agent: c.DefaultAgent, From: threads.FromClient}
	}
	tree, home := p.Projects.Tree(c.Tenant), c.HomeOf().Project
	out := Nearer{}
	if named, from := tree.NamedDefault(home); named != "" {
		out = Nearer{Agent: named, From: fromProject(from)}
	} else if r, err := p.Catalog().Get(context.Background(), c.Tenant, p.cfg.EntryAgent, 0); err == nil && p.isEntry(r) {
		out = Nearer{Agent: r.Spec.Name, From: FromEntry}
	}
	if out.Agent == "" || !tree.IsAvailable(home, out.Agent) || len(c.Agents) > 0 && !c.Routes(out.Agent) {
		return Nearer{}
	}
	return out
}

// withDefault is c with the default it inherits in place of one it does not
// name, so what reads the record reads who answers. It is for deciding, never
// for writing: the record keeps no default of its own, so it follows the
// workspace's when that changes.
func (p *Platform) withDefault(c clients.Client) clients.Client {
	if c.DefaultAgent == "" {
		c.DefaultAgent = p.ClientDefault(c).Agent
	}
	return c
}

// clientRoutes reports whether a client may raise or carry a run of an
// agent, the default it inherits included.
func (p *Platform) clientRoutes(c clients.Client, agent string) bool {
	return c.Routes(agent) || agent != "" && c.DefaultAgent == "" && p.ClientDefault(c).Agent == agent
}
