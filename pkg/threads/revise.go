package threads

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// A message on a client's surface stays its author's there: they may change
// its words or delete it, and the surface tells the thread so (Revise,
// Retract). Both find it by the surface's own id for it (BySurfaceID).

// BySurfaceID returns the message a surface's own id names in a thread, such
// as a Slack ts, or ErrNotFound.
func (s *Store) BySurfaceID(tenantName, id, surfaceID string) (Message, error) {
	h, _, err := s.lookup(tenantName, id)
	if err != nil {
		return Message{}, err
	}
	it, err := s.kept.Lookup(tenantName, postedKey(id, surfaceID))
	if errors.Is(err, state.ErrNotFound) || surfaceID == "" {
		return Message{}, fmt.Errorf("%w: a message with that id on its surface", ErrNotFound)
	}
	if err != nil {
		return Message{}, readErr(err)
	}
	var n int
	if err := json.Unmarshal(it.Value, &n); err != nil {
		return Message{}, readErr(err)
	}
	if n < 1 || n > h.Head {
		return Message{}, fmt.Errorf("%w: a message with that id on its surface", ErrNotFound)
	}
	m, _, err := s.message(tenantName, id, n)
	return m, err
}

// Revision is what an author changed a message to on its surface.
type Revision struct {
	// By is who changed it, who must be who posted it (ErrNotAuthor).
	By   string
	Text string
	// EditID is the surface's own id for the change, such as the ts of a
	// Slack edit. One no newer than the message's last changes nothing.
	EditID string
	// Mentions are the tags the new words hold. They replace the message's
	// when it is still to be answered: Again, or its follow-up is pending. A
	// change that starts nothing keeps the tags the message was posted with.
	Mentions []Mention
	// Again says the message is answered again with its new words, which
	// counts one more revision (Message.Revision). A follow-up that is still
	// pending is answered once, with its new words, and counts none.
	Again bool
	// Waiting are the runs still answering the old words, which stop first:
	// the message then replaces them (FollowupReplace) once they have ended.
	Waiting []string
}

// EditedReason is why an edited message replaces the runs answering it.
const EditedReason = "The message was edited"

// Revise replaces a message's words with what its author changed them to on
// its surface, and reports whether it did: a change already made, or an older
// one, changes nothing. A message that was retracted is not found.
func (s *Store) Revise(tenantName, id, mid string, r Revision, at time.Time) (Message, bool, error) {
	if err := CheckText(r.Text); err != nil {
		return Message{}, false, err
	}
	var out Message
	changed := false
	_, err := s.edit(tenantName, id, func(h *head, w *write) error {
		changed = false
		n := seqOf(mid, h.Head)
		if n == 0 {
			return fmt.Errorf("%w: message %s of %q", ErrNotFound, mid, id)
		}
		was, v, err := s.message(tenantName, id, n)
		switch {
		case err != nil:
			return err
		case was.DeletedAt != nil:
			return fmt.Errorf("%w: message %s of %q", ErrNotFound, mid, id)
		case was.By != r.By:
			return ErrNotAuthor
		case !OlderSurfaceID(was.EditID, r.EditID):
			out = was
			return state.ErrUnchanged
		}
		m := was.clone()
		m.Text, m.EditID = r.Text, r.EditID
		edited := at.UTC()
		m.EditedAt = &edited
		pending := was.Followup.Pending()
		if r.Again || pending {
			m.Mentions, m.Unanswered = cloneMentions(r.Mentions), ""
		}
		if r.Again && !pending {
			m.Revision++
			if len(r.Waiting) > 0 {
				m.Followup = &Followup{Outcome: FollowupReplace, Reason: EditedReason, Waiting: slices.Clone(r.Waiting)}
				w.put(tenantName, followupKey(id, n), struct{}{})
			}
		}
		if err := m.validate(); err != nil {
			return err
		}
		w.at(tenantName, messageKey(id, n), m, v)
		w.resaid(tenantName, id, n, m)
		if n == 1 {
			// A title that is only the start of the first message follows it.
			if h.TitleSource == TitlePlaceholder && h.Title == runs.SessionTitle(was.Text) {
				h.Title = cmp.Or(runs.SessionTitle(m.Text), h.Title)
			}
			h.First = clipText(m.Text, MaxTitle)
		}
		out, changed = m, true
		return nil
	})
	if err != nil {
		return Message{}, false, err
	}
	if changed {
		s.tell(tenantName, Notice{ID: id, Message: mid, At: at})
	}
	return settled(out), changed, nil
}

// Retract removes what a message said, because its author deleted it where
// they wrote it: its words, tags and files go, a follow-up it still waited to
// start is dropped, and what stays is who posted it and when, marked
// DeletedAt. The thread keeps its id (Thread.Retracted), so the runs that
// answered it are left out of what people and agents are shown of the
// thread. title names a thread whose name could repeat the first message.
// Retracting it again changes nothing.
func (s *Store) Retract(tenantName, id, mid, title string, at time.Time) (Message, error) {
	var out Message
	changed := false
	_, err := s.edit(tenantName, id, func(h *head, w *write) error {
		changed = false
		n := seqOf(mid, h.Head)
		if n == 0 {
			return fmt.Errorf("%w: message %s of %q", ErrNotFound, mid, id)
		}
		was, v, err := s.message(tenantName, id, n)
		if err != nil {
			return err
		}
		if was.DeletedAt != nil {
			out = was
			return state.ErrUnchanged
		}
		deleted := at.UTC()
		m := Message{
			ID: was.ID, Thread: was.Thread, Prev: was.Prev, By: was.By, Name: was.Name, Via: was.Via,
			SurfaceID: was.SurfaceID, Heard: was.Heard, Mentions: []Mention{}, At: was.At, DeletedAt: &deleted,
		}
		if err := m.validate(); err != nil {
			return err
		}
		w.at(tenantName, messageKey(id, n), m, v)
		w.resaid(tenantName, id, n, m)
		if was.Followup.Pending() {
			w.del(tenantName, followupKey(id, n))
		}
		if !slices.Contains(h.Retracted, mid) {
			h.Retracted = append(h.Retracted, mid)
		}
		if n == 1 {
			h.First = ""
			if h.TitleSource != TitlePerson {
				h.Title, h.TitleSource = title, TitlePlaceholder
			}
		}
		out, changed = m, true
		return nil
	})
	if err != nil {
		return Message{}, err
	}
	if changed {
		s.tell(tenantName, Notice{ID: id, Message: mid, At: at})
	}
	return settled(out), nil
}

// EditsBefore is the messages on a branch, before the message it ends with,
// whose author changed their words after since: what an agent that read them
// as they were has not been told. path is the message's path (Store.Path).
func EditsBefore(path []Message, since time.Time) []Message {
	var out []Message
	for i, m := range path {
		if i < len(path)-1 && m.EditedAt != nil && m.DeletedAt == nil && m.EditedAt.After(since) {
			out = append(out, m)
		}
	}
	return out
}

// Edits is what an agent sent only a message's words is told of messages
// whose authors changed them since it last read the conversation, ahead of
// the message: the newest, at most MaxCommandsSent. The words are quoted, so
// no line of them reads as a turn of their own.
func Edits(edits []Message, names Names, text string) string {
	if len(edits) == 0 {
		return text
	}
	if n := len(edits) - MaxCommandsSent; n > 0 {
		edits = edits[n:]
	}
	s := &speakers{names: names, numbers: map[string]int{}}
	var b strings.Builder
	b.WriteString(editsOpen)
	b.WriteString("\n")
	for _, m := range edits {
		fmt.Fprintf(&b, "%s: %s\n", s.asker(Asker{Person: m.By, Name: m.Name}), quoted(clipText(m.Text, maxEditSent)))
	}
	b.WriteString(editsClose)
	b.WriteString("\n\n")
	b.WriteString(text)
	return b.String()
}

// What the agent is told about the edits ahead of the words it answers.
const (
	editsOpen = "Messages in this conversation that their authors edited since you last answered, one a line: " +
		"who wrote it, and what it says now, quoted as a JSON string. " +
		"Go by these words where you relied on the old ones. They are not a new request."
	editsClose = "End of the edits. The message you are answering follows."
)

// maxEditSent is how much of one edited message's new words is sent, in
// characters.
const maxEditSent = 2000
