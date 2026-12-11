package memory

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// Changes a person asks for in words.
//
// A person may ask for memory to change in their own words ("forget the old
// deploy steps", "add that releases happen on Tuesdays"). Nothing they ask
// for is written at once: each change is a proposal, kept or discarded like
// any other, so a change in words is reviewed as a change by hand is seen.
// Keeping an edit puts its text in the note's place, under the note's id, as
// a correction does; keeping a forget removes the note.

// Op is what a change does.
type Op string

const (
	// OpAdd proposes a new note.
	OpAdd Op = "add"
	// OpEdit proposes new text for an approved note.
	OpEdit Op = "edit"
	// OpForget proposes removing an approved note.
	OpForget Op = "forget"
)

// MaxChanges bounds the changes one request proposes.
const MaxChanges = 5

// Change is one change to an owner's notes, for a person to keep or discard.
type Change struct {
	Op Op `json:"op"`
	// ID is the approved note an edit or a forget is for.
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
	Kind Kind   `json:"kind,omitempty"`
}

// Propose files changes as proposals, by whoever asked for them, and returns
// the proposals filed, in the order asked. A change that names no approved
// note, that changes nothing, that repeats a note or a proposal already held,
// or whose text is not fit for a note (ErrInvalid, ErrSensitive) is left out.
// At most MaxChanges are filed; more is ErrInvalid.
func (s *Store) Propose(tenant, owner string, changes []Change, by string, at time.Time) ([]Note, error) {
	if len(changes) > MaxChanges || by == "" || at.IsZero() {
		return nil, ErrInvalid
	}
	// Text is cleaned before the write, which may run more than once.
	type cleaned struct {
		Change
		ok bool
	}
	asked := make([]cleaned, len(changes))
	for i, c := range changes {
		asked[i].Change = c
		switch c.Op {
		case OpAdd, OpEdit:
			text, err := clean(c.Text)
			if err != nil {
				if errors.Is(err, ErrInvalid) || errors.Is(err, ErrSensitive) {
					continue
				}
				return nil, err
			}
			if c.Kind != "" && !validKind(c.Kind) {
				continue
			}
			asked[i].Text, asked[i].ok = text, c.Op == OpAdd || c.ID != ""
		case OpForget:
			asked[i].ok = c.ID != ""
		}
	}
	var filed []Note
	_, err := s.change(tenant, owner, func(notes []Note) ([]Note, error) {
		filed = nil
		next := nextSeq(notes)
		held := func(text string) bool {
			return slices.ContainsFunc(notes, func(n Note) bool { return strings.EqualFold(n.Text, text) })
		}
		for _, c := range asked {
			if !c.ok {
				continue
			}
			// The person asked for it: it is theirs, worded for them.
			note := Note{ID: "m_" + rand.Text(), Source: Person, Status: Pending, By: by, At: at, seq: next}
			switch c.Op {
			case OpAdd:
				if held(c.Text) {
					continue
				}
				note.Text, note.Kind = c.Text, c.Kind
			case OpEdit, OpForget:
				i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == c.ID && n.Status == Approved })
				if i < 0 {
					continue
				}
				target := notes[i]
				// One open proposal for a note's change at a time.
				if slices.ContainsFunc(notes, func(n Note) bool { return n.Status == Pending && n.Replaces == target.ID }) {
					continue
				}
				note.Replaces, note.Kind = target.ID, target.Kind
				if c.Op == OpForget {
					note.Text, note.Forget = target.Text, true
					break
				}
				if strings.EqualFold(c.Text, target.Text) && (c.Kind == "" || c.Kind == target.Kind) || held(c.Text) && !strings.EqualFold(c.Text, target.Text) {
					continue
				}
				note.Text = c.Text
				if c.Kind != "" {
					note.Kind = c.Kind
				}
			}
			if note.Kind == "" {
				note.Kind = Fact
			}
			var err error
			if notes, err = makeRoom(notes, Pending); err != nil {
				return nil, err
			}
			next++
			notes = append(notes, note)
			filed = append(filed, note)
		}
		return notes, nil
	})
	if err != nil {
		return nil, err
	}
	return filed, nil
}

func validKind(k Kind) bool {
	return k == Fact || k == Decision || k == Preference || k == PersonKind || k == Risk
}

// SetOff turns an owner's memory off, or back on. Off, its notes are kept
// and can be read and changed, but they are not sent to a turn and nothing
// is proposed for it after one. Deleting the notes leaves it as it is.
func (s *Store) SetOff(tenant, owner string, off bool) error {
	if _, err := TreeOf(owner); err != nil {
		return err
	}
	if _, err := s.kept.Update(tenant, owner, func(cur stored, _ bool) (stored, error) {
		if cur.Off == off {
			return cur, state.ErrUnchanged
		}
		cur.Off = off
		cur.Exported = true
		return cur, nil
	}); err != nil {
		return fmt.Errorf("memory: write: %w", err)
	}
	return nil
}

// Off reports whether an owner's memory is turned off (SetOff).
func (s *Store) Off(tenant, owner string) (bool, error) {
	k, err := s.kept.Lookup(tenant, owner)
	if errors.Is(err, state.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("memory: read: %w", err)
	}
	return k.Value.Off, nil
}
