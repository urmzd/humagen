package platform

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A reservation made during a slow start counts on another replica. Revoking
// it while its original lease is still starting cannot bring it back.
func TestComputerDirectoryReservesAndRevokesAcrossReplicas(t *testing.T) {
	st := state.NewMemory()
	cfg := Config{Backends: Backends{Shared: st}}
	first := &Platform{cfg: cfg, now: time.Now}
	next := &Platform{cfg: cfg, now: time.Now}
	record := computerRecord{
		Computer: Computer{ExpiresAt: time.Now().Add(time.Hour)},
		Owner:    "sam", Session: "one",
	}
	for i := range maxOwnerComputers {
		record.ID = strconv.Itoa(i)
		if err := first.reserveComputer("acme", record); err != nil {
			t.Fatal(err)
		}
	}
	extra := record
	extra.ID = "extra"
	extra.Session = "two"
	if err := next.reserveComputer("acme", extra); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatalf("changed session and replica evaded the quota: %v", err)
	}
	if err := next.reserveComputer("other", extra); err != nil {
		t.Fatal(err)
	}
	for _, denied := range []struct{ tenant, owner, session string }{
		{"other", "sam", "one"},
		{"acme", "lee", "one"},
		{"acme", "sam", "two"},
	} {
		if err := next.changeComputer(denied.tenant, denied.owner, denied.session, record.ID, nil); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("unexpected revoke: %+v %v", denied, err)
		}
	}
	if err := next.changeComputer("acme", "sam", "one", record.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := first.changeComputer("acme", "sam", "one", record.ID, &record.Computer); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("late start restored a revoked computer: %v", err)
	}
	if err := next.reserveComputer("acme", extra); err != nil {
		t.Fatalf("stop did not restore a slot: %v", err)
	}
}

// A tenant's places are given in the order they were asked for, whichever
// replica holds the request. A process that died gives its places back.
func TestComputerPlacesAreGivenInOrder(t *testing.T) {
	now := time.Now()
	st := state.NewMemory()
	cfg := Config{Backends: Backends{Shared: st}}
	clock := func() time.Time { return now }
	first := &Platform{cfg: cfg, now: clock}
	next := &Platform{cfg: cfg, now: clock}
	add := func(p *Platform, id string, alive time.Duration) error {
		return p.reserveComputer("acme", computerRecord{
			Computer: Computer{ID: id, Status: ComputerStarting, ExpiresAt: now.Add(3 * time.Hour)},
			Owner:    "owner-" + id, Session: "one", Alive: now.Add(alive),
		})
	}
	admit := func(p *Platform, id string, want bool) {
		t.Helper()
		if got, err := p.admitComputer("acme", id); err != nil || got != want {
			t.Fatalf("admit %s: %v %v, want %v", id, got, err, want)
		}
	}
	for i := range maxTenantComputers {
		id := "run" + strconv.Itoa(i)
		// The first one's process is about to die.
		alive := time.Hour
		if i == 0 {
			alive = time.Minute
		}
		if err := add(first, id, alive); err != nil {
			t.Fatal(err)
		}
		admit(first, id, true)
	}
	for _, id := range []string{"a", "b"} {
		if err := add(next, id, time.Hour); err != nil {
			t.Fatal(err)
		}
		admit(next, id, false)
	}
	now = now.Add(2 * time.Minute)
	admit(first, "b", false)
	admit(next, "a", true)
	admit(next, "a", true)
	admit(first, "b", false)
	if err := next.changeComputer("acme", "owner-run1", "one", "run1", nil); err != nil {
		t.Fatal(err)
	}
	admit(first, "b", true)
	if _, err := next.admitComputer("acme", "gone"); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("a computer that was stopped: %v", err)
	}
	for i := 0; ; i++ {
		if err := add(next, "more"+strconv.Itoa(i), time.Hour); err != nil {
			if !errors.Is(err, ErrWorkspaceBusy) || i != maxTenantQueue-maxTenantComputers {
				t.Fatalf("the queue holds %d more: %v", i, err)
			}
			break
		}
	}
}
