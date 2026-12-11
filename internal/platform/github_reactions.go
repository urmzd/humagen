package platform

import (
	"errors"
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
}

var _ github.ReactionOwners = reactionOwners{}

// reactionSubjectRecord is the app's reactions on one subject that a
// delivery owns, by GitHub id.
type reactionSubjectRecord struct {
	Reactions map[string]ownedReaction `json:"reactions,omitempty"`
}

type ownedReaction struct {
	Content string   `json:"content"`
	Owners  []string `json:"owners"`
}

// A subject holds a reaction per content at most, eight of them, and one
// owner per run on it. Both are bounded so a record cannot grow without end;
// past the bound the oldest owner is let go.
const (
	maxSubjectReactions = 64
	maxReactionOwners   = 128
)

var errTooManyReactions = errors.New("platform: too many reactions kept on one subject")

func newReactionOwners(st state.Store) reactionOwners {
	return reactionOwners{table: state.NewTable[reactionSubjectRecord](st, "github_reactions")}
}

func reactionSubjectKey(subject string) string { return "subject:" + surfaceHash(subject) }

func (o reactionOwners) Owned(tenant, subject, delivery string) (map[int64]string, error) {
	row, err := o.table.Lookup(tenant, reactionSubjectKey(subject))
	if errors.Is(err, state.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for raw, r := range row.Value.Reactions {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || !slices.Contains(r.Owners, delivery) {
			continue
		}
		out[id] = r.Content
	}
	return out, nil
}

func (o reactionOwners) Own(tenant, subject, delivery string, id int64, content string) error {
	_, err := o.table.Update(tenant, reactionSubjectKey(subject), func(v reactionSubjectRecord, _ bool) (reactionSubjectRecord, error) {
		key := strconv.FormatInt(id, 10)
		r, found := v.Reactions[key]
		if found && slices.Contains(r.Owners, delivery) {
			return v, state.ErrUnchanged
		}
		if !found && len(v.Reactions) >= maxSubjectReactions {
			return v, errTooManyReactions
		}
		reactions := make(map[string]ownedReaction, len(v.Reactions)+1)
		for k, r := range v.Reactions {
			reactions[k] = r
		}
		r.Content = content
		r.Owners = append(slices.Clone(r.Owners), delivery)
		if len(r.Owners) > maxReactionOwners {
			r.Owners = r.Owners[len(r.Owners)-maxReactionOwners:]
		}
		reactions[key] = r
		return reactionSubjectRecord{Reactions: reactions}, nil
	})
	return err
}

func (o reactionOwners) Release(tenant, subject, delivery string, id int64) (bool, string, error) {
	var last bool
	var content string
	_, err := o.table.Update(tenant, reactionSubjectKey(subject), func(v reactionSubjectRecord, _ bool) (reactionSubjectRecord, error) {
		last, content = false, ""
		key := strconv.FormatInt(id, 10)
		r, found := v.Reactions[key]
		if !found || !slices.Contains(r.Owners, delivery) {
			return v, state.ErrUnchanged
		}
		reactions := make(map[string]ownedReaction, len(v.Reactions))
		for k, r := range v.Reactions {
			reactions[k] = r
		}
		r.Owners = slices.DeleteFunc(slices.Clone(r.Owners), func(owner string) bool { return owner == delivery })
		if len(r.Owners) == 0 {
			delete(reactions, key)
			last, content = true, r.Content
		} else {
			reactions[key] = r
		}
		return reactionSubjectRecord{Reactions: reactions}, nil
	})
	if err != nil {
		return false, "", err
	}
	return last, content, nil
}

func (o reactionOwners) Forget(tenant, subject string, ids []int64) error {
	_, err := o.table.Update(tenant, reactionSubjectKey(subject), func(v reactionSubjectRecord, exists bool) (reactionSubjectRecord, error) {
		if !exists {
			return v, state.ErrUnchanged
		}
		reactions := make(map[string]ownedReaction, len(v.Reactions))
		for k, r := range v.Reactions {
			reactions[k] = r
		}
		changed := false
		for _, id := range ids {
			key := strconv.FormatInt(id, 10)
			if _, found := reactions[key]; found {
				delete(reactions, key)
				changed = true
			}
		}
		if !changed {
			return v, state.ErrUnchanged
		}
		return reactionSubjectRecord{Reactions: reactions}, nil
	})
	return err
}
