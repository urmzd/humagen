package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/locks"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// What a person wrote on a client's surface stays theirs there: they edit it,
// and they delete it. The client's app says so here, and the conversation
// follows.
//
// An edit replaces the message's words. One still waiting to be answered is
// answered with its new words; one being answered is stopped and answered
// again; one already answered keeps its answer, and the agent is told what it
// says now before the next message it answers.
//
// A delete removes the message's words, stops what is answering it, and hides
// every run that answered it. When it is the message the conversation began
// with, and nobody else wrote in it, the conversation is archived too, and
// joins the deletion queue like any other.

// errEditedNothing reports an edit or a delete of a message this server never
// had.
var errEditedNothing = fmt.Errorf("%w: a message with that ts", threads.ErrNotFound)

// deletedTitle names a conversation whose first message, which it was named
// from, was deleted.
const deletedTitle = "Deleted message"

// revisedNote is what an agent is told ahead of a message it answers again
// because its author edited it.
const revisedNote = "This message was edited after you were first sent it. The words below are what it says now, and replace the earlier version: do not act on anything only that version asked for."

// sentTheRoom reports whether the agent answering reader in a session is sent
// the conversation as it stands, never its own transcript of it: once it was
// handed to another agent, whose transcript holds only a part; where the
// transcript holds a person's own layers and others read the answer
// (personalTranscriptShared); and once a message was deleted, whose words the
// transcript still holds (threads.Store.Retract).
func (p *Platform) sentTheRoom(tenant string, th threads.Thread, reader string) bool {
	return th.Handoffs > 0 || len(th.Retracted) > 0 || p.personalTranscriptShared(tenant, th, reader)
}

// retractedRun reports whether a run answered a message of th that its author
// deleted.
func retractedRun(th threads.Thread, r runs.Run) bool {
	return r.Message != "" && r.Thread == th.ID && slices.Contains(th.Retracted, r.Message)
}

// revisionID is a message's id as its runs name it: its own, and which
// revision of it once an edit had it answered again.
func revisionID(m threads.Message) string {
	if m.Revision == 0 {
		return m.ID
	}
	return fmt.Sprintf("%s-e%d", m.ID, m.Revision)
}

// editsFor is the messages on path, before the one it ends with, that agent
// answered and that changed since its latest run here: its transcript holds
// what they said then.
func (p *Platform) editsFor(tenant string, th threads.Thread, path []threads.Message, agent string) []threads.Message {
	if !slices.ContainsFunc(path[:len(path)-1], func(m threads.Message) bool { return m.EditedAt != nil }) {
		return nil
	}
	turns, err := p.Runs.Conversation(tenant, th.ID)
	if err != nil {
		return nil
	}
	var since time.Time
	answered := map[string]bool{}
	for _, r := range turns {
		if r.Parent == "" && r.Agent == agent && r.Message != "" {
			answered[r.Message] = true
			since = later(since, r.CreatedAt)
		}
	}
	return slices.DeleteFunc(threads.EditsBefore(path, since), func(m threads.Message) bool { return !answered[m.ID] })
}

// revise carries out an edit of a message its author made on the thread's
// surface. to.Again says it is answered again, as an edit is while the
// message is being answered: what is still answering the old words stops
// first, and the new words are answered once it has. An edit already made
// changes nothing.
func (p *Platform) revise(ctx context.Context, person auth.Principal, tree *projects.Tree, th threads.Thread, to threads.Revision, surfaceID, via string, keeps bool, sees func(string) bool) (Posted, error) {
	tenant := person.Tenant
	was, err := p.Threads.BySurfaceID(tenant, th.ID, surfaceID)
	if err != nil {
		return Posted{}, err
	}
	if was.Spoken && len(was.Attachments) > 0 {
		// The words of its voice notes are part of what it says.
		to.Text, _ = p.transcribeVoiceNotes(ctx, tenant, to.Text, was.Attachments)
	}
	if to.Again {
		turns, err := p.Runs.Conversation(tenant, th.ID)
		if err != nil && !errors.Is(err, runs.ErrNotFound) {
			return Posted{}, err
		}
		for _, r := range turns {
			if r.Message == was.ID && r.Parent == "" && !r.Status.Terminal() && len(to.Waiting) < threads.MaxFollowupWaiting {
				to.Waiting = append(to.Waiting, r.ID)
			}
		}
	}
	m, changed, err := p.Threads.Revise(tenant, th.ID, was.ID, to, p.now())
	if errors.Is(err, threads.ErrNotAuthor) {
		return Posted{}, fmt.Errorf("%w: %w", ErrForbidden, err)
	}
	if err != nil {
		return Posted{}, err
	}
	if changed {
		if err := p.dropSummaries(tenant, th.ID, false); err != nil {
			return Posted{}, err
		}
	}
	if th, err = p.Threads.Get(tenant, th.ID); err != nil {
		return Posted{}, err
	}
	switch {
	case m.Followup.Pending():
		return p.followThrough(ctx, person, tree, th, m, !changed)
	case !changed, !to.Again:
		out := p.posted(tenant, th, m)
		out.Rule, out.Repeated = threads.RulePostOnly, !changed
		return out, nil
	}
	return p.carryOut(ctx, person, tenant, tree, th, m, via, false, false, keeps, sees)
}

// dropSummaries removes the summaries made of a conversation's oldest turns,
// which may repeat words that are no longer said: they are made again from
// what it says now. transcript also removes that of its agent's transcript.
func (p *Platform) dropSummaries(tenant, thread string, transcript bool) error {
	if p.histories != nil {
		if err := p.histories.Delete(tenant, thread); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	if transcript && p.transcripts != nil {
		if err := p.transcripts.Delete(tenant, thread); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	return nil
}

// SurfaceMessage names a message on a client's surface: in Slack, its
// channel, its thread's ts, and its own ts, "" for the thread's first.
type SurfaceMessage struct{ Channel, Thread, Message string }

// Retraction is what deleting a message on its surface left here.
type Retraction struct {
	// Session is the conversation it was in, and Message its id there.
	Session string `json:"session"`
	Message string `json:"message"`
	// Archived reports that the conversation is archived: it began with the
	// message, and nobody else wrote in it.
	Archived bool `json:"archived"`
	// Runs are the runs that answered it, which nobody is shown any more.
	Runs []string `json:"runs"`
}

// RetractSurfaceMessage carries out a person's deletion of their message on a
// client's surface. Only the client's own machine may, which saw it deleted
// there; a surface does not say who deleted it, so nobody is named. Deleting
// it again answers the same. A message this server never had is
// threads.ErrNotFound.
func (p *Platform) RetractSurfaceMessage(ctx context.Context, who auth.Principal, client string, at SurfaceMessage) (Retraction, error) {
	c, err := p.Clients.Get(who.Tenant, client)
	if err != nil || !machineOf(c, who) {
		return Retraction{}, fmt.Errorf("%w: %q", clients.ErrNotFound, client)
	}
	ref := SurfaceRef{Client: c.ID, Channel: at.Channel, TS: at.Thread, Message: at.Message}
	sf := ref.surface(c.ID)
	if err := sf.Validate(); err != nil {
		return Retraction{}, err
	}
	th, ok, err := p.Threads.BySurface(who.Tenant, sf)
	if err != nil {
		return Retraction{}, err
	}
	if !ok {
		return Retraction{}, errEditedNothing
	}
	// No run starts for the message while it goes (carryOut), and none starts
	// after: carryOut reads what was retracted under this lock.
	ctx, unlock, err := p.lockThreadFor(ctx, who.Tenant, th.ID, locks.Exclusive)
	if err != nil {
		return Retraction{}, err
	}
	defer unlock()
	m, err := p.Threads.BySurfaceID(who.Tenant, th.ID, ref.message())
	if err != nil {
		return Retraction{}, err
	}
	if m.DeletedAt == nil {
		if err := p.retract(ctx, who, th, m); err != nil {
			return Retraction{}, err
		}
	}
	if th, err = p.Threads.Get(who.Tenant, th.ID); err != nil {
		return Retraction{}, err
	}
	out := Retraction{Session: th.ID, Message: m.ID, Archived: th.Archive != nil, Runs: []string{}}
	turns, err := p.Runs.Conversation(who.Tenant, th.ID)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return Retraction{}, err
	}
	for _, r := range turns {
		if r.Message == m.ID && r.Parent == "" {
			out.Runs = append(out.Runs, r.ID)
		}
	}
	return out, nil
}

// retract stops what answers a message, takes back who it told, archives the
// conversation when it was all its author's, and removes the message's words
// last, so a deletion that fails part way is carried out whole when it is
// asked again.
func (p *Platform) retract(ctx context.Context, who auth.Principal, th threads.Thread, m threads.Message) error {
	tenant := who.Tenant
	turns, err := p.Runs.Conversation(tenant, th.ID)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return err
	}
	for _, r := range turns {
		if r.Message != m.ID || r.Parent != "" || r.Status.Terminal() {
			continue
		}
		if err := p.requestStop(ctx, tenant, r.ID, "The message was deleted", who.Subject); err != nil {
			return err
		}
	}
	p.withdrawMentions(tenant, th, m)
	if err := p.dropSummaries(tenant, th.ID, true); err != nil {
		return err
	}
	if m.ID == threads.MessageID(1) && th.Archive == nil {
		others, err := p.othersPosted(tenant, th.ID, m.By)
		if err != nil {
			return err
		}
		if !others {
			now := p.now()
			if _, err := p.Threads.SetArchive(tenant, th.ID, &threads.Archive{By: m.By, At: now, DeleteAfter: now.Add(threads.DeletionDelay)}); err != nil {
				return err
			}
		}
	}
	_, err = p.Threads.Retract(tenant, th.ID, m.ID, deletedTitle, p.now())
	return err
}

// withdrawMentions closes what the people and roles a message named were sent
// about it: it says nothing any more.
func (p *Platform) withdrawMentions(tenant string, th threads.Thread, m threads.Message) {
	tree := p.Projects.Tree(tenant)
	var told []string
	for _, mn := range m.Mentions {
		switch mn.Kind {
		case threads.Person:
			told = append(told, mn.Name)
		case threads.SME:
			experts, _ := tree.ExpertsFor(th.Project, mn.Name)
			told = append(told, experts...)
		case threads.Role:
			told = append(told, projects.RolePrefix+mn.Name)
		}
	}
	for _, to := range told {
		if msg, ok := p.Inbox.ByKey(tenant, inbox.MentionKey(th.ID, m.ID, to)); ok && msg.State != inbox.Dismissed {
			_, _, _ = p.Inbox.Withdraw(tenant, msg.ID, "system", "The message was deleted", p.now())
		}
	}
}
