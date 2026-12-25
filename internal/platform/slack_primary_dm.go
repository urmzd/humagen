package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runctx"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

type slackDMKey struct{}

// Only the embedded Slack app can relay a request for a person. Its authenticated
// Socket Mode event supplies the sender, and the account store supplies the
// Humagen identity. A configured people map never supplies this authority.
func (p *Platform) primarySlackAccount(c clients.Client, user string) (accounts.Account, bool) {
	if c.Managed != clients.ManagedApp || c.ID != SlackAppClient(c.Identity.Team) ||
		c.Surface != clients.Slack || !c.Enabled || c.Slack == nil ||
		c.Slack.Machine != SlackAppMachine(c.Identity.Team) {
		return accounts.Account{}, false
	}
	link, err := p.Accounts.Get(c.Tenant, accounts.Slack, c.Identity.Team, user)
	if err != nil || p.activeSubject(c.Tenant, link.Subject) == "" {
		return accounts.Account{}, false
	}
	return link, true
}

func (p *Platform) primarySlackDM(who auth.Principal, c clients.Client, ref SurfaceRef, as *ActAs) (*ActAs, projects.Project, error) {
	if !directMessage(ref.Channel) || (ref.Audience != nil && ref.Audience.Type != "" && ref.Audience.Type != ChannelDM) {
		return nil, projects.Project{}, fmt.Errorf("%w: personal requests from Slack must use a direct message to Humagen", ErrForbidden)
	}
	link, ok := p.primarySlackAccount(c, as.User)
	if !ok {
		return nil, projects.Project{}, fmt.Errorf("%w: link this Slack account in Humagen Connections before asking in Slack", ErrForbidden)
	}
	person := principalOf(who, p.mapped(who, link.Subject))
	if !person.Can(auth.RunsWrite) {
		return nil, projects.Project{}, fmt.Errorf("%w: this account cannot start a run", ErrForbidden)
	}
	project, err := p.PersonalProject(person)
	if err != nil {
		return nil, projects.Project{}, err
	}
	scoped := *as
	scoped.slackDM = &runctx.SlackDM{Client: c.ID, Team: c.Identity.Team, User: as.User, LinkedAt: link.At}
	return &scoped, project, nil
}

// primarySlackChannel is primarySlackDM for a message in a shared channel or a
// group direct message. The person who linked the account asks there as
// themselves, in the channel's project and never in their personal one. Who
// else is in the channel is told by the conversation's audience, which keeps
// personal tools out of its runs (aloneWith).
func (p *Platform) primarySlackChannel(who auth.Principal, c clients.Client, ref SurfaceRef, as *ActAs) (*ActAs, error) {
	link, ok := p.primarySlackAccount(c, as.User)
	if !ok {
		return nil, fmt.Errorf("%w: link this Slack account in Humagen Connections before asking in Slack", ErrForbidden)
	}
	if directMessage(ref.Channel) || !principalOf(who, p.mapped(who, link.Subject)).Can(auth.RunsWrite) {
		return nil, fmt.Errorf("%w: this account cannot start a run", ErrForbidden)
	}
	scoped := *as
	scoped.slackDM = &runctx.SlackDM{Client: c.ID, Team: c.Identity.Team, User: as.User, Channel: ref.Channel, LinkedAt: link.At}
	return &scoped, nil
}

func (p *Platform) slackDMReader(who auth.Principal, c clients.Client, as *ActAs) (inbox.Reader, error) {
	link, ok := p.primarySlackAccount(c, as.User)
	if !ok || as.User != as.slackDM.User || c.ID != as.slackDM.Client || c.Identity.Team != as.slackDM.Team || !link.At.Equal(as.slackDM.LinkedAt) {
		return inbox.Reader{}, ErrForbidden
	}
	return p.mapped(who, link.Subject), nil
}

func privateSlackDMThread(th threads.Thread, project, owner string) bool {
	return th.Project == project && th.Channel == projects.General && th.Visibility == threads.Private &&
		th.CreatedBy == owner && !th.ReadOnly && th.Archive == nil &&
		th.Fork == nil && th.Import == nil && th.Announcement == "" &&
		!slices.ContainsFunc(th.Participants, func(pt threads.Participant) bool {
			return pt.Kind == threads.Person && pt.Name != owner
		})
}

func (p *Platform) checkSlackDMRun(tenant, person, project, client string, grant *runctx.SlackDM) error {
	if grant == nil || grant.Client != client || person == "" || project == "" {
		return ErrForbidden
	}
	c, err := p.Clients.Get(tenant, client)
	if err != nil || c.Identity.Team != grant.Team {
		return ErrForbidden
	}
	link, ok := p.primarySlackAccount(c, grant.User)
	if !ok || link.Subject != person || !link.At.Equal(grant.LinkedAt) || !p.byPolicy(tenant, person).Can(auth.RunsWrite) {
		return ErrForbidden
	}
	home, err := p.Projects.Get(tenant, project)
	switch {
	case err != nil || home.Archived:
		return ErrForbidden
	case grant.Channel == "":
		if home.PersonalOwner != person {
			return ErrForbidden
		}
		return nil
	case home.PersonalOwner != "":
		return ErrForbidden
	}
	return p.MayFileIn(p.byPolicy(tenant, person), project)
}

// withPosterGrant gives a message that waited its turn its own poster's grant,
// read again from the account they have linked now: the work that let it go is
// another message's, and may be another person's. One whose account is no
// longer linked starts nothing.
func (p *Platform) withPosterGrant(ctx context.Context, th threads.Thread, via string, poster auth.Principal) (context.Context, error) {
	if !p.cfg.RequirePrimaryPerson || via == "" || th.Surface == nil || th.Surface.Client != via {
		return ctx, nil
	}
	c, err := p.Clients.Get(poster.Tenant, via)
	if errors.Is(err, clients.ErrNotFound) {
		return ctx, fmt.Errorf("%w: the client this was posted through is gone", ErrForbidden)
	}
	if err != nil {
		return ctx, err
	}
	linked, err := p.Accounts.Mine(poster.Tenant, accounts.Slack, poster.Subject)
	if err != nil {
		return ctx, err
	}
	for _, a := range linked {
		link, ok := p.primarySlackAccount(c, a.ID)
		if !ok || a.Team != c.Identity.Team || link.Subject != poster.Subject {
			continue
		}
		grant := runctx.SlackDM{Client: c.ID, Team: c.Identity.Team, User: a.ID, LinkedAt: link.At}
		if !directMessage(th.Surface.Channel) {
			grant.Channel = th.Surface.Channel
		}
		return context.WithValue(ctx, slackDMKey{}, &grant), nil
	}
	return ctx, fmt.Errorf("%w: this account is no longer linked to Slack", ErrForbidden)
}

func withSlackDM(ctx context.Context, as *ActAs) context.Context {
	if as == nil || as.slackDM == nil {
		return ctx
	}
	return context.WithValue(ctx, slackDMKey{}, as.slackDM)
}

// MayDeliverSlackDM authorizes only observation of the run the embedded app
// started in this DM or shared channel. The app receives no project, session,
// or mutation access.
func (p *Platform) MayDeliverSlackDM(who auth.Principal, run runs.Run) bool {
	if who.Kind != auth.Machine || run.Tenant != who.Tenant {
		return false
	}
	c, err := p.Clients.Get(who.Tenant, run.Client)
	return err == nil && machineOf(c, who) && p.linkedSlackDMRun(run)
}

func (p *Platform) linkedSlackDMRun(run runs.Run) bool {
	if !p.cfg.RequirePrimaryPerson || run.Parent != "" || run.Origin != runs.OriginAPI || run.Client == "" {
		return false
	}
	pinned, ok, err := runctx.Of(wire.Meta(run.Tag()))
	if err != nil || !ok || pinned.SlackDM == nil ||
		pinned.Person != personOf(run.Actor) || p.checkSlackDMRun(run.Tenant, pinned.Person, run.Project, run.Client, pinned.SlackDM) != nil {
		return false
	}
	th, err := p.Threads.Get(run.Tenant, run.Thread)
	if err != nil || th.Surface == nil || th.Surface.Client != run.Client {
		return false
	}
	if channel := pinned.SlackDM.Channel; channel != "" {
		return th.Surface.Channel == channel && th.Project == run.Project && th.Archive == nil
	}
	return directMessage(th.Surface.Channel) && privateSlackDMThread(th, run.Project, pinned.Person)
}

// SlackDMAction binds one interactive reply to the original run and link.
// Never let a caller supply the private grant or reuse a general people map.
func (p *Platform) SlackDMAction(who auth.Principal, runID, thread string, as *ActAs) (*ActAs, error) {
	if as == nil || runID == "" || !who.Can(auth.RunsWrite) {
		return nil, ErrForbidden
	}
	run, err := p.Runs.Get(who.Tenant, runID)
	if err != nil || run.Client != as.Client || run.Thread != thread || !p.MayDeliverSlackDM(who, run) {
		return nil, ErrForbidden
	}
	pinned, ok, err := runctx.Of(wire.Meta(run.Tag()))
	if err != nil || !ok || pinned.SlackDM == nil || pinned.SlackDM.User != as.User {
		return nil, ErrForbidden
	}
	return &ActAs{Client: as.Client, User: as.User, slackDM: pinned.SlackDM}, nil
}
