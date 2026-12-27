package platform

import (
	"errors"
	"fmt"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A conversation's memory (a session's: only sessions keep one) is what
// everyone answering in one conversation is sent beside it: decisions made there, constraints agreed, what is being
// worked on. Its notes are a tree of their own (memory.ConversationOwner),
// read by whoever reads the conversation and kept or removed by whoever may
// post in it. The memory agent proposes notes from each turn there; a
// proposal is sent to no one until a person approves it, unless the
// workspace keeps the memory agent's notes unasked.
//
// It never leaves the conversation: no project, agent or person is sent it,
// it is not among the workspace's proposals, it cannot be promoted, it is
// not part of a fork, an archive or a link that opens the session for
// someone else, and it is removed with the conversation. The memory agent is
// asked about a turn only when nothing on its branch acted with a person's
// own credential or private context (conversationNotesMayLearn), and what it
// proposes is filed only after the same check.

// forgetConversation removes what a conversation keeps of its own: its
// notes, their versions and proposals, and its tree from the listing.
func (p *Platform) forgetConversation(tenant, thread string) error {
	if err := p.Memory.Forget(tenant, memory.ConversationOwner(thread)); err != nil {
		return err
	}
	// And the summaries of its oldest turns (history_summary.go).
	if p.histories != nil {
		if err := p.histories.Delete(tenant, thread); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	// And the summary of its agent's transcript (compaction.go).
	if p.transcripts != nil {
		if err := p.transcripts.Delete(tenant, thread); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	// And the skills its agents were given (session_skills.go).
	return p.forgetSkills(tenant, thread)
}

// ConversationNotesView is a conversation's notes as one reader sees them.
type ConversationNotesView struct {
	Notes []memory.Note `json:"notes"`
	// CanWrite says whether the reader may add, approve and remove notes.
	CanWrite bool `json:"can_write"`
}

// conversationRead is the session's record when who reads it, and
// threads.ErrNotFound when they do not or it is not a session: only a
// session keeps notes of its own, since only a session has the routes that
// list and remove them.
func (p *Platform) conversationRead(who auth.Principal, id string) (threads.Thread, error) {
	if id == "" || !p.Seer(who).MemoryOwner(memory.ConversationOwner(id)) {
		return threads.Thread{}, fmt.Errorf("%w: thread %q", threads.ErrNotFound, id)
	}
	th, err := p.Threads.Get(who.Tenant, id)
	if err == nil && th.Session == nil {
		return threads.Thread{}, fmt.Errorf("%w: thread %q keeps no notes of its own", threads.ErrNotFound, id)
	}
	return th, err
}

// MayChangeConversationNotes reports whether who may change a conversation's
// notes: whoever may post in it, as a person (MayPost), with runs:write. A
// read-only archive's notes are kept as they are.
func (p *Platform) MayChangeConversationNotes(who auth.Principal, id string) error {
	if !who.Can(auth.RunsWrite) || who.Kind != auth.User {
		return fmt.Errorf("%w: only a person who may post here changes its notes", ErrForbidden)
	}
	th, err := p.conversationRead(who, id)
	if err != nil {
		return err
	}
	return p.MayPost(who, Place{Project: th.Project, Thread: th.ID})
}

// ConversationNotes are a conversation's notes, approved and proposed, as
// who reads them.
func (p *Platform) ConversationNotes(who auth.Principal, id string) (ConversationNotesView, error) {
	if _, err := p.conversationRead(who, id); err != nil {
		return ConversationNotesView{}, err
	}
	notes, err := p.Memory.List(who.Tenant, memory.ConversationOwner(id))
	if err != nil {
		return ConversationNotesView{}, err
	}
	if notes == nil {
		notes = []memory.Note{}
	}
	return ConversationNotesView{Notes: notes, CanWrite: p.MayChangeConversationNotes(who, id) == nil}, nil
}

// RememberInConversation keeps a note a person wrote in a conversation's
// memory, in use at once.
func (p *Platform) RememberInConversation(who auth.Principal, id, text string, details memory.Details) (memory.Note, error) {
	if err := p.MayChangeConversationNotes(who, id); err != nil {
		return memory.Note{}, err
	}
	return p.Memory.AddDetailed(who.Tenant, memory.ConversationOwner(id), text, memory.Person, memory.Approved, who.Subject, p.now(), details)
}

// ApproveConversationNotes puts the named proposals of a conversation in use.
func (p *Platform) ApproveConversationNotes(who auth.Principal, id string, ids []string) (int, error) {
	if err := p.MayChangeConversationNotes(who, id); err != nil {
		return 0, err
	}
	return p.Memory.Approve(who.Tenant, memory.ConversationOwner(id), ids, memory.Review{By: who.Subject, At: p.now()})
}

// ForgetConversationNote removes a note or a proposal from a conversation's
// memory.
func (p *Platform) ForgetConversationNote(who auth.Principal, id, note string) error {
	if err := p.MayChangeConversationNotes(who, id); err != nil {
		return err
	}
	return p.Memory.Remove(who.Tenant, memory.ConversationOwner(id), note)
}
