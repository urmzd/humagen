package people

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// People waiting are those who signed in and hold no role in the workspace:
// the identity provider let them in, and nobody has granted them anything
// yet. They are kept apart from the directory, so someone who may do nothing
// takes no handle, cannot be tagged and is offered nowhere a person is. An
// administrator reads them to know whom to grant a role, and they leave the
// list once they sign in holding one.

// waitingNamespace keeps each tenant's people waiting, by subject.
const waitingNamespace = "people.waiting"

// Bounds on the people a workspace keeps waiting.
const (
	// MaxWaiting is the most people a workspace keeps waiting. A new one
	// past it takes the place of whoever signed in longest ago.
	MaxWaiting = 50
	// WaitingFor is how long someone stays listed after they last signed in
	// with no role.
	WaitingFor = 30 * 24 * time.Hour
)

// Waiting is someone who signed in holding no role.
type Waiting struct {
	Subject string `json:"subject"`
	// Name is the name they signed in with. Empty when it was none, or an
	// email address.
	Name      string    `json:"name,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	SeenAt    time.Time `json:"seen_at"`
}

// ShownSubject is the subject as it may be shown: "" when it holds an email
// address, as for a person in the directory.
func (w Waiting) ShownSubject() string { return Person{Subject: w.Subject}.ShownSubject() }

// Wait records that subject signed in, named name, holding no role. A
// sighting within Quiet of the last one that changes nothing writes nothing,
// so it is cheap on every request.
func (s *Store) Wait(tenantName, subject, name string, when time.Time) error {
	if !validSubject(subject) {
		return fmt.Errorf("%w: a subject is one line of at most %d characters", ErrInvalid, MaxSubject)
	}
	name = nameOf(name)
	return state.Retry(func() error {
		c, cancel := ctx()
		defer cancel()
		var cur Waiting
		version, err := s.lookupIn(c, waitingNamespace, tenantName, subject, &cur)
		if err != nil {
			return err
		}
		if version != 0 {
			if name == cur.Name && when.Sub(cur.SeenAt) < Quiet {
				return nil
			}
			cur.Name, cur.SeenAt = cmp.Or(name, cur.Name), when
			if err := s.st.Write(c, waitingNamespace, put(tenantName, subject, cur, version)); err != nil {
				return writeErr(err)
			}
			return nil
		}
		held, err := s.waitingRecords(c, tenantName)
		if err != nil {
			return err
		}
		ops := []state.Op{put(tenantName, subject, Waiting{Subject: subject, Name: name, FirstSeen: when, SeenAt: when}, 0)}
		if len(held) >= MaxWaiting {
			// Whoever signed in longest ago makes room.
			oldest := slices.MinFunc(held, func(a, b waitingRecord) int { return a.w.SeenAt.Compare(b.w.SeenAt) })
			ops = append(ops, state.DeleteAt(tenantName, oldest.w.Subject, oldest.version))
		}
		if err := s.st.Write(c, waitingNamespace, ops...); err != nil {
			return writeErr(err)
		}
		return nil
	})
}

// Waiting lists a workspace's people waiting at now, whoever signed in most
// recently first: at most MaxWaiting, each seen within WaitingFor, leaving
// out anyone the directory has seen holding a role since.
func (s *Store) Waiting(tenantName string, now time.Time) ([]Waiting, error) {
	c, cancel := ctx()
	defer cancel()
	held, err := s.waitingRecords(c, tenantName)
	if err != nil {
		return nil, err
	}
	out := make([]Waiting, 0, len(held))
	subjects := make([]string, 0, len(held))
	for _, r := range held {
		if now.Sub(r.w.SeenAt) <= WaitingFor {
			out = append(out, r.w)
			subjects = append(subjects, r.w.Subject)
		}
	}
	// Someone granted a role since is in the directory, seen holding it
	// after they last signed in with none.
	recs, err := state.LookupMany(c, s.st, namespace, tenantName, subjects)
	if err != nil {
		return nil, fmt.Errorf("people: read: %w", err)
	}
	admitted := map[string]time.Time{}
	for _, r := range recs {
		p, err := checked(r.Key, r.Value)
		if err != nil {
			return nil, err
		}
		if len(p.Roles) > 0 && !p.SeenAt.IsZero() {
			admitted[p.Subject] = p.SeenAt
		}
	}
	out = slices.DeleteFunc(out, func(w Waiting) bool {
		at, ok := admitted[w.Subject]
		return ok && !at.Before(w.SeenAt)
	})
	slices.SortFunc(out, func(a, b Waiting) int {
		return cmp.Or(b.SeenAt.Compare(a.SeenAt), cmp.Compare(a.Subject, b.Subject))
	})
	return out, nil
}

// waitingRecord is a person waiting as kept, with the version they were
// read at.
type waitingRecord struct {
	w       Waiting
	version int64
}

// waitingRecords reads every person a tenant keeps waiting, at most
// MaxWaiting and a few a write in flight may add.
func (s *Store) waitingRecords(c context.Context, tenantName string) ([]waitingRecord, error) {
	recs, _, err := s.st.List(c, waitingNamespace, tenantName, state.Query{Limit: 2 * MaxWaiting})
	if err != nil {
		return nil, fmt.Errorf("people: read: %w", err)
	}
	out := make([]waitingRecord, 0, len(recs))
	for _, r := range recs {
		var w Waiting
		if err := json.Unmarshal(r.Value, &w); err != nil || w.Subject != r.Key {
			return nil, errors.Join(ErrInvalid, fmt.Errorf("people: %q is not someone waiting", r.Key))
		}
		out = append(out, waitingRecord{w: w, version: r.Version})
	}
	return out, nil
}

// lookupIn is lookup in another namespace.
func (s *Store) lookupIn(c context.Context, ns, tenantName, key string, v any) (int64, error) {
	r, err := s.st.Lookup(c, ns, tenantName, key)
	if errors.Is(err, state.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(r.Value, v); err != nil {
		return 0, fmt.Errorf("people: %q: %w", key, err)
	}
	return r.Version, nil
}

// askedNamespace keeps, per tenant, when each person last asked the
// workspace's admins for help, by subject.
const askedNamespace = "people.asked"

// LastAdminAsk returns the last successful request, or zero when none was recorded.
func (s *Store) LastAdminAsk(tenant, subject string) (time.Time, error) {
	if !validSubject(subject) {
		return time.Time{}, fmt.Errorf("%w: a subject is one line of at most %d characters", ErrInvalid, MaxSubject)
	}
	c, cancel := ctx()
	defer cancel()
	var at time.Time
	_, err := s.lookupIn(c, askedNamespace, tenant, subject, &at)
	return at, err
}

// AskAdmins records that subject asks the workspace's admins for help at
// when, unless they asked within every. It returns when the ask that stands
// was made, when or their earlier one, and whether this one is new.
func (s *Store) AskAdmins(tenantName, subject string, when time.Time, every time.Duration) (time.Time, bool, error) {
	if !validSubject(subject) {
		return time.Time{}, false, fmt.Errorf("%w: a subject is one line of at most %d characters", ErrInvalid, MaxSubject)
	}
	var at time.Time
	var fresh bool
	err := state.Retry(func() error {
		c, cancel := ctx()
		defer cancel()
		var last time.Time
		version, err := s.lookupIn(c, askedNamespace, tenantName, subject, &last)
		if err != nil {
			return err
		}
		if version != 0 && !when.Before(last) && when.Sub(last) < every {
			at, fresh = last, false
			return nil
		}
		if err := s.st.Write(c, askedNamespace, put(tenantName, subject, when, version)); err != nil {
			return writeErr(err)
		}
		at, fresh = when, true
		return nil
	})
	return at, fresh, err
}
