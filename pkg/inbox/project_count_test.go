package inbox

import (
	"fmt"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func TestProjectCountUsesReaderCountersAndConfinement(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := OpenStore(st)
		if err != nil {
			t.Fatal(err)
		}
		var first Message
		for i, project := range []string{"Field", "Field", "Other"} {
			m, _, err := s.Raise(acme, project+string(rune('a'+i)), Message{Kind: KindAlert, Subject: project, Source: Source{Project: project}, Parts: []Part{{Type: PartAlert}}}, t0)
			if err != nil {
				t.Fatal(err)
			}
			if first.ID == "" {
				first = m
			}
		}
		if _, err := s.Read(acme, first.ID, "ada", true, t0); err != nil {
			t.Fatal(err)
		}
		rebuilt, err := OpenStore(st)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []*Store{s, rebuilt} {
			q := Query{Reader: "ada", Sees: func(m Message) bool { return m.Source.Project != "Other" }}
			if got := countProject(s, acme, "Field", q); got.Unread != 1 {
				t.Fatalf("ada Field = %+v", got)
			}
			q.Reader = "bo"
			if got := countProject(s, acme, "Field", q); got.Unread != 2 {
				t.Fatalf("bo Field = %+v", got)
			}
			if got := countProject(s, acme, "Other", q); got != (Counts{}) {
				t.Fatalf("hidden Other = %+v", got)
			}
			if got := countProject(s, acme, "", q); got != (Counts{}) {
				t.Fatalf("workspace includes its descendants: %+v", got)
			}
		}
	})
}

// A read tells its caller what a batch of messages is about before it asks
// whether the reader sees any of them, so the caller reads what it needs for
// the whole batch together: a page of messages and a count alike.
func TestAReadTellsWhatABatchIsAboutBeforeItAsks(t *testing.T) {
	s := NewStore()
	for i, thread := range []string{"t-one", "t-two", "t-three"} {
		if _, _, err := s.RaiseOnce("t", fmt.Sprintf("m%d", i), Message{Kind: KindFailure, Subject: "A run failed", From: From{Kind: "system", Name: "Humagen"}, Source: Source{Project: "p", Thread: thread, Run: "r-" + thread}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for name, read := range map[string]func(Query) error{
		"page": func(q Query) error { _, _, err := s.Page("t", q); return err },
		"count": func(q Query) error {
			_, err := s.Count("t", q)
			return err
		},
		"count by project": func(q Query) error { _, err := s.CountProjects("t", q); return err },
	} {
		told := map[string]bool{}
		asked := 0
		q := Query{Reader: "reader",
			About: func(sources []Source) {
				for _, source := range sources {
					told[source.Thread] = true
				}
			},
			Sees: func(m Message) bool {
				asked++
				if !told[m.Source.Thread] {
					t.Errorf("%s: asked about %q before telling of it", name, m.Source.Thread)
				}
				return true
			},
		}
		if err := read(q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(told) != 3 || asked == 0 {
			t.Errorf("%s: told of %d threads and asked %d times, want 3 and some", name, len(told), asked)
		}
	}
}
