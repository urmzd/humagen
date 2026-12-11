package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/state"
)

// Browser sign-ins live in the shared state store (Postgres in production),
// not in one process's memory. Any server process reads the same ones, so a
// deploy, a restart or a second replica no longer signs anyone out, and a
// sign-in started on one replica finishes on another.
//
// A record is kept under its start time and a hash of its secret, never the
// secret: whoever reads the store holds no cookie. The time leads the key so
// the oldest records are the first a sweep reads.

const (
	// sessionIdle ends a session nobody used for this long.
	sessionIdle = 8 * time.Hour
	// sessionMost ends a session this long after its sign-in, used or not.
	// It is the session cookie's lifetime.
	sessionMost = 7 * 24 * time.Hour
	// sessionRenew is how long a session's last use may be stale before a
	// request writes it again, so a busy session is written at most once in
	// this time and not on every request.
	sessionRenew = 5 * time.Minute
	// sweepPage is how many of the oldest records a new one sweeps.
	sweepPage = 100
	// signInTenant holds every sign-in: a browser names its session by an
	// opaque cookie, before anyone knows its tenant.
	signInTenant = ""
)

// keptSession is a browser session: the person its sign-in verified, and
// the credential consents it holds.
type keptSession struct {
	Who         auth.Kept                    `json:"who"`
	Started     time.Time                    `json:"started"`
	Seen        time.Time                    `json:"seen"`
	Credentials map[string]credentialConsent `json:"credentials,omitempty"`
}

func (k keptSession) live(now time.Time) bool {
	return now.Before(k.Seen.Add(sessionIdle)) && now.Before(k.Started.Add(sessionMost))
}

// signIns keeps browser sessions and the sign-ins in flight that make them.
type signIns struct {
	sessions *state.Table[keptSession]
	logins   *state.Table[login]
}

func newSignIns(st state.Store) *signIns {
	return &signIns{
		sessions: state.NewTable[keptSession](st, "browser_sessions"),
		logins:   state.NewTable[login](st, "browser_logins"),
	}
}

// errNoSession reports a cookie that names no live session.
var errNoSession = fmt.Errorf("%w: no live session", auth.ErrUnauthenticated)

// newSecret is a cookie's or a sign-in state's value: its start time and a
// random secret.
func newSecret(now time.Time) string {
	return fmt.Sprintf("%012d.%s", now.Unix(), token())
}

// keyOf is where the record a secret names is kept: its start time and the
// secret's hash. A value that is not a secret this server made has no key.
func keyOf(secret string) (string, bool) {
	at, random, ok := strings.Cut(secret, ".")
	if !ok || len(at) != 12 || strings.Trim(at, "0123456789") != "" || random == "" || len(random) > 64 {
		return "", false
	}
	sum := sha256.Sum256([]byte(random))
	return at + ":" + base64.RawURLEncoding.EncodeToString(sum[:]), true
}

// start records a session for a person a sign-in verified, and returns its
// cookie.
func (s *signIns) start(who auth.Kept, now time.Time) (string, error) {
	id := newSecret(now)
	key, _ := keyOf(id)
	b := s.sessions.Batch()
	b.Create(signInTenant, key, keptSession{Who: who, Started: now, Seen: now})
	if err := b.Commit(); err != nil {
		return "", err
	}
	sweep(s.sessions, func(k keptSession) bool { return !k.live(now) })
	return id, nil
}

// session is the live session a cookie names. A use more than sessionRenew
// after the last one written is written, which keeps the session alive for
// sessionIdle more; a write that loses to another request's is not needed.
func (s *signIns) session(id string, now time.Time) (keptSession, error) {
	key, ok := keyOf(id)
	if !ok {
		return keptSession{}, errNoSession
	}
	it, err := s.sessions.Lookup(signInTenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return keptSession{}, errNoSession
	}
	if err != nil {
		return keptSession{}, err
	}
	if !it.Value.live(now) {
		b := s.sessions.Batch()
		b.DeleteAt(signInTenant, key, it.Version)
		_ = b.Commit()
		return keptSession{}, errNoSession
	}
	if now.Sub(it.Value.Seen) >= sessionRenew {
		seen := it.Value
		seen.Seen = now
		b := s.sessions.Batch()
		b.PutAt(signInTenant, key, seen, it.Version)
		_ = b.Commit()
	}
	return it.Value, nil
}

// end removes the session a cookie names.
func (s *signIns) end(id string) error {
	key, ok := keyOf(id)
	if !ok {
		return nil
	}
	return s.sessions.Delete(signInTenant, key)
}

// grant gives a live session a credential consent for one provider.
func (s *signIns) grant(id, provider string, consent credentialConsent, now time.Time) error {
	key, ok := keyOf(id)
	if !ok {
		return errNoSession
	}
	_, err := s.sessions.Update(signInTenant, key, func(k keptSession, ok bool) (keptSession, error) {
		if !ok || !k.live(now) || !now.Before(consent.Expires) {
			return k, errNoSession
		}
		if k.Credentials == nil {
			k.Credentials = map[string]credentialConsent{}
		}
		for p, held := range k.Credentials {
			if !now.Before(held.Expires) {
				delete(k.Credentials, p)
			}
		}
		k.Credentials[provider] = consent
		return k, nil
	})
	return err
}

// spend uses a session's consent for a provider, once, and reports whether
// it held one for this state.
func (s *signIns) spend(id, provider, st string, now time.Time) bool {
	key, ok := keyOf(id)
	if !ok || st == "" {
		return false
	}
	spent := false
	_, err := s.sessions.Update(signInTenant, key, func(k keptSession, ok bool) (keptSession, error) {
		spent = false
		held, has := k.Credentials[provider]
		if !ok || !k.live(now) || !has || held.State != st || !now.Before(held.Expires) {
			return k, state.ErrUnchanged
		}
		delete(k.Credentials, provider)
		spent = true
		return k, nil
	})
	return err == nil && spent
}

// begin records a sign-in in flight and returns its state, which the
// identity provider sends back and the browser holds in a cookie.
func (s *signIns) begin(l login) (string, error) {
	st := newSecret(l.Started)
	key, _ := keyOf(st)
	b := s.logins.Batch()
	b.Create(signInTenant, key, l)
	if err := b.Commit(); err != nil {
		return "", err
	}
	now := l.Started
	sweep(s.logins, func(l login) bool { return !now.Before(l.Expires) })
	return st, nil
}

// finish takes the sign-in a state names, once: a second callback with the
// same state finds none. It reports false for a state with no sign-in.
func (s *signIns) finish(st string) (login, bool, error) {
	key, ok := keyOf(st)
	if !ok {
		return login{}, false, nil
	}
	it, err := s.logins.Lookup(signInTenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return login{}, false, nil
	}
	if err != nil {
		return login{}, false, err
	}
	b := s.logins.Batch()
	b.DeleteAt(signInTenant, key, it.Version)
	if err := b.Commit(); errors.Is(err, state.ErrConflict) {
		return login{}, false, nil
	} else if err != nil {
		return login{}, false, err
	}
	return it.Value, true, nil
}

// sweep removes the dead records among a table's oldest. It is best effort:
// a sweep that fails leaves them for the next.
func sweep[T any](t *state.Table[T], dead func(T) bool) {
	page, _, err := t.List(signInTenant, state.Query{Limit: sweepPage})
	if err != nil {
		return
	}
	b := t.Batch()
	for _, it := range page {
		if dead(it.Value) {
			b.DeleteAt(signInTenant, it.Key, it.Version)
		}
	}
	if b.Len() > 0 {
		_ = b.Commit()
	}
}
