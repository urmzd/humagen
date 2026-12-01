// Package sessionlinks makes the opaque tokens a link posted outside the
// console carries in place of a session's or an alert's id, such as the
// arrow under a GitHub comment. A token says nothing of what it names: it
// is the id sealed (AES-GCM) under a key of the tenant's own, with the
// tenant and the kind bound to it. The same id always gives the same
// token, so a post rendered again is the same post. Only the tenant that
// made a token resolves it, and only for its kind; anything else is
// ErrNotFound.
//
// The key comes from a seed per tenant, kept as auditrefs keeps its own
// (pkg/state, per request): created once, by whichever process asks first,
// and never changed, so every process on one database agrees.
package sessionlinks

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"

	"github.com/urmzd/humagen/pkg/state"
)

// namespace holds one record per tenant, under seedKey: the tenant's seed.
const (
	namespace = "session.links"
	seedKey   = "seed"
)

// Kind is what a token names. A token resolves only for the kind it was
// made for.
type Kind string

// The kinds of token.
const (
	Session Kind = "session"
	Alert   Kind = "alert"
)

// The bounds of what a token names, and of a token.
const (
	maxID    = 256
	nonceLen = 12
	maxToken = 512
)

// ErrNotFound is any token that does not resolve: tampered, cut, made in
// another tenant or for another kind, or not a token at all.
var ErrNotFound = errors.New("session links: not found")

// Store makes and resolves tokens.
type Store struct {
	kept *state.Table[[]byte]
	// seeds are the seeds read so far. A seed never changes once written.
	seeds sync.Map
}

// Open returns a store on st, which may be shared with other processes. A
// nil st keeps seeds in this process's memory.
func Open(st state.Store) (*Store, error) {
	if st == nil {
		st = state.NewMemory()
	}
	return &Store{kept: state.NewTable[[]byte](st, namespace)}, nil
}

// Token is the opaque token for the id of kind in tenant, creating the
// tenant's seed when it has none.
func (s *Store) Token(tenant string, kind Kind, id string) (string, error) {
	if tenant == "" || kind == "" || id == "" || len(id) > maxID {
		return "", errors.New("session links: a token needs a tenant, a kind and an id")
	}
	seed, err := s.seed(tenant, true)
	if err != nil {
		return "", err
	}
	aead, nonce, err := keys(seed, tenant, kind, id)
	if err != nil {
		return "", err
	}
	sealed := aead.Seal(append([]byte(nil), nonce...), nonce, []byte(id), bound(tenant, kind))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Resolve is the id token names, when tenant made it for kind. It creates
// no seed.
func (s *Store) Resolve(tenant string, kind Kind, token string) (string, error) {
	if tenant == "" || kind == "" || token == "" || len(token) > maxToken {
		return "", ErrNotFound
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) <= nonceLen {
		return "", ErrNotFound
	}
	seed, err := s.seed(tenant, false)
	if errors.Is(err, state.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	aead, _, err := keys(seed, tenant, kind, "")
	if err != nil {
		return "", err
	}
	id, err := aead.Open(nil, raw[:nonceLen], raw[nonceLen:], bound(tenant, kind))
	if err != nil || len(id) == 0 {
		return "", ErrNotFound
	}
	// Only the token Token makes resolves: its nonce is the one the id
	// gives.
	if _, nonce, err := keys(seed, tenant, kind, string(id)); err != nil || !hmac.Equal(nonce, raw[:nonceLen]) {
		return "", ErrNotFound
	}
	return string(id), nil
}

// bound is what a token is bound to besides its key: its tenant and kind.
func bound(tenant string, kind Kind) []byte {
	return []byte(tenant + "\x00" + string(kind))
}

// keys derives the cipher from seed, and the nonce for id of kind in
// tenant: an HMAC of the id under a key of its own, so one id always seals
// to one token and two ids never share a nonce unless the HMAC collides.
func keys(seed []byte, tenant string, kind Kind, id string) (cipher.AEAD, []byte, error) {
	derive := func(purpose string) []byte {
		mac := hmac.New(sha256.New, seed)
		mac.Write([]byte(purpose))
		return mac.Sum(nil)
	}
	block, err := aes.NewCipher(derive("humagen session link key"))
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, derive("humagen session link nonce"))
	mac.Write(bound(tenant, kind))
	mac.Write([]byte{0})
	mac.Write([]byte(id))
	return aead, mac.Sum(nil)[:nonceLen], nil
}

// seed returns a tenant's seed. create makes one when the tenant has none;
// without it, a tenant with none is state.ErrNotFound. Two processes
// creating one at once keep the one written first.
func (s *Store) seed(tenant string, create bool) ([]byte, error) {
	if v, ok := s.seeds.Load(tenant); ok {
		return v.([]byte), nil
	}
	var seed []byte
	err := state.Retry(func() error {
		it, err := s.kept.Lookup(tenant, seedKey)
		if err == nil {
			seed = it.Value
			return nil
		}
		if !errors.Is(err, state.ErrNotFound) || !create {
			return err
		}
		fresh := make([]byte, 32)
		if _, err := rand.Read(fresh); err != nil {
			return err
		}
		b := s.kept.Batch()
		b.Create(tenant, seedKey, fresh)
		if err := b.Commit(); err != nil {
			return err
		}
		seed = fresh
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(seed) != 32 {
		return nil, errors.New("session links: invalid seed")
	}
	s.seeds.Store(tenant, seed)
	return seed, nil
}
