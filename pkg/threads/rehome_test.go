package threads_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/humagen/pkg/threads"
)

// A surface whose thread was started in one project gets a thread of its own
// in another through Rehome, which the surface finds from then on, in every
// process. The first thread keeps its project and its surface. Create still
// refuses a surface another thread holds, and Rehome refuses one held in the
// same project.
func TestRehomeGivesASurfaceAThreadInAnotherProject(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		one, err := threads.Open(a)
		if err != nil {
			t.Fatal(err)
		}
		two, err := threads.Open(b)
		if err != nil {
			t.Fatal(err)
		}
		sf := threads.Surface{Client: "gh", Channel: "acme/site", TS: "pull/815"}
		first, err := one.Create("acme", threads.Thread{ID: "s_00000000000000000000000000000001", Channel: "general", Visibility: threads.Private, Surface: &sf}, t0)
		if err != nil {
			t.Fatal(err)
		}
		moved := threads.Thread{ID: "s_00000000000000000000000000000002", Project: "github", Channel: "general", Visibility: threads.Private, Surface: &sf}
		if _, err := two.Create("acme", moved, t0); !errors.Is(err, threads.ErrExists) {
			t.Fatalf("Create on a held surface = %v", err)
		}
		if _, err := two.Rehome("acme", threads.Thread{ID: "s_00000000000000000000000000000003", Channel: "general", Visibility: threads.Private, Surface: &sf}, t0); !errors.Is(err, threads.ErrExists) {
			t.Fatalf("Rehome in the surface's own project = %v", err)
		}
		got, err := two.Rehome("acme", moved, t0)
		if err != nil || got.Project != "github" {
			t.Fatalf("Rehome = %+v, %v", got, err)
		}
		if found, ok, err := one.BySurface("acme", sf); err != nil || !ok || found.ID != moved.ID {
			t.Fatalf("the other process's surface finds %q, %v, %v", found.ID, ok, err)
		}
		if kept, err := one.Get("acme", first.ID); err != nil || kept.Project != "" || kept.Surface == nil || *kept.Surface != sf {
			t.Fatalf("the first thread = %+v, %v", kept, err)
		}
		if _, err := one.Rehome("acme", moved, t0); !errors.Is(err, threads.ErrExists) {
			t.Fatalf("Rehome again = %v", err)
		}
		if _, err := one.Rehome("acme", threads.Thread{Project: "github", Channel: "general"}, t0); !errors.Is(err, threads.ErrInvalid) {
			t.Fatalf("Rehome with no surface = %v", err)
		}
		// In the same project, a session under another label takes the
		// surface; one under the same label does not.
		labelled := func(id, label string) threads.Thread {
			return threads.Thread{ID: id, Project: "github", Channel: "general", Visibility: threads.Private, Surface: &sf, Default: "lead", Agents: []string{"lead"},
				Session: &threads.SessionIdentity{Agent: "lead", Parent: "github://acme/site/pull/815", Label: label}}
		}
		if got, err := two.Rehome("acme", labelled("s_00000000000000000000000000000004", "home:github"), t0); err != nil || got.Session.Label != "home:github" {
			t.Fatalf("Rehome under a new label in the same project = %+v, %v", got, err)
		}
		if _, err := one.Rehome("acme", labelled("s_00000000000000000000000000000005", "home:github"), t0); !errors.Is(err, threads.ErrExists) {
			t.Fatalf("Rehome under the surface's own label = %v", err)
		}
		if found, ok, err := one.BySurface("acme", sf); err != nil || !ok || found.ID != "s_00000000000000000000000000000004" {
			t.Fatalf("the surface finds %q, %v, %v", found.ID, ok, err)
		}
	})
}

// Two processes rehoming one surface at once, as two replicas each filing a
// mention: exactly one thread takes the surface, and both processes find it.
func TestConcurrentRehomesOfOneSurfaceLeaveOneThread(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		stores := make([]*threads.Store, 2)
		for i, st := range []state.Store{a, b} {
			s, err := threads.Open(st)
			if err != nil {
				t.Fatal(err)
			}
			stores[i] = s
		}
		for round := range 20 {
			sf := threads.Surface{Client: "gh", Channel: "acme/site", TS: "pull/" + string(rune('a'+round))}
			if _, err := stores[0].Create("acme", threads.Thread{Channel: "general", Visibility: threads.Private, Surface: &sf}, t0); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			errs := make([]error, 4)
			for i := range errs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, errs[i] = stores[i%2].Rehome("acme", threads.Thread{Project: "github", Channel: "general", Visibility: threads.Private, Surface: &sf}, t0)
				}()
			}
			wg.Wait()
			won := 0
			for _, err := range errs {
				switch {
				case err == nil:
					won++
				case !errors.Is(err, threads.ErrExists):
					t.Fatalf("round %d: %v", round, err)
				}
			}
			for i, s := range stores {
				if found, ok, err := s.BySurface("acme", sf); won != 1 || err != nil || !ok || found.Project != "github" {
					t.Fatalf("round %d: %d won (%v); process %d finds %q in %q", round, won, errs, i, found.ID, found.Project)
				}
			}
		}
	})
}
