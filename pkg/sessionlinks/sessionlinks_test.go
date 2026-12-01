package sessionlinks

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
)

func open(t *testing.T, st state.Store) *Store {
	t.Helper()
	s, err := Open(st)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A token says nothing of what it names, is the same each time for the
// same thing, and resolves only in its own tenant and for its own kind.
func TestATokenResolvesOnlyWhereItWasMade(t *testing.T) {
	st := state.NewMemory()
	s := open(t, st)
	id := "s_9548f918273daa4c2572a8f5c273f038"
	token, err := s.Token("acme", Session, id)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(token, id) || strings.Contains(token, "9548f9") || strings.Contains(token, "acme") {
		t.Fatalf("the token %q reveals what it names", token)
	}
	if again, _ := s.Token("acme", Session, id); again != token {
		t.Fatalf("the same session gave %q, then %q", token, again)
	}
	if other, _ := s.Token("acme", Session, id+"0"); other == token {
		t.Fatal("two sessions gave one token")
	}
	// Another process on the same store reads the same seed.
	if got, err := open(t, st).Resolve("acme", Session, token); err != nil || got != id {
		t.Fatalf("Resolve = %q %v, want %q", got, err, id)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(token)
	flipped := append([]byte(nil), raw...)
	flipped[len(flipped)-1] ^= 1
	for name, c := range map[string]struct {
		tenant string
		kind   Kind
		token  string
	}{
		"another tenant":   {"globex", Session, token},
		"another kind":     {"acme", Alert, token},
		"a flipped bit":    {"acme", Session, base64.RawURLEncoding.EncodeToString(flipped)},
		"cut short":        {"acme", Session, token[:20]},
		"not base64":       {"acme", Session, token[:len(token)-1] + "!"},
		"empty":            {"acme", Session, ""},
		"far too long":     {"acme", Session, strings.Repeat("A", 4096)},
		"an id, not token": {"acme", Session, id},
	} {
		if got, err := s.Resolve(c.tenant, c.kind, c.token); !errors.Is(err, ErrNotFound) || got != "" {
			t.Errorf("%s: Resolve = %q %v, want ErrNotFound", name, got, err)
		}
	}
	// Resolving in a tenant that never made a token makes it no seed.
	if _, err := s.Resolve("initech", Session, token); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := state.NewTable[[]byte](st, namespace).Lookup("initech", seedKey); !errors.Is(err, state.ErrNotFound) {
		t.Fatalf("resolving created a seed: %v", err)
	}
}

func TestATokenNeedsATenantAKindAndAnID(t *testing.T) {
	s := open(t, nil)
	for _, c := range []struct {
		tenant string
		kind   Kind
		id     string
	}{{"", Session, "s_1"}, {"acme", "", "s_1"}, {"acme", Session, ""}, {"acme", Session, strings.Repeat("x", 300)}} {
		if _, err := s.Token(c.tenant, c.kind, c.id); err == nil {
			t.Errorf("Token(%q, %q, %q) made a token", c.tenant, c.kind, c.id)
		}
	}
}
