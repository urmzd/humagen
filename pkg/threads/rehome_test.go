package threads_test

import (
	"errors"
	"testing"

	"github.com/urmzd/humagen/pkg/threads"
)

// A surface whose thread was started in one project gets a thread of its own
// in another through Rehome, which the surface finds from then on. The first
// thread keeps its project and its surface. Create still refuses a surface
// another thread holds, and Rehome refuses one held in the same project.
func TestRehomeGivesASurfaceAThreadInAnotherProject(t *testing.T) {
	s := threads.NewStore()
	sf := threads.Surface{Client: "gh", Channel: "acme/site", TS: "pull/815"}
	first, err := s.Create("acme", threads.Thread{ID: "s_00000000000000000000000000000001", Channel: "general", Visibility: threads.Private, Surface: &sf}, t0)
	if err != nil {
		t.Fatal(err)
	}
	moved := threads.Thread{ID: "s_00000000000000000000000000000002", Project: "github", Channel: "general", Visibility: threads.Private, Surface: &sf}
	if _, err := s.Create("acme", moved, t0); !errors.Is(err, threads.ErrExists) {
		t.Fatalf("Create on a held surface = %v", err)
	}
	if _, err := s.Rehome("acme", threads.Thread{ID: "s_00000000000000000000000000000003", Channel: "general", Visibility: threads.Private, Surface: &sf}, t0); !errors.Is(err, threads.ErrExists) {
		t.Fatalf("Rehome in the surface's own project = %v", err)
	}
	got, err := s.Rehome("acme", moved, t0)
	if err != nil || got.Project != "github" {
		t.Fatalf("Rehome = %+v, %v", got, err)
	}
	if found, ok, err := s.BySurface("acme", sf); err != nil || !ok || found.ID != moved.ID {
		t.Fatalf("the surface finds %q, %v, %v", found.ID, ok, err)
	}
	if kept, err := s.Get("acme", first.ID); err != nil || kept.Project != "" || kept.Surface == nil || *kept.Surface != sf {
		t.Fatalf("the first thread = %+v, %v", kept, err)
	}
	if _, err := s.Rehome("acme", moved, t0); !errors.Is(err, threads.ErrExists) {
		t.Fatalf("Rehome again = %v", err)
	}
	if _, err := s.Rehome("acme", threads.Thread{Project: "github", Channel: "general"}, t0); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("Rehome with no surface = %v", err)
	}
}
