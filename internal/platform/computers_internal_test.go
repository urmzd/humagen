package platform

import (
	"errors"
	"strconv"
	"strings"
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
		if _, err := first.reserveComputer("acme", record); err != nil {
			t.Fatal(err)
		}
	}
	extra := record
	extra.ID = "extra"
	extra.Session = "two"
	if _, err := next.reserveComputer("acme", extra); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatalf("changed session and replica evaded the quota: %v", err)
	}
	if _, err := next.reserveComputer("other", extra); err != nil {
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
	if _, err := next.reserveComputer("acme", extra); err != nil {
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
		_, err := p.reserveComputer("acme", computerRecord{
			Computer: Computer{ID: id, Status: ComputerStarting, ExpiresAt: now.Add(3 * time.Hour)},
			Owner:    "owner-" + id, Session: "one", Alive: now.Add(alive),
		})
		return err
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

// The computer a person has by joining is one, on every replica. When they
// have as many as they may, the one they left longest ago gives way, and one
// they are connected to or started themselves never does.
func TestTheJoinedComputerIsOneAndIdleOnesGiveWay(t *testing.T) {
	now := time.Now()
	st := state.NewMemory()
	cfg := Config{Backends: Backends{Shared: st}}
	clock := func() time.Time { return now }
	first := &Platform{cfg: cfg, now: clock}
	next := &Platform{cfg: cfg, now: clock}
	join := func(p *Platform, id, session string, idle time.Duration) (Computer, error) {
		r := computerRecord{Computer: Computer{ID: id, Status: ComputerStarting, Automatic: true, ExpiresAt: now.Add(time.Hour)}, Owner: "sam", Session: session}
		if idle > 0 {
			r.IdleSince = now.Add(-idle)
		}
		return p.reserveComputer("acme", r)
	}
	if _, err := join(first, "one", "s1", time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, err := join(next, "again", "s1", time.Minute); !errors.Is(err, errComputerJoined) || got.ID != "one" {
		t.Fatalf("joining twice = %+v, %v", got, err)
	}
	if _, err := join(next, "two", "s2", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := join(next, "used", "s3", 0); err != nil {
		t.Fatal(err)
	}
	manual := computerRecord{Computer: Computer{ID: "manual", ExpiresAt: now.Add(time.Hour)}, Owner: "sam", Session: "s4"}
	if _, err := next.reserveComputer("acme", manual); err != nil {
		t.Fatal(err)
	}
	ids := func() string {
		item, err := first.computerDirectory().Lookup("acme", "leases")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range item.Value {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ")
	}
	if _, err := join(first, "five", "s5", 0); err != nil || ids() != "one used manual five" {
		t.Fatalf("the longest idle did not give way: %q, %v", ids(), err)
	}
	if _, err := join(first, "six", "s6", 0); err != nil || ids() != "used manual five six" {
		t.Fatalf("the next idle did not give way: %q, %v", ids(), err)
	}
	if _, err := join(first, "seven", "s7", 0); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatalf("a computer in use gave way: %q, %v", ids(), err)
	}
}
