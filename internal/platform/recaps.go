package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// Scheduled agents and where their answers go.
//
// A schedule runs an agent with nobody present, so nobody reads the answer
// unless the schedule says where it goes. The schedule's deliver setting is
// written into its meta when the schedule is written, so every run it raises,
// by the clock or by a person's "run now", carries the value it was raised
// with, and changing the schedule later does not change where an earlier
// run's answer goes.
//
// A recap is nothing more than this: a schedule in a project whose answer is
// posted to the project.

// MetaDeliver is the schedule meta key that says where the answers of a
// schedule's runs go. Only the server writes it, and only the cron trigger
// and a person's run now carry it into a run.
const MetaDeliver = "humagen.deliver"

// metaCreatedBy is the schedule meta key naming who created it.
const metaCreatedBy = "created_by"

// Where a scheduled run's answer goes.
const (
	// DeliverNone keeps the answer on the run, as before: nobody is told.
	DeliverNone = ""
	// DeliverInbox sends it to the schedule's creator, as a result.
	DeliverInbox = "inbox"
	// DeliverProject posts it to the schedule's project as an announcement
	// from the agent.
	DeliverProject = "project"
	// DeliverSlack posts it in a Slack channel through the Slack connection
	// the schedule names (MetaDeliverClient, MetaDeliverTo).
	DeliverSlack = "slack"
	// DeliverGitHub comments it on a GitHub issue through the GitHub
	// connection the schedule names.
	DeliverGitHub = "github"
)

// ValidDeliver reports whether a value names a place an answer can go.
func ValidDeliver(v string) bool {
	switch v {
	case DeliverNone, DeliverInbox, DeliverProject, DeliverSlack, DeliverGitHub:
		return true
	}
	return false
}

// Bounds on what a scheduled agent's answer becomes.
const (
	// MaxAnnouncementSubject is the most of an answer's first line kept as
	// its subject.
	MaxAnnouncementSubject = 150
	// MaxAnnouncementText is the most of the rest kept as its text.
	MaxAnnouncementText = 4000
)

// scheduledAnswer reports where a run's answer goes, or "" when it goes
// nowhere: only a completed root run a schedule raised is delivered, as the
// schedule said when the run was raised.
func scheduledAnswer(run runs.Run) string {
	if run.Status != runs.Completed || run.Parent != "" || run.Schedule == "" ||
		run.Origin != "cron" && run.Origin != runs.OriginManual {
		return DeliverNone
	}
	return wire.Meta(run.Tag())[MetaDeliver]
}

// deliverAnswer sends a scheduled run's answer where its schedule said. It is
// called once, when the run ends.
//
// A run now acts for the person who pressed it when they wrote what it runs
// (Schedules.Authored), so its tools that act as a person reach their own
// credentials. What those reached is theirs alone, as it is kept from memory
// (mayCarryPersonData): such an answer is never posted to a project or held
// for its owners, nor sent to a creator who is someone else. It goes to the
// person the run acted for instead, saying why.
func (p *Platform) deliverAnswer(ctx context.Context, run runs.Run) error {
	where := scheduledAnswer(run)
	if where == DeliverNone {
		return nil
	}
	public := where == DeliverProject || where == DeliverSlack || where == DeliverGitHub
	if person := personOf(run.Actor); person != "" && (public || wire.Meta(run.Tag())[metaCreatedBy] != person) {
		sensitive, err := p.completionPersonData(ctx, run)
		if err != nil {
			return err
		}
		if sensitive {
			return p.keptFor(run, person, where)
		}
	}
	switch where {
	case DeliverInbox:
		return p.deliverToInbox(run)
	case DeliverProject:
		return p.deliverToProject(run)
	case DeliverSlack, DeliverGitHub:
		return p.deliverToConnection(ctx, run, where)
	}
	return nil
}

// keptFor sends a scheduled answer that may carry what a person's own
// credential reached to that person alone, saying where it would have gone.
func (p *Platform) keptFor(run runs.Run, person, where string) error {
	subject, text, post := announcementOf(run.Answer)
	if !post {
		return nil
	}
	if text == "" {
		text = subject
	}
	why := "Not sent to whoever created the schedule"
	switch where {
	case DeliverProject:
		why = "Not posted in " + p.whereOf(run.Tenant, p.Projects.Tree(run.Tenant), run.Project)
	case DeliverSlack:
		why = "Not posted in Slack"
	case DeliverGitHub:
		why = "Not posted on GitHub"
	}
	return p.sendTo(run, person, subject, why+": it may hold what your own credentials reached, so it is yours alone.\n\n"+text)
}

// MaxOpenDrafts is how many of its agents' drafts a project holds for its
// owners at once.
const MaxOpenDrafts = 20

// deliverToProject posts a scheduled run's answer in the run's project, as an
// announcement from the agent that wrote it, which reaches the members of the
// project and of every project below it. A project whose agent posts are
// reviewed holds it as a draft for its owners instead. An answer that cannot
// be posted, because the project's announcements for the day are used up or
// its owners already hold as many drafts as they may, goes to the schedule's
// creator, saying why, so nobody's answer is lost.
func (p *Platform) deliverToProject(run runs.Run) error {
	subject, text, post := announcementOf(run.Answer)
	if !post {
		return nil
	}
	if text == "" {
		text = subject
	}
	tree, err := p.Projects.Read(run.Tenant)
	if err != nil {
		return err
	}
	if !tree.Has(run.Project) {
		p.log.Warn("platform: a scheduled answer's project is gone", "tenant", run.Tenant, "run", run.ID, "project", run.Project)
		return p.heldBack(run, subject, text, "its project is gone")
	}
	where := p.whereOf(run.Tenant, tree, run.Project)
	if projects.EffectiveAgentPosts(tree, run.Project) == projects.AgentPostsPublish {
		_, err := p.postFromAgent(run.Tenant, inbox.DraftPart{
			Project: run.Project, Agent: run.Agent, Run: run.ID, Subject: subject, Text: text,
		}, "")
		switch {
		case errors.Is(err, inbox.ErrLimit):
			return p.heldBack(run, subject, text, where+" has posted all the announcements it may today")
		case err != nil:
			return err
		}
		return nil
	}
	drafts, err := p.countOpenDrafts(run.Tenant, run.Project)
	if err != nil {
		return err
	}
	if drafts >= MaxOpenDrafts {
		return p.heldBack(run, subject, text, fmt.Sprintf("the owners of %s already hold %d drafts", where, MaxOpenDrafts))
	}
	return p.completionInbox(run.Tenant, draftKey(run.ID), inbox.Message{
		Kind: inbox.KindAnnouncement, Subject: subject, Severity: inbox.Info,
		From: inbox.From{Kind: "agent", Name: run.Agent},
		// Only the project's owners decide, whoever they are when it is
		// read.
		Audience: []string{inbox.OwnersAudience(run.Project)},
		Source:   inbox.Source{Run: run.ID, Thread: run.Thread, Agent: run.Agent, Project: run.Project},
		Parts: []inbox.Part{{Type: inbox.PartDraft, Draft: &inbox.DraftPart{
			Project: run.Project, Agent: run.Agent, Run: run.ID, Subject: subject, Text: text,
		}}},
	}, p.now())
}

func draftKey(run string) string { return "draft:" + run }

// postFromAgent posts an announcement an agent wrote, in d's project, linked
// to the run that wrote it, through the platform's one way in (Announce).
// approvedBy is who published it from a draft, or "" for a post the project
// publishes as it comes.
func (p *Platform) postFromAgent(tenant string, d inbox.DraftPart, approvedBy string) (inbox.Message, error) {
	m, _, err := p.announce(tenant, d.Project, "answer:"+d.Run, inbox.From{Kind: "agent", Name: d.Agent, ApprovedBy: approvedBy},
		Announcement{Subject: d.Subject, Text: d.Text, Severity: inbox.Info, Run: d.Run}, p.now())
	return m, err
}

// openDrafts counts the drafts a project's owners have still to decide.
func (p *Platform) countOpenDrafts(tenant, project string) (int, error) {
	n := 0
	messages, err := p.Inbox.ReadOpen(tenant, inbox.KindAnnouncement)
	if err != nil {
		return 0, err
	}
	for _, m := range messages {
		for _, part := range m.Parts {
			if part.Type == inbox.PartDraft && part.Draft != nil && part.Draft.Project == project && part.State == inbox.PartOpen {
				n++
			}
		}
	}
	return n, nil
}

// heldBack sends a scheduled answer that could not be posted to the
// schedule's creator, saying why.
func (p *Platform) heldBack(run runs.Run, subject, text, why string) error {
	return p.sendToCreator(run, subject, "Not posted: "+why+".\n\n"+text)
}

// deliverToInbox sends the answer to the person who created the schedule, as
// a result only they are shown. A schedule with no creator on record has
// nobody to send it to, so nothing is sent.
func (p *Platform) deliverToInbox(run runs.Run) error {
	subject, text, post := announcementOf(run.Answer)
	if !post {
		return nil
	}
	// A one-line answer is its own subject, and still the message's body,
	// as every result has one.
	if text == "" {
		text = subject
	}
	return p.sendToCreator(run, subject, text)
}

// sendToCreator sends a result about a scheduled run to whoever created its
// schedule, the only one shown it.
func (p *Platform) sendToCreator(run runs.Run, subject, text string) error {
	to := wire.Meta(run.Tag())[metaCreatedBy]
	if to == "" {
		p.log.Warn("platform: a scheduled answer has nobody to go to", "tenant", run.Tenant, "run", run.ID, "schedule", run.Schedule)
		return nil
	}
	return p.sendTo(run, to, subject, text)
}

// sendTo sends a result about a scheduled run to one person, the only one
// shown it.
func (p *Platform) sendTo(run runs.Run, to, subject, text string) error {
	return p.completionInbox(run.Tenant, "result:"+run.ID, inbox.Message{
		Kind: inbox.KindResult, To: to, Subject: subject,
		From: inbox.From{Kind: "agent", Name: run.Agent}, Severity: inbox.Info,
		Source: inbox.Source{Run: run.ID, Thread: run.Thread, Agent: run.Agent, Project: run.Project},
		Parts:  []inbox.Part{{Type: inbox.PartText, State: inbox.PartInfo, Text: text}},
	}, run.UpdatedAt)
}

// announcementOf turns an agent's answer into what is posted: its first line
// is the subject and the rest is the text, each bounded. An answer that is
// nothing but NONE, whatever its case, punctuation or spacing, says there is
// nothing to post, and post is false. The answer is a model's text, so it is
// kept plain: control characters other than line breaks and tabs are dropped,
// and the subject is one line.
func announcementOf(answer string) (subject, text string, post bool) {
	answer = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, strings.ReplaceAll(answer, "\r\n", "\n"))
	answer = strings.TrimSpace(answer)
	if answer == "" || saysNone(answer) {
		return "", "", false
	}
	first, rest, _ := strings.Cut(answer, "\n")
	subject = strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(first), "#*_ ")), " ")
	if subject == "" {
		subject = strings.Join(strings.Fields(first), " ")
	}
	return clipRunes(subject, MaxAnnouncementSubject), clipRunes(strings.TrimSpace(rest), MaxAnnouncementText), true
}

// saysNone reports an answer that is only the word NONE.
func saysNone(s string) bool {
	word := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
	return word == "none"
}

// clipRunes shortens text to at most limit characters.
func clipRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return strings.TrimSpace(s[:i])
		}
		n++
	}
	return s
}

// decidesDrafts reports whether a caller decides an agent's drafts in a
// project: the right to change projects, and ownership of the project.
func decidesDrafts(tree *projects.Tree, who auth.Principal, project string) bool {
	return who.Can(auth.ProjectsWrite) && tree.Resolve(project, ReaderOf(who)).Role == projects.Owner
}

// ownsDraft refuses anyone but an owner of the draft's project: publishing
// puts the agent's words in front of everyone it reaches.
func (p *Platform) ownsDraft(who auth.Principal, d inbox.DraftPart) error {
	tree := p.Projects.Tree(who.Tenant)
	if decidesDrafts(tree, who, d.Project) {
		return nil
	}
	return fmt.Errorf("%w: deciding a draft needs projects:write, and you need to own %s", ErrForbidden, p.whereOf(who.Tenant, tree, d.Project))
}
