package library_test

import (
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
)

// Offered lists only what is published, and a revision published through the
// same store is offered at once, whatever it last read.
func TestOfferedListsWhatIsPublished(t *testing.T) {
	s, err := library.Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	scope, now := library.Scope{Kind: "workspace"}, time.Now()
	names := func(tenant string) []string {
		t.Helper()
		offers, unreadable, err := s.Offered(tenant, scope)
		if err != nil || len(unreadable) != 0 {
			t.Fatalf("offered: %v, unreadable %v", err, unreadable)
		}
		out := []string{}
		for _, o := range offers {
			out = append(out, o.Name+": "+o.Description)
		}
		return out
	}
	if got := names("acme"); len(got) != 0 {
		t.Fatalf("an empty library offers %v", got)
	}
	d := library.Definition{Skill: projects.Skill{Name: "go-style", Description: "Checks Go style", Instructions: "Check it."}}
	if _, err := s.Draft("acme", "ana", scope, d, 0, nil, now); err != nil {
		t.Fatal(err)
	}
	if got := names("acme"); len(got) != 0 {
		t.Fatalf("a draft is offered: %v", got)
	}
	if err := s.Tested("acme", scope, "go-style", 1, "run-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish("acme", "ana", scope, "go-style", 1, now); err != nil {
		t.Fatal(err)
	}
	if got := names("acme"); len(got) != 1 || got[0] != "go-style: Checks Go style" {
		t.Fatalf("a published skill is offered as %v", got)
	}
	if got := names("globex"); len(got) != 0 {
		t.Fatalf("another workspace is offered %v", got)
	}
}
