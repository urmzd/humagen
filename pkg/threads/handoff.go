package threads

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// SetWhoAnswers sets who answers a conversation's messages that tag no
// agent: one of WhoAnswersModes, or "" for the default WhoAnswersOf derives.
// It is a setting, as the approval mode is: the record's version and when it
// was last active stay. A read-only conversation takes no messages to answer.
func (s *Store) SetWhoAnswers(tenantName, id, mode string, at time.Time) (Thread, error) {
	if mode != "" && !slices.Contains(WhoAnswersModes, mode) {
		return Thread{}, fmt.Errorf("%w: who answers is %s", ErrInvalid, strings.Join(WhoAnswersModes, ", "))
	}
	changed := false
	h, err := s.edit(tenantName, id, func(h *head, _ *write) error {
		changed = false
		if h.ReadOnly {
			return fmt.Errorf("%w: a read-only conversation takes no messages", ErrInvalid)
		}
		if h.WhoAnswers == mode {
			return state.ErrUnchanged
		}
		h.WhoAnswers, changed = mode, true
		return nil
	})
	if err != nil {
		return Thread{}, err
	}
	if changed {
		s.tell(tenantName, Notice{ID: id, At: at})
	}
	return h.Thread, nil
}

// HandOff hands a session to another agent from now on, and records it in
// the conversation as m: a message whose Handoff names the agent that
// answered the session (Thread.Answering) and the one that answers it now,
// posted by the person who handed it. Both are written at once, at the
// version read (ErrVersion), and the version moves, as for a change of a
// default. The turns already taken keep the agent that took them. The poster
// joins, as by posting; the agent joins once it answers.
func (s *Store) HandOff(tenantName, id string, version int, m Message, at time.Time) (Thread, Message, error) {
	if m.Handoff == nil {
		return Thread{}, Message{}, fmt.Errorf("%w: a handoff names the agents it is between", ErrInvalid)
	}
	m, err := posting(m, at)
	if err != nil {
		return Thread{}, Message{}, err
	}
	var out Message
	h, err := s.edit(tenantName, id, func(next *head, w *write) error {
		switch {
		case next.Session == nil:
			return fmt.Errorf("%w: only a session is handed off", ErrInvalid)
		case next.ReadOnly:
			return fmt.Errorf("%w: an archive accepts no messages", ErrInvalid)
		case next.Version != version:
			return fmt.Errorf("%w: %q is at version %d, not %d", ErrVersion, id, next.Version, version)
		case next.Answering() != m.Handoff.From:
			return fmt.Errorf("%w: @%s answers this session, not @%s", ErrInvalid, next.Answering(), m.Handoff.From)
		case next.Head >= MaxMessages:
			return fmt.Errorf("%w: it holds %d messages", ErrFull, MaxMessages)
		}
		msg := m.clone()
		n := next.Head + 1
		msg.ID, msg.Thread, msg.Prev = MessageID(n), id, ""
		if next.Head > 0 {
			msg.Prev = MessageID(next.Head)
		}
		if n == 1 {
			next.First = clipText(msg.Text, MaxTitle)
		}
		if !next.has(Person, msg.By) && len(next.Participants) < MaxHeld {
			next.Participants = append(next.Participants, Participant{Kind: Person, Name: msg.By, At: at})
		}
		next.Default, next.Agents, next.Mode = m.Handoff.To, []string{m.Handoff.To}, ""
		next.Handoffs++
		next.Version++
		next.Head, next.UpdatedAt = n, at
		if err := next.validate(); err != nil {
			return err
		}
		w.at(tenantName, messageKey(id, n), msg, 0)
		w.said(tenantName, id, msg.Text)
		out = msg
		return nil
	})
	if err != nil {
		return Thread{}, Message{}, err
	}
	s.tell(tenantName, Notice{ID: id, Message: out.ID, At: at})
	return h.Thread, settled(out), nil
}
