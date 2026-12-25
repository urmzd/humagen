package people

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

const (
	okta   = "https://example.okta.com"
	github = "https://github.com"
)

func nobody(string) bool { return false }

func signedIn(t *testing.T, s *Store, issuer, subject string) string {
	t.Helper()
	id, err := s.SignIn(t.Context(), "acme", issuer, subject)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestALinkedSignInIsTheSamePerson(t *testing.T) {
	s, err := Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ada := signedIn(t, s, okta, "00u-ada")
	// Ada tried GitHub first, and became somebody with no role.
	if stranger := signedIn(t, s, github, "583231"); stranger == ada {
		t.Fatal("two sign-ins were taken for one person before anyone linked them")
	}
	for range 2 { // Linking again is no change.
		if err := s.LinkSignIn(t.Context(), "acme", ada, github, "583231", "octocat", time.Now(), nobody); err != nil {
			t.Fatal(err)
		}
	}
	if got := signedIn(t, s, github, "583231"); got != ada {
		t.Fatalf("GitHub signs in %s, want %s", got, ada)
	}
	// Another tenant's binding is its own.
	if other, err := s.SignIn(t.Context(), "globex", github, "583231"); err != nil || other == ada {
		t.Fatalf("a link crossed tenants: %s, %v", other, err)
	}
	linked, err := s.LinkedSignIns(t.Context(), "acme", ada)
	if err != nil || len(linked) != 1 || linked[0].Account != "octocat" || linked[0].Issuer != github {
		t.Fatalf("linked = %+v, %v", linked, err)
	}
	if err := s.LinkSignIn(t.Context(), "acme", ada, github, "999", "hubot", time.Now(), nobody); !errors.Is(err, ErrSignInAdded) {
		t.Fatalf("a second GitHub account: %v", err)
	}

	// Disabling the person ends every way in.
	if err := DisableSignIn(t.Context(), s.st, "acme", ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(t.Context(), "acme", github, "583231"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("a disabled person signed in with GitHub: %v", err)
	}
}

func TestASignInIsNotTakenFromSomebody(t *testing.T) {
	s, err := Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ada, bo := signedIn(t, s, okta, "00u-ada"), signedIn(t, s, okta, "00u-bo")
	link := func(person, subject string, established func(string) bool) error {
		return s.LinkSignIn(t.Context(), "acme", person, github, subject, "x", time.Now(), established)
	}
	// Linked by Bo.
	if err := link(bo, "1", nobody); err != nil {
		t.Fatal(err)
	}
	if err := link(ada, "1", nobody); !errors.Is(err, ErrSignInTaken) {
		t.Fatalf("a sign-in Bo linked: %v", err)
	}
	// Its own person, who holds a role.
	cy := signedIn(t, s, github, "2")
	if err := link(ada, "2", func(id string) bool { return id == cy }); !errors.Is(err, ErrSignInTaken) {
		t.Fatalf("a person who holds a role: %v", err)
	}
	// Its own person, who was disabled: linking must not let them back in.
	di := signedIn(t, s, github, "3")
	if err := DisableSignIn(t.Context(), s.st, "acme", di); err != nil {
		t.Fatal(err)
	}
	if err := link(ada, "3", nobody); !errors.Is(err, ErrDisabled) {
		t.Fatalf("a disabled person's sign-in: %v", err)
	}
	// A disabled person adds none.
	if err := DisableSignIn(t.Context(), s.st, "acme", ada); err != nil {
		t.Fatal(err)
	}
	if err := link(ada, "4", nobody); !errors.Is(err, ErrDisabled) {
		t.Fatalf("a disabled person linked: %v", err)
	}
}

func TestUnlinkingEndsTheSignInAndNoOther(t *testing.T) {
	s, err := Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ada := signedIn(t, s, okta, "00u-ada")
	if err := s.UnlinkSignIn(t.Context(), "acme", ada, okta); !errors.Is(err, state.ErrNotFound) {
		t.Fatalf("the sign-in Ada started with was unlinked: %v", err)
	}
	if err := s.LinkSignIn(t.Context(), "acme", ada, github, "1", "octocat", time.Now(), nobody); err != nil {
		t.Fatal(err)
	}
	if err := s.UnlinkSignIn(t.Context(), "acme", ada, github); err != nil {
		t.Fatal(err)
	}
	if got := signedIn(t, s, github, "1"); got == ada {
		t.Fatal("GitHub still signs Ada in")
	}
	if got := signedIn(t, s, okta, "00u-ada"); got != ada {
		t.Fatal("Okta no longer signs Ada in")
	}
	if linked, err := s.LinkedSignIns(t.Context(), "acme", ada); err != nil || len(linked) != 0 {
		t.Fatalf("linked = %+v, %v", linked, err)
	}
}

// Two people who link one account at once: one gets it.
func TestOneAccountIsLinkedOnce(t *testing.T) {
	s, err := Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	people := []string{signedIn(t, s, okta, "a"), signedIn(t, s, okta, "b"), signedIn(t, s, okta, "c")}
	errs := make([]error, len(people))
	var wg sync.WaitGroup
	for i, id := range people {
		wg.Go(func() {
			errs[i] = s.LinkSignIn(t.Context(), "acme", id, github, "1", "octocat", time.Now(), nobody)
		})
	}
	wg.Wait()
	won := 0
	for i, err := range errs {
		if err == nil {
			won++
			if got := signedIn(t, s, github, "1"); got != people[i] {
				t.Fatalf("GitHub signs in %s, want %s", got, people[i])
			}
		} else if !errors.Is(err, ErrSignInTaken) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d people hold one account", won)
	}
}
