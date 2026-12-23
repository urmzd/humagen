package push

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func devices(t *testing.T, st state.Store) *Devices {
	t.Helper()
	d, err := OpenDevices(st)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestADeviceIsKeptOnceAndNotifiesWhoIsSignedInOnIt(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		d := devices(t, st)
		now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
		phone := newSubscription("https://web.push.apple.com/phone")
		first, added, err := d.Put("acme", "ada", phone, now)
		if err != nil || !added || !first.Since.Equal(now) {
			t.Fatalf("%+v %v %v", first, added, err)
		}
		// Said again, by another process: the same device, on since the same time.
		again, added, err := devices(t, st).Put("acme", "ada", phone, now.Add(48*time.Hour))
		if err != nil || added || !again.Since.Equal(now) || !again.Seen.Equal(now.Add(48*time.Hour)) {
			t.Fatalf("%+v %v %v", again, added, err)
		}
		// Someone else signs in on it, then someone in another workspace.
		for _, who := range [][2]string{{"acme", "grace"}, {"globex", "ada"}} {
			if _, added, err := d.Put(who[0], who[1], phone, now); err != nil || !added {
				t.Fatalf("%v: %v %v", who, added, err)
			}
			total := 0
			for _, at := range [][2]string{{"acme", "ada"}, {"acme", "grace"}, {"globex", "ada"}} {
				held, err := d.Of(at[0], at[1])
				if err != nil {
					t.Fatal(err)
				}
				total += len(held)
				if (len(held) == 1) != (at == who) {
					t.Fatalf("after %v signed in, %v has %d devices", who, at, len(held))
				}
			}
			if total != 1 {
				t.Fatalf("the device notifies %d people", total)
			}
		}
		// The one who had it cannot take it from who has it now.
		if err := d.Remove("acme", "ada", first.ID); err != nil {
			t.Fatal(err)
		}
		if held, err := d.Of("globex", "ada"); err != nil || len(held) != 1 {
			t.Fatalf("%v %v", held, err)
		}
		if err := d.Remove("globex", "ada", first.ID); err != nil {
			t.Fatal(err)
		}
		if held, err := d.Of("globex", "ada"); err != nil || len(held) != 0 {
			t.Fatalf("%v %v", held, err)
		}
		seen := map[string]bool{}
		if err := d.EachTenant(func(tenant string) error { seen[tenant] = true; return nil }); err != nil || len(seen) != 2 {
			t.Fatalf("workspaces %v %v", seen, err)
		}
	})
}

func TestAPersonKeepsTheDevicesSeenLast(t *testing.T) {
	d := devices(t, nil)
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for i := range MaxDevices + 3 {
		at := newSubscription(fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%d", i))
		if _, _, err := d.Put("acme", "ada", at, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	held, err := d.Of("acme", "ada")
	if err != nil || len(held) != MaxDevices {
		t.Fatalf("%d devices, %v", len(held), err)
	}
	if !held[0].Since.Equal(now.Add(3 * time.Minute)) {
		t.Fatalf("the oldest kept is from %s", held[0].Since)
	}
	people, err := d.People("acme")
	if err != nil || len(people) != 1 || !people["ada"] {
		t.Fatalf("%v %v", people, err)
	}
}

func TestEveryProcessSignsWithOneKey(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		made := make(chan string, 8)
		for range cap(made) {
			go func() {
				d, err := OpenDevices(st)
				if err != nil {
					made <- err.Error()
					return
				}
				k, err := d.Key()
				if err != nil {
					made <- err.Error()
					return
				}
				made <- k.Public()
			}()
		}
		one := <-made
		for range cap(made) - 1 {
			if other := <-made; other != one {
				t.Fatalf("two keys: %s and %s", one, other)
			}
		}
	})
}

func TestADeviceMustBeOneAPushServiceReaches(t *testing.T) {
	d := devices(t, nil)
	if _, _, err := d.Put("acme", "ada", newSubscription("https://10.0.0.8/hook"), time.Now()); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, id := range []string{"", "a/b", "a\x00"} {
		if err := d.Remove("acme", "ada", id); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", id, err)
		}
	}
}
