package people

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// LinkedSignIn is another way a person signs in, which they added to their
// own while signed in.
type LinkedSignIn struct {
	Issuer string `json:"issuer"`
	// Account is what the person is called there, such as "octocat". It is
	// shown to them and identifies nobody.
	Account string    `json:"account"`
	Added   time.Time `json:"added"`
	// Key is the binding of the issuer's subject to the person.
	Key string `json:"key"`
}

var (
	// ErrSignInTaken reports a sign-in that is somebody's already.
	ErrSignInTaken = errors.New("people: that sign-in is another person's")
	// ErrSignInAdded reports a second account of a provider the person
	// signs in with already.
	ErrSignInAdded = errors.New("people: a sign-in of that provider is added already")
)

// linkedKey is where a person's linked sign-ins are listed. A binding says
// whose a sign-in is; this says which ones a person has.
func linkedKey(personID string) string { return "linked/" + personID }

// LinkSignIn makes a verified issuer and subject one more way for a person to
// sign in. The caller has verified both: that person is signed in, and they
// just signed in at the issuer. An email address never links anyone.
//
// A person may have signed in with it before, as somebody new. That person is
// given up for this one only when established says there is nothing to lose:
// they hold no role. A disabled person's sign-in stays theirs, so linking it
// lets nobody back in.
func (s *Store) LinkSignIn(ctx context.Context, tenant, personID, issuer, subject, account string, now time.Time, established func(personID string) bool) error {
	if !validSignIn(tenant, issuer, subject) || !ValidPersonID(personID) || established == nil {
		return ErrInvalid
	}
	if err := s.RequireActive(ctx, tenant, personID); err != nil {
		return err
	}
	key := signInKey(issuer, subject)
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	return state.Retry(func() error {
		linked, version, err := s.linked(ctx, tenant, personID)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(linked, func(l LinkedSignIn) bool { return l.Issuer == issuer }); i >= 0 {
			if linked[i].Key == key {
				return nil
			}
			return ErrSignInAdded
		}
		raw, err := json.Marshal(signInBinding{ID: personID})
		if err != nil {
			return err
		}
		bind := state.Create(tenant, key, raw)
		rec, err := s.st.Lookup(ctx, signInNamespace, tenant, key)
		if err == nil {
			var held signInBinding
			if json.Unmarshal(rec.Value, &held) != nil || !ValidPersonID(held.ID) {
				return ErrSignInTaken
			}
			if held.ID != personID {
				if err := s.RequireActive(ctx, tenant, held.ID); err != nil {
					return err
				}
				theirs, _, err := s.linked(ctx, tenant, held.ID)
				if err != nil {
					return err
				}
				if len(theirs) > 0 || established(held.ID) {
					return ErrSignInTaken
				}
			}
			bind = state.PutAt(tenant, key, raw, rec.Version)
		} else if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		list, err := s.listOp(tenant, personID, append(linked, LinkedSignIn{Issuer: issuer, Account: account, Added: now.UTC(), Key: key}), version)
		if err != nil {
			return err
		}
		return s.st.Write(ctx, signInNamespace, bind, list)
	})
}

// UnlinkSignIn ends a way to sign in that the person added. The sign-in they
// started with is no link and stays.
func (s *Store) UnlinkSignIn(ctx context.Context, tenant, personID, issuer string) error {
	if tenant == "" || issuer == "" || !ValidPersonID(personID) {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	return state.Retry(func() error {
		linked, version, err := s.linked(ctx, tenant, personID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(linked, func(l LinkedSignIn) bool { return l.Issuer == issuer })
		if i < 0 {
			return state.ErrNotFound
		}
		key := linked[i].Key
		list, err := s.listOp(tenant, personID, slices.Delete(linked, i, i+1), version)
		if err != nil {
			return err
		}
		ops := []state.Op{list}
		rec, err := s.st.Lookup(ctx, signInNamespace, tenant, key)
		if err == nil {
			var held signInBinding
			if json.Unmarshal(rec.Value, &held) == nil && held.ID == personID {
				ops = append(ops, state.DeleteAt(tenant, key, rec.Version))
			}
		} else if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		return s.st.Write(ctx, signInNamespace, ops...)
	})
}

// LinkedSignIns lists the ways to sign in a person added, oldest first.
func (s *Store) LinkedSignIns(ctx context.Context, tenant, personID string) ([]LinkedSignIn, error) {
	if tenant == "" || !ValidPersonID(personID) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	linked, _, err := s.linked(ctx, tenant, personID)
	return linked, err
}

func (s *Store) linked(ctx context.Context, tenant, personID string) ([]LinkedSignIn, int64, error) {
	rec, err := s.st.Lookup(ctx, signInNamespace, tenant, linkedKey(personID))
	if errors.Is(err, state.ErrNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var linked []LinkedSignIn
	if json.Unmarshal(rec.Value, &linked) != nil || slices.ContainsFunc(linked, func(l LinkedSignIn) bool { return l.Issuer == "" || strings.TrimSpace(l.Key) == "" }) {
		return nil, 0, ErrInvalid
	}
	return linked, rec.Version, nil
}

// listOp writes a person's list as it was read at version, zero when there
// was none.
func (s *Store) listOp(tenant, personID string, linked []LinkedSignIn, version int64) (state.Op, error) {
	if len(linked) == 0 && version > 0 {
		return state.DeleteAt(tenant, linkedKey(personID), version), nil
	}
	raw, err := json.Marshal(linked)
	if err != nil {
		return state.Op{}, err
	}
	if version == 0 {
		return state.Create(tenant, linkedKey(personID), raw), nil
	}
	return state.PutAt(tenant, linkedKey(personID), raw, version), nil
}
