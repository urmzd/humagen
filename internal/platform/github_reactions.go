package platform

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"

	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/state"
)

// reactionOwners is github.ReactionOwners on the platform's state: one record
// per subject, so every replica reads and changes a subject's owners at one
// version.
type reactionOwners struct {
	table *state.Table[reactionSubjectRecord]
	log   *slog.Logger
}

var _ github.ReactionOwners = reactionOwners{}

// reactionSubjectRecord is the App's reactions on one subject, by GitHub id.
type reactionSubjectRecord struct {
	Reactions map[string]ownedReaction `json:"reactions,omitempty"`
}

type ownedReaction struct {
	Content string   `json:"content"`
	Owners  []string `json:"owners"`
}

// A subject holds one reaction of the App per content, eight at most, so
// maxSubjectReactions is never reached in use. A final status gains one
// owner per run that ends on it and keeps them; past maxReactionOwners the
// oldest is let go, which matters only if every newer owner releases it.
const (
	maxSubjectReactions = 64
	maxReactionOwners   = 128
)

var errTooManyReactions = errors.New("platform: too many reactions kept on one subject")

// newReactionOwners keeps owners in st, or in memory when there is no store,
// as a server with no state configured keeps everything else.
func newReactionOwners(st state.Store, log *slog.Logger) reactionOwners {
	if st == nil {
		st = state.NewMemory()
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return reactionOwners{table: state.NewTable[reactionSubjectRecord](st, "github_reactions"), log: log}
}

func reactionSubjectKey(subject string) string { return "subject:" + surfaceHash(subject) }

// change applies fn to a copy of subject's reactions and writes the result.
func (o reactionOwners) change(tenant, subject string, fn func(reactions map[string]ownedReaction) error) error {
	_, err := o.table.Update(tenant, reactionSubjectKey(subject), func(v reactionSubjectRecord, _ bool) (reactionSubjectRecord, error) {
		reactions := make(map[string]ownedReaction, len(v.Reactions)+1)
		for k, r := range v.Reactions {
			r.Owners = slices.Clone(r.Owners)
			reactions[k] = r
		}
		if err := fn(reactions); err != nil {
			return v, err
		}
		return reactionSubjectRecord{Reactions: reactions}, nil
	})
	return err
}

func (o reactionOwners) Subject(tenant, subject string) (map[int64]github.OwnedReaction, error) {
	row, err := o.table.Lookup(tenant, reactionSubjectKey(subject))
	if errors.Is(err, state.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[int64]github.OwnedReaction, len(row.Value.Reactions))
	for raw, r := range row.Value.Reactions {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			out[id] = github.OwnedReaction{Content: r.Content, Owners: slices.Clone(r.Owners)}
		}
	}
	return out, nil
}

func (o reactionOwners) Own(tenant, subject string, id int64, content string, owners ...string) error {
	var dropped int
	err := o.change(tenant, subject, func(reactions map[string]ownedReaction) error {
		dropped = 0
		key := strconv.FormatInt(id, 10)
		r, found := reactions[key]
		if !found && len(reactions) >= maxSubjectReactions {
			return errTooManyReactions
		}
		added := false
		for _, owner := range owners {
			if !slices.Contains(r.Owners, owner) {
				r.Owners = append(r.Owners, owner)
				added = true
			}
		}
		if found && !added && r.Content == content {
			return state.ErrUnchanged
		}
		r.Content = content
		if n := len(r.Owners) - maxReactionOwners; n > 0 {
			r.Owners, dropped = r.Owners[n:], n
		}
		reactions[key] = r
		return nil
	})
	if err == nil && dropped > 0 {
		o.log.Info("platform: a GitHub reaction has more owners than are kept, the oldest are let go",
			"tenant", tenant, "subject", subject, "reaction", id, "content", content, "kept", maxReactionOwners, "let_go", dropped)
	}
	return err
}

func (o reactionOwners) Release(tenant, subject, delivery string, id int64) (bool, string, error) {
	var last bool
	var content string
	err := o.change(tenant, subject, func(reactions map[string]ownedReaction) error {
		last, content = false, ""
		key := strconv.FormatInt(id, 10)
		r, found := reactions[key]
		if !found || !slices.Contains(r.Owners, delivery) {
			return state.ErrUnchanged
		}
		r.Owners = slices.DeleteFunc(r.Owners, func(owner string) bool { return owner == delivery })
		reactions[key] = r
		last, content = len(r.Owners) == 0, r.Content
		return nil
	})
	if err != nil {
		return false, "", err
	}
	return last, content, nil
}

func (o reactionOwners) Drop(tenant, subject string, id int64) ([]string, error) {
	var owners []string
	err := o.change(tenant, subject, func(reactions map[string]ownedReaction) error {
		key := strconv.FormatInt(id, 10)
		r, found := reactions[key]
		if !found {
			owners = nil
			return state.ErrUnchanged
		}
		owners = slices.Clone(r.Owners)
		delete(reactions, key)
		return nil
	})
	return owners, err
}

func (o reactionOwners) Forget(tenant, subject string, ids []int64) error {
	return o.change(tenant, subject, func(reactions map[string]ownedReaction) error {
		before := len(reactions)
		for _, id := range ids {
			delete(reactions, strconv.FormatInt(id, 10))
		}
		if len(reactions) == before {
			return state.ErrUnchanged
		}
		return nil
	})
}
