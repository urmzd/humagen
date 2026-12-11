package platform

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen-sdk/orchestration/thread"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// A GitHub issue or pull request has one session, as a Slack thread has
// one: keyed by its address, github://<owner>/<repo>/pull/<n> or
// github://<owner>/<repo>/issues/<n>, with every parameter (the head
// commit, a review thread) left out, and owned by the agent that first
// answered there. That key is the one the runtime already keeps the agent's
// conversation on the issue or pull request under (thread.KeyOf), so the
// session the console lists is the conversation the agent continues, and a
// run from before sessions were filed is bound to the same record.
//
// The session is private to the people who asked in it: each person an
// asker acts for (the person who linked their GitHub user id, else the one
// the client's people map names their login, surfacePerson) is added when
// they ask. GitHub lets them read the repository, which Humagen cannot
// check for anyone else, so nobody else reads it, and an asker who acts for
// nobody adds nobody. It is filed where the run is filed: the project the repository
// is linked to, or else the client's home, as Slack files a thread in a
// channel bound to no project. The session's surface is the client's, so
// what an answer may use is held to what a GitHub thread may show
// (corpusAudienceOf), never the asker's own private conversation.

// githubPlace is the issue or pull request a GitHub run was asked on, from
// the address the connector raised it at, and its surface on the client.
// A run raised anywhere else, such as an automation's or an automatic
// review's, has none.
func githubPlace(tag event.Envelope, client string) (string, threads.Surface, bool) {
	at, err := address.Parse(tag.Source)
	if err != nil || at.Connector != runs.OriginGitHub || len(at.Path) != 3 {
		return "", threads.Surface{}, false
	}
	repo, kind, number := at.Path[0], at.Path[1], at.Path[2]
	if kind != "pull" && kind != "issues" {
		return "", threads.Surface{}, false
	}
	if n, err := strconv.Atoi(number); err != nil || n <= 0 || strconv.Itoa(n) != number {
		return "", threads.Surface{}, false
	}
	place := thread.Surface(at)
	if place != (address.Address{Connector: at.Connector, Workspace: at.Workspace, Path: at.Path}).String() {
		return "", threads.Surface{}, false
	}
	sf := threads.Surface{Client: client, Channel: at.Workspace + "/" + repo, TS: kind + "/" + number}
	if client == "" || sf.Validate() != nil {
		return "", threads.Surface{}, false
	}
	return place, sf, true
}

// githubTitle is a GitHub session's title: the issue's or pull request's
// own, or its reference when the event did not carry it.
func githubTitle(tag event.Envelope, sf threads.Surface) string {
	if title := firstWords(wire.GitHubTitleOf(tag), threads.MaxTitle); title != "" {
		return title
	}
	_, number, _ := strings.Cut(sf.TS, "/")
	return firstWords(sf.Channel+"#"+number, threads.MaxTitle)
}

// fileInGitHubSession files a GitHub run in its issue's or pull request's
// session, opening the session on the first run there, and adds the person
// it acts for to the session's people. Another agent asked there later
// answers in the same session with a conversation of its own, as an agent
// a Slack message mentions does. A session that cannot be filed leaves the
// run its own conversation, as every GitHub run was before, rather than
// lose it; what is delivered to GitHub is the same either way.
//
// A thread named in the tag is never believed: the platform names it here.
func (p *Platform) fileInGitHubSession(ctx context.Context, tag event.Envelope, project, client string) event.Envelope {
	wire.DeleteMeta(&tag, runs.MetaThread)
	wire.DeleteMeta(&tag, metaGitHubFresh)
	place, sf, ok := githubPlace(tag, client)
	if !ok {
		return tag
	}
	agent := wire.AgentOf(tag)
	person := personOf(wire.ActorOf(tag))
	th, found, err := p.Threads.BySurface(tag.Tenant, sf)
	if err == nil && !found {
		th, err = p.openGitHubSession(ctx, tag, project, place, sf, agent, person, "")
	}
	// A run's session is in the run's project. A place whose session was
	// opened where the client filed it before (the root, before the client
	// had a home) gets a session where the client files it now; the earlier
	// session keeps what it holds where it is.
	if err == nil && th.Project != project {
		th, err = p.githubSessionIn(ctx, tag, project, place, sf, th, person)
	}
	if err != nil {
		// What the place's conversation holds may be another project's
		// or another client's, so the run starts a fresh one of its own
		// (githubFreshSession) rather than continue it.
		p.log.Warn("platform: a GitHub run is a fresh conversation of its own", "place", place, "client", client, "error", err)
		wire.SetMeta(&tag, metaGitHubFresh, place)
		return tag
	}
	if person != "" && !sessionOf(th, person) {
		pt := threads.Participant{Kind: threads.Person, Name: person, At: p.now()}
		if _, err := p.Threads.Participants(tag.Tenant, th.ID, th.Version, []threads.Participant{pt}, nil, func(threads.Participant) bool { return true }, "github", p.now()); err != nil {
			// The run is still filed: they asked, and may be added on
			// their next mention.
			p.log.Warn("platform: a GitHub asker was not added to the session", "place", place, "session", th.ID, "error", err)
		}
	}
	wire.SetMeta(&tag, runs.MetaThread, th.ID)
	return tag
}

// errGitHubSessionElsewhere reports an issue's or pull request's session
// that another client on the same repository opened. Each client's runs
// keep to their own surface, so the run stays its own conversation, as it
// was before sessions.
var errGitHubSessionElsewhere = errors.New("another client on this repository holds its session")

// githubSessionIn is the session of an issue or pull request in project,
// when the session its surface finds, held, is in another one. It is the
// place's session with held's agent, unlabelled or labelled for project
// (githubHomeLabel), when that one is in project; else it is opened there
// with the label, and the surface finds it from then on (threads.Rehome).
// The label gives it a conversation of its own, so nothing the earlier
// session holds reaches a model under another project.
func (p *Platform) githubSessionIn(ctx context.Context, tag event.Envelope, project, place string, sf threads.Surface, held threads.Thread, person string) (threads.Thread, error) {
	agent := wire.AgentOf(tag)
	if held.Session != nil && held.Session.Agent != "" {
		agent = held.Session.Agent
	}
	label := githubHomeLabel(project)
	for _, l := range []string{"", label} {
		id := session.Key{Tenant: tag.Tenant, Parent: place, Agent: agent, Label: l}.ID()
		if th, err := p.Threads.Get(tag.Tenant, id); err == nil && th.Project == project && th.Surface != nil && *th.Surface == sf {
			return th, nil
		}
	}
	return p.openGitHubSession(ctx, tag, project, place, sf, agent, person, label)
}

// githubHomeLabel is the session label of an issue's or pull request's
// session in a project other than its first session's.
func githubHomeLabel(project string) string {
	if project == projects.Root {
		return githubHomePrefix + projects.RootAddress
	}
	return githubHomePrefix + project
}

const githubHomePrefix = "home:"

// metaGitHubFresh marks a GitHub run that could not be filed in its place's
// session: the place, whose conversation it continues only when that holds
// nothing of another project (githubFreshSession). Only
// fileInGitHubSession writes it.
const metaGitHubFresh = "_humagen.github_fresh"

// githubOwnSession is the conversation of its own an agent keeps in a GitHub
// session labelled for a project (githubHomeLabel), when the session's
// transcript is another agent's or was handed off. It is labelled for the
// same project, so it remembers that project's work alone; the place's own
// conversation may hold another project's. Any other session's agents keep
// the place's conversation, as before: false.
func (p *Platform) githubOwnSession(ctx context.Context, tag event.Envelope, th threads.Thread, agent string) (session.Record, bool, error) {
	if th.Session == nil || !strings.HasPrefix(th.Session.Label, githubHomePrefix) || !strings.HasPrefix(th.Session.Parent, "github://") {
		return session.Record{}, false, nil
	}
	rec, err := p.Sessions.Open(ctx, tag.Tenant, session.Open{Parent: th.Session.Parent, Agent: agent, Label: th.Session.Label + "/own", Channel: tag.Channel})
	return rec, err == nil, err
}

// githubFreshSession is a new conversation, with no history, for a GitHub
// run fileInGitHubSession could not file (metaGitHubFresh) when the place's
// conversation the run would otherwise continue holds a run of a project
// other than project, or cannot be read. false is a run that keeps the
// place's conversation, as an unfiled run always did: one with nothing yet,
// or only project's.
func (p *Platform) githubFreshSession(ctx context.Context, tag event.Envelope, agent, project string) (session.Record, bool, error) {
	place := wire.Meta(tag)[metaGitHubFresh]
	if place == "" || wire.Origin(tag) != runs.OriginGitHub {
		return session.Record{}, false, nil
	}
	if !p.placeHoldsOnly(ctx, tag.Tenant, session.Key{Tenant: tag.Tenant, Parent: place, Agent: agent}.ID(), project) {
		rec, err := p.Sessions.Open(ctx, tag.Tenant, session.Open{Parent: place, Agent: agent, Fresh: true, Channel: tag.Channel})
		return rec, err == nil, err
	}
	return session.Record{}, false, nil
}

// placeHoldsOnly reports whether every run bound to a conversation is filed
// in project: true for one nobody opened yet, false for one that cannot be
// read whole.
func (p *Platform) placeHoldsOnly(ctx context.Context, tenant, id, project string) bool {
	if _, err := p.Sessions.Get(ctx, tenant, id); errors.Is(err, session.ErrNotFound) {
		return true
	} else if err != nil {
		return false
	}
	bound, err := p.Sessions.Runs(ctx, tenant, id, session.MaxPage)
	if err != nil || len(bound) >= session.MaxPage {
		return false
	}
	for _, id := range bound {
		if r, err := p.Runs.Get(tenant, id); err != nil || r.Project != project {
			return false
		}
	}
	return true
}

// openGitHubSession opens the session of an issue or pull request for its
// first run, or finds the one another process opened at the same time. A
// label opens the place's session in a project other than its first
// session's (githubSessionIn).
func (p *Platform) openGitHubSession(ctx context.Context, tag event.Envelope, project, place string, sf threads.Surface, agent, person, label string) (threads.Thread, error) {
	channel := cmp.Or(wire.Meta(tag)[runs.MetaChannel], runs.DefaultChannel)
	ch, err := p.Projects.Channel(tag.Tenant, project, channel)
	if err != nil {
		return threads.Thread{}, err
	}
	if ch.Archived {
		return threads.Thread{}, errors.New("its channel is archived")
	}
	// The record the runtime opens for this conversation: the same key and
	// the same channel, so either may open it first.
	rec, err := p.Sessions.Open(ctx, tag.Tenant, session.Open{Parent: place, Agent: agent, Label: label, Channel: tag.Channel})
	if err != nil {
		return threads.Thread{}, err
	}
	th := threads.Thread{
		ID: rec.ID, Project: project, Channel: ch.Name, Title: githubTitle(tag, sf), Visibility: threads.Private,
		CreatedBy: person, Default: agent, Agents: []string{agent}, Surface: &sf,
		Session: &threads.SessionIdentity{Agent: agent, Parent: rec.Key.Parent, Label: rec.Key.Label},
	}
	create := p.Threads.Create
	if label != "" {
		create = p.Threads.Rehome
	}
	created, err := create(tag.Tenant, th, p.now())
	if !errors.Is(err, threads.ErrExists) {
		return created, err
	}
	// Another process filed the run on this surface first: it is the
	// session, when it is in the run's project. Otherwise the record's
	// thread is another client's.
	if got, found, err := p.Threads.BySurface(tag.Tenant, sf); err != nil || found && (label == "" || got.Project == project) {
		return got, err
	}
	if label != "" {
		if got, err := p.Threads.Get(tag.Tenant, rec.ID); err == nil && got.Project == project && got.Surface != nil && *got.Surface == sf {
			return got, nil
		}
	}
	return threads.Thread{}, errGitHubSessionElsewhere
}

// githubSessionOf is the GitHub session a thread belongs to: the thread
// itself, or the root of the session it is a child of.
func (p *Platform) githubSessionOf(tenant, id string) (threads.Thread, bool) {
	for range 64 {
		th, err := p.Threads.Get(tenant, id)
		if err != nil || th.Session == nil {
			return threads.Thread{}, false
		}
		if threads.SessionParent(th.Session.Parent) {
			id = th.Session.Parent
			continue
		}
		return th, th.Surface != nil && strings.HasPrefix(th.Session.Parent, "github://")
	}
	return threads.Thread{}, false
}

// onItsGitHubSession reports that a run belongs to a tree a GitHub client
// raised and is in that client's session of the issue or pull request, or
// a child session of it: the root run, or an agent it called. Its
// conversation is the one on GitHub, so what it posts or does there is
// held to the rules it was held to before GitHub runs were filed, not to a
// private conversation's: the session is private only so that Humagen
// shows it to nobody who did not ask there. A person's reply posted in
// the console is not such a run.
func (p *Platform) onItsGitHubSession(run runs.Run) bool {
	root := run
	if run.Parent != "" {
		top, err := p.Runs.Get(run.Tenant, run.Root)
		if err != nil {
			return false
		}
		root = top
	}
	if root.Origin != runs.OriginGitHub || root.Client == "" || run.Client != root.Client {
		return false
	}
	th, ok := p.githubSessionOf(run.Tenant, run.Thread)
	return ok && th.ID == root.Thread && th.Surface.Client == root.Client
}

// publishesPrivately reports that a run is in a conversation only its
// participants read, and not one on GitHub that it answers on GitHub.
func (p *Platform) publishesPrivately(run runs.Run) bool {
	return p.privateThread(run.Tenant, run.Thread) && !p.onItsGitHubSession(run)
}
