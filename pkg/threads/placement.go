package threads

import (
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/projects"

	"github.com/urmzd/humagen/pkg/state"
)

// MaxMoves bounds the immutable placement history of one conversation.
const MaxMoves = 100

// PlacementChange is internal history, committed atomically with the thread.
// It is intentionally absent from public thread responses.
type PlacementChange struct {
	By          string    `json:"by,omitempty"`
	Thread      string    `json:"thread"`
	Version     int       `json:"version"`
	FromProject string    `json:"from_project"`
	FromChannel string    `json:"from_channel"`
	Project     string    `json:"project"`
	Channel     string    `json:"channel"`
	At          time.Time `json:"at"`
}

func placementKey(thread string, version int) string {
	return keyPlacement + thread + ":" + state.Seq(int64(version))
}

// UpdateMovingAs records the actor with an atomic private-conversation move.
func (s *Store) UpdateMovingAs(tenant, id string, version int, by string, at time.Time, fn func(*Thread) error) (Thread, error) {
	return s.update(tenant, id, version, at, func(t *Thread) error {
		if err := fn(t); err != nil {
			return err
		}
		t.movedBy = by
		return nil
	}, true)
}

// PlacePrivateOffline files one legacy private thread in its owner's personal
// project. The caller must stop writers and verify the project, surface audience,
// and absence of related threads inside the same transaction.
func (s *Store) PlacePrivateOffline(tenant, id, owner, project string, at time.Time) (bool, error) {
	if owner == "" || !projects.ValidName(project) {
		return false, ErrInvalid
	}
	moved := false
	_, err := s.edit(tenant, id, func(next *head, w *write) error {
		moved = false
		if next.Project != projects.Root || next.Visibility != Private ||
			next.CreatedBy != owner || next.Archive != nil || next.ReadOnly ||
			next.Fork != nil || next.Import != nil || next.Announcement != "" ||
			(next.Session != nil && SessionParent(next.Session.Parent)) {
			return state.ErrUnchanged
		}
		for _, p := range next.Participants {
			if p.Kind == Person && p.Name != owner {
				return state.ErrUnchanged
			}
		}
		if next.PrivateForMore || next.TranscriptPrivateForMore || next.PostersMore {
			return state.ErrUnchanged
		}
		for _, subjects := range [][]string{next.PrivateFor, next.TranscriptPrivateFor, next.Posters} {
			if slices.ContainsFunc(subjects, func(subject string) bool { return subject != owner }) {
				return state.ErrUnchanged
			}
		}
		if !next.PostersKept {
			for after := ""; ; {
				page, more, err := s.Messages(tenant, id, after, MaxPage)
				if err != nil {
					return err
				}
				if slices.ContainsFunc(page, func(m Message) bool { return m.By != owner }) {
					return state.ErrUnchanged
				}
				if more == "" {
					break
				}
				after = more
			}
		}
		old := next.Thread
		next.Project, next.Channel = project, projects.General
		next.Version++
		next.movedBy = owner
		if err := next.validate(); err != nil {
			return err
		}
		if err := s.place(tenant, old, next, w, at); err != nil {
			return err
		}
		moved = true
		return nil
	})
	return moved && err == nil, err
}
