package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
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
// the oldest records are the first a sweep reads, and a sweep tells a dead
// record by its key alone.

const (
	// sessionIdle ends a session nobody used for this long.
	sessionIdle = 8 * time.Hour
	// sessionMost ends a session this long after its sign-in, used or not.
	// It is the session cookie's lifetime.
	sessionMost = 24 * time.Hour
	// sessionRenew is how long a session's last use may be stale before a
	// request writes it again, so a busy session is written at most once in
	// this time and not on every request.
	sessionRenew = 5 * time.Minute
	// sweepPage is how many of the oldest records one sweep reads.
	sweepPage = 100
	// sweepEvery is how often a process sweeps, at most.
	sweepEvery = time.Minute
	// sweepTime bounds one sweep, which runs apart from any request.
	sweepTime = 10 * time.Second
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

const (
	sessionsNamespace = "browser_sessions"
	loginsNamespace   = "browser_logins"
)

// signIns keeps browser sessions and the sign-ins in flight that make them.
type signIns struct {
	st       state.Store
	sessions *state.Table[keptSession]
	logins   *state.Table[login]
	// commands are humagenctl's sessions, and codes the sign-ins it has yet
	// to collect (cli_signin.go).
	commands *state.Table[keptSession]
	codes    *state.Table[cliGrant]
	// mailed counts the codes sent by email (signin_email.go).
	mailed *state.Table[int]
	// swept is when this process last started a sweep, in Unix seconds.
	swept atomic.Int64
}

func newSignIns(st state.Store) *signIns {
	return &signIns{
		st:       st,
		sessions: state.NewTable[keptSession](st, sessionsNamespace),
		logins:   state.NewTable[login](st, loginsNamespace),
		commands: state.NewTable[keptSession](st, cliSessionsNamespace),
		codes:    state.NewTable[cliGrant](st, cliCodesNamespace),
		mailed:   state.NewTable[int](st, mailedNamespace),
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
	return s.startIn(s.sessions, who, now)
}

func (s *signIns) startIn(in *state.Table[keptSession], who auth.Kept, now time.Time) (string, error) {
	id := newSecret(now)
	key, _ := keyOf(id)
	b := in.Batch()
	b.Create(signInTenant, key, keptSession{Who: who, Started: now, Seen: now})
	if err := b.Commit(); err != nil {
		return "", err
	}
	s.maybeSweep(now)
	return id, nil
}

// session is the live session a cookie names. A use more than sessionRenew
// after the last one written is written, which keeps the session alive for
// sessionIdle more; a write that loses to another request's is not needed.
func (s *signIns) session(id string, now time.Time) (keptSession, error) {
	return s.sessionIn(s.sessions, id, now)
}

func (s *signIns) sessionIn(in *state.Table[keptSession], id string, now time.Time) (keptSession, error) {
	key, ok := keyOf(id)
	if !ok {
		return keptSession{}, errNoSession
	}
	s.maybeSweep(now)
	it, err := in.Lookup(signInTenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return keptSession{}, errNoSession
	}
	if err != nil {
		return keptSession{}, err
	}
	if !it.Value.live(now) {
		b := in.Batch()
		b.DeleteAt(signInTenant, key, it.Version)
		_ = b.Commit()
		return keptSession{}, errNoSession
	}
	if now.Sub(it.Value.Seen) >= sessionRenew {
		seen := it.Value
		seen.Seen = now
		b := in.Batch()
		b.PutAt(signInTenant, key, seen, it.Version)
		_ = b.Commit()
	}
	return it.Value, nil
}

// end removes the session a cookie names.
func (s *signIns) end(id string) error { return s.endIn(s.sessions, id) }

func (s *signIns) endIn(in *state.Table[keptSession], id string) error {
	key, ok := keyOf(id)
	if !ok {
		return nil
	}
	return in.Delete(signInTenant, key)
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
	s.maybeSweep(l.Started)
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

// maybeSweep starts a sweep apart from the request, at most once a
// sweepEvery in this process, so whatever the store holds no request waits
// on it.
func (s *signIns) maybeSweep(now time.Time) {
	last := s.swept.Load()
	if now.Unix()-last < int64(sweepEvery/time.Second) || !s.swept.CompareAndSwap(last, now.Unix()) {
		return
	}
	go s.sweep(now)
}

// sweep removes, among each namespace's oldest records, those past their
// longest life, telling them by their keys alone: a record nobody can read
// still goes. A session that died idle sooner goes when its cookie comes
// back, or at its longest life. It is best effort: what one sweep leaves
// the next takes.
func (s *signIns) sweep(now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), sweepTime)
	defer cancel()
	for ns, most := range map[string]time.Duration{
		sessionsNamespace: sessionMost, loginsNamespace: loginTTL,
		cliSessionsNamespace: sessionMost, cliCodesNamespace: cliCodeTTL,
		mailedNamespace: mailedWindow,
	} {
		page, _, err := s.st.List(ctx, ns, signInTenant, state.Query{Limit: sweepPage})
		if err != nil {
			continue
		}
		var ops []state.Op
		for _, r := range page {
			at, err := strconv.ParseInt(r.Key[:min(12, len(r.Key))], 10, 64)
			// Keys omit the fractional second. Keep the row until even the
			// latest start in that second has expired.
			if err == nil && now.Before(time.Unix(at+1, 0).Add(most)) {
				break // the keys run oldest first: the rest are younger.
			}
			ops = append(ops, state.DeleteAt(signInTenant, r.Key, r.Version))
		}
		if len(ops) > 0 {
			_ = s.st.Write(ctx, ns, ops...)
		}
	}
}
