package alerts

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// A dismissal is kept for its own key alone: who dismissed it and when. A
// second dismissal of the key replaces the first, and dropping the alerts it
// was made on does not lose it.
func TestADismissalIsKeptPerKey(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		e, err := Open(open(t))
		if err != nil {
			t.Fatal(err)
		}
		writer, analyst := "suggestion/agent.flagged/writer", "suggestion/agent.flagged/analyst"
		if err := e.KeepDismissal("acme", Dismissal{Key: writer, By: "ana", At: t0}); err != nil {
			t.Fatal(err)
		}
		got, ok, err := e.Dismissal("acme", writer, t0.Add(time.Hour))
		if err != nil || !ok || got.Key != writer || got.By != "ana" || !got.At.Equal(t0) {
			t.Fatalf("the writer's dismissal = %+v, %v, %v", got, ok, err)
		}
		if _, ok, err := e.Dismissal("acme", analyst, t0.Add(time.Hour)); err != nil || ok {
			t.Fatalf("a key nobody dismissed reads as dismissed: %v, %v", ok, err)
		}
		later := t0.Add(48 * time.Hour)
		if err := e.KeepDismissal("acme", Dismissal{Key: writer, By: "bob", At: later}); err != nil {
			t.Fatal(err)
		}
		if got, ok, _ := e.Dismissal("acme", writer, later); !ok || got.By != "bob" || !got.At.Equal(later) {
			t.Fatalf("a second dismissal did not replace the first: %+v", got)
		}
		// The alert the key was raised for is gone, and the dismissal stays.
		a, raised, err := e.Raise("acme", writer, Alert{Kind: Suggestion, Severity: Warning, Priority: Low, Title: "Humagen Writer: 1 flagged answer", Who: []string{"ana"}, At: t0})
		if err != nil || !raised {
			t.Fatalf("Raise = %v, %v", raised, err)
		}
		if _, err := e.Ack("acme", a.ID, "ana", t0); err != nil {
			t.Fatal(err)
		}
		if err := e.kept.Delete("acme", alertKey(a.ID)); err != nil {
			t.Fatal(err)
		}
		if _, ok, _ := e.Dismissal("acme", writer, later); !ok {
			t.Fatal("dropping the alert lost its dismissal")
		}
		if err := e.KeepDismissal("acme", Dismissal{Key: " ", By: "ana", At: t0}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("a dismissal of no key = %v, want ErrInvalid", err)
		}
		if err := e.KeepDismissal("acme", Dismissal{Key: writer, At: t0}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("a dismissal by nobody = %v, want ErrInvalid", err)
		}
	})
}

// A tenant keeps at most MaxDismissals: one more drops the oldest. A
// dismissal older than DismissalLife reads as none, and the next write drops
// it.
func TestDismissalsAreBoundedAndExpire(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		e, err := Open(open(t))
		if err != nil {
			t.Fatal(err)
		}
		key := func(i int) string { return fmt.Sprintf("suggestion/agent.flagged/agent-%d", i) }
		for i := range MaxDismissals + 1 {
			if err := e.KeepDismissal("acme", Dismissal{Key: key(i), By: "ana", At: t0.Add(time.Duration(i) * time.Minute)}); err != nil {
				t.Fatalf("dismissal %d: %v", i, err)
			}
		}
		at := t0.Add(MaxDismissals * time.Minute)
		if _, ok, _ := e.Dismissal("acme", key(0), at); ok {
			t.Fatal("the oldest dismissal was kept past the bound")
		}
		for _, i := range []int{1, MaxDismissals / 2, MaxDismissals} {
			if _, ok, _ := e.Dismissal("acme", key(i), at); !ok {
				t.Fatalf("dismissal %d was dropped", i)
			}
		}
		if n := len(dismissed(t, e, "acme")); n != MaxDismissals {
			t.Fatalf("the tenant keeps %d dismissals, want %d", n, MaxDismissals)
		}

		// Ninety days after a dismissal it reads as none, and the next
		// write drops every dismissal that old.
		gone := t0.Add(DismissalLife + time.Duration(MaxDismissals/2)*time.Minute)
		if _, ok, _ := e.Dismissal("acme", key(1), gone); ok {
			t.Fatal("a dismissal older than 90 days still reads")
		}
		if _, ok, _ := e.Dismissal("acme", key(MaxDismissals), gone); !ok {
			t.Fatal("a dismissal younger than 90 days was not read")
		}
		if err := e.KeepDismissal("acme", Dismissal{Key: "suggestion/agent.flagged/late", By: "ana", At: gone}); err != nil {
			t.Fatal(err)
		}
		left := dismissed(t, e, "acme")
		if len(left) >= MaxDismissals/2+2 || !slices.Contains(left, "suggestion/agent.flagged/late") {
			t.Fatalf("after 90 days %d dismissals are kept: %v", len(left), left[:min(len(left), 5)])
		}
		for _, k := range left {
			if d, ok, _ := e.Dismissal("acme", k, gone); !ok || gone.Sub(d.At) >= DismissalLife {
				t.Fatalf("%s is kept past 90 days: %+v", k, d)
			}
		}
	})
}

// Forgetting a dismissal, as Undo does, leaves the key as if nobody had
// dismissed it. Forgetting one that is not kept is no error.
func TestForgettingADismissal(t *testing.T) {
	e := NewEngine()
	key := "suggestion/agent.flagged/writer"
	if err := e.KeepDismissal("acme", Dismissal{Key: key, By: "ana", At: t0}); err != nil {
		t.Fatal(err)
	}
	if err := e.ForgetDismissal("acme", key); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := e.Dismissal("acme", key, t0); err != nil || ok {
		t.Fatalf("a forgotten dismissal reads %v, %v", ok, err)
	}
	if err := e.ForgetDismissal("acme", key); err != nil {
		t.Fatalf("forgetting twice = %v", err)
	}
	if err := e.ForgetDismissal("acme", "never/dismissed"); err != nil {
		t.Fatalf("forgetting a key nobody dismissed = %v", err)
	}
	// Dismissing it again keeps it again.
	if err := e.KeepDismissal("acme", Dismissal{Key: key, By: "bob", At: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if d, ok, _ := e.Dismissal("acme", key, t0.Add(time.Hour)); !ok || d.By != "bob" {
		t.Fatalf("dismissing after forgetting = %+v, %v", d, ok)
	}
}

// A dismissal is its tenant's alone: another tenant's key of the same name
// is not dismissed, and forgetting there forgets nothing here.
func TestDismissalsAreTheirTenantsAlone(t *testing.T) {
	e := NewEngine()
	key := "suggestion/agent.flagged/writer"
	if err := e.KeepDismissal("acme", Dismissal{Key: key, By: "ana", At: t0}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := e.Dismissal("globex", key, t0); err != nil || ok {
		t.Fatalf("another tenant reads acme's dismissal: %v, %v", ok, err)
	}
	if err := e.ForgetDismissal("globex", key); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.Dismissal("acme", key, t0); !ok {
		t.Fatal("another tenant's forgetting forgot acme's dismissal")
	}
	for i := range MaxDismissals {
		if err := e.KeepDismissal("globex", Dismissal{Key: fmt.Sprintf("suggestion/agent.flagged/g-%d", i), By: "gus", At: t0.Add(time.Duration(i+1) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := e.Dismissal("acme", key, t0); !ok {
		t.Fatal("another tenant's dismissals counted against acme's bound")
	}
	if err := e.KeepDismissal("", Dismissal{Key: key, By: "ana", At: t0}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a dismissal in no tenant = %v, want ErrInvalid", err)
	}
}

// Restating changes only what an open alert says and who it is for; an
// alert no longer open stays as it was resolved.
func TestRestateChangesOnlyAnOpenAlert(t *testing.T) {
	e := NewEngine()
	key := "suggestion/agent.flagged/writer"
	a, _, err := e.Raise("acme", key, Alert{Kind: Suggestion, Severity: Warning, Priority: Low, Title: "Humagen Writer: 1 flagged answer", Body: "Wrong 1", Who: []string{"ana"}, Action: "/agents/writer/evals", At: t0})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Restate("acme", a.ID, "Humagen Writer: 2 flagged answers", "Wrong 1, Failed check 1", []string{"role:admin"})
	if err != nil || got.Title != "Humagen Writer: 2 flagged answers" || got.Body != "Wrong 1, Failed check 1" || !slices.Equal(got.Who, []string{"role:admin"}) ||
		got.Action != a.Action || got.Rule != key || got.Kind != Suggestion || !got.At.Equal(t0) {
		t.Fatalf("Restate = %+v, %v", got, err)
	}
	if _, err := e.Ack("acme", a.ID, "humagen", t0); err != nil {
		t.Fatal(err)
	}
	got, err = e.Restate("acme", a.ID, "Humagen Writer: 3 flagged answers", "Wrong 3", []string{"ana"})
	if err != nil || got.Title != "Humagen Writer: 2 flagged answers" || got.Open() {
		t.Fatalf("a resolved alert was restated: %+v, %v", got, err)
	}
	if _, err := e.Restate("acme", "al-99", "x", "", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restating a missing alert = %v", err)
	}
	if _, err := e.Restate("acme", a.ID, " ", "", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("restating with no title = %v", err)
	}
}

// dismissed lists the keys a tenant keeps dismissals for.
func dismissed(t *testing.T, e *Engine, tenant string) []string {
	t.Helper()
	items, _, err := e.kept.List(tenant, state.Query{Prefix: dismissedPrefix, Limit: state.MaxList})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Value.Dismissed.Key)
	}
	return out
}

// A person's dismissals of one kind are read back newest first, since a
// time and within DismissalLife, and nobody else's are among them.
func TestDismissalsByOnePersonOfOneKind(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		e, err := Open(open(t))
		if err != nil {
			t.Fatal(err)
		}
		keep := func(key, by string, at time.Time) {
			t.Helper()
			if err := e.KeepDismissal("acme", Dismissal{Key: key, By: by, At: at}); err != nil {
				t.Fatal(err)
			}
		}
		keep("suggestion/agent.unused/a", "ana", t0)
		keep("suggestion/agent.unused/b", "ana", t0.Add(2*time.Hour))
		keep("suggestion/agent.unused/c", "bob", t0.Add(3*time.Hour))
		keep("suggestion/agent.flagged/a", "ana", t0.Add(4*time.Hour))
		got, err := e.DismissalsBy("acme", "ana", "suggestion/agent.unused/", t0, t0.Add(5*time.Hour))
		if err != nil || len(got) != 2 || got[0].Key != "suggestion/agent.unused/b" || got[1].Key != "suggestion/agent.unused/a" {
			t.Fatalf("ana's unused dismissals = %+v, %v", got, err)
		}
		if got, _ := e.DismissalsBy("acme", "ana", "suggestion/agent.unused/", t0.Add(time.Hour), t0.Add(5*time.Hour)); len(got) != 1 {
			t.Fatalf("since an hour in, %+v", got)
		}
		if got, _ := e.DismissalsBy("acme", "ana", "suggestion/agent.unused/", t0, t0.Add(DismissalLife+time.Hour)); len(got) != 1 {
			t.Fatalf("past the first's life, %+v", got)
		}
		if _, err := e.DismissalsBy("acme", "", "", t0, t0); !errors.Is(err, ErrInvalid) {
			t.Fatalf("no person = %v", err)
		}
	})
}
