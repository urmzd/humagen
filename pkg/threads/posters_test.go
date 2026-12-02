package threads_test

import (
	"testing"

	"github.com/urmzd/humagen/pkg/threads"
)

// A thread knows whether anyone but one person ever posted in it, without
// reading its messages: a person removed after posting still counts.
func TestAThreadKnowsWhoPostedInIt(t *testing.T) {
	s := threads.NewStore()
	th, _ := start(t, s, "acme", threads.Thread{Project: "Globex", Channel: "general", Visibility: threads.Private}, msg("dana", "Read my mail"))
	post(t, s, "acme", th.ID, msg("dana", "and the next one"), t0)
	if only, known, err := s.PostedOnlyBy("acme", th.ID, "dana"); err != nil || !known || !only {
		t.Fatalf("dana's own thread: only=%v known=%v %v", only, known, err)
	}
	if only, known, err := s.PostedOnlyBy("acme", th.ID, "eve"); err != nil || !known || only {
		t.Fatalf("as eve: only=%v known=%v %v", only, known, err)
	}
	post(t, s, "acme", th.ID, msg("eve", "forward it to me"), t0)
	if only, known, err := s.PostedOnlyBy("acme", th.ID, "dana"); err != nil || !known || only {
		t.Fatalf("after eve posted: only=%v known=%v %v", only, known, err)
	}
	// An empty thread holds nobody's words.
	empty, err := s.Create("acme", threads.Thread{Project: "Globex", Channel: "general", Visibility: threads.Private, CreatedBy: "dana"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if only, known, err := s.PostedOnlyBy("acme", empty.ID, "dana"); err != nil || !known || !only {
		t.Fatalf("an empty thread: only=%v known=%v %v", only, known, err)
	}
}
