package threads_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/humagen/pkg/threads"
)

func onSlack(by, text, ts string) threads.Message {
	m := msg(by, text)
	m.SurfaceID = ts
	return m
}

// A message is found by its surface's id for it, and its author's edit
// replaces its words once: the same edit again, and an older one that comes
// late, change nothing, and nobody else edits it.
func TestAnEditReplacesWhatAMessageSaysOnce(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		s, err := threads.Open(open(t))
		if err != nil {
			t.Fatal(err)
		}
		th, _ := start(t, s, "acme", shared("Globex", "renewals"), onSlack("dana", "renew the lease", "1700000000.000100"))
		m, err := s.BySurfaceID("acme", th.ID, "1700000000.000100")
		if err != nil || m.ID != "m-1" {
			t.Fatalf("by its Slack ts = %+v, %v", m, err)
		}
		if _, err := s.BySurfaceID("acme", th.ID, "1700000000.000999"); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("a ts nobody posted = %v", err)
		}
		edit := threads.Revision{By: "dana", Text: "renew the contract", EditID: "1700000000.000500", Mentions: []threads.Mention{{Kind: threads.Agent, Name: "ignite"}}}
		got, changed, err := s.Revise("acme", th.ID, "m-1", edit, t0.Add(time.Minute))
		if err != nil || !changed || got.Text != "renew the contract" || got.EditedAt == nil || got.Revision != 0 || len(got.Mentions) != 0 {
			t.Fatalf("an edit that starts nothing = %+v, %v, %v", got, changed, err)
		}
		if again, changed, err := s.Revise("acme", th.ID, "m-1", edit, t0.Add(2*time.Minute)); err != nil || changed || !again.EditedAt.Equal(*got.EditedAt) {
			t.Fatalf("the same edit again = %+v, %v, %v", again, changed, err)
		}
		late := edit
		late.Text, late.EditID = "renew the least", "1700000000.000400"
		if got, changed, err := s.Revise("acme", th.ID, "m-1", late, t0.Add(2*time.Minute)); err != nil || changed || got.Text != "renew the contract" {
			t.Fatalf("an older edit = %+v, %v, %v", got, changed, err)
		}
		other := threads.Revision{By: "ana", Text: "mine now", EditID: "1700000000.000900"}
		if _, _, err := s.Revise("acme", th.ID, "m-1", other, t0.Add(2*time.Minute)); !errors.Is(err, threads.ErrNotAuthor) {
			t.Fatalf("someone else's edit = %v", err)
		}
		if sum, err := s.Summary("acme", th.ID); err != nil || sum.First != "renew the contract" {
			t.Fatalf("what the thread starts with = %q, %v", sum.First, err)
		}
		if found, _ := s.Search("acme", "lease", time.Time{}, 10, nil); len(found) != 0 {
			t.Fatalf("the old words are still found: %+v", found)
		}
		if found, _ := s.Search("acme", "contract", time.Time{}, 10, nil); len(found) != 1 {
			t.Fatalf("the new words are found %d times", len(found))
		}
		// Answered again: what still answers the old words stops first.
		edit.Text, edit.EditID, edit.Again, edit.Waiting = "cancel it", "1700000000.000600", true, []string{run}
		got, changed, err = s.Revise("acme", th.ID, "m-1", edit, t0.Add(3*time.Minute))
		if err != nil || !changed || got.Revision != 1 || len(got.Mentions) != 1 || got.Followup == nil || got.Followup.Outcome != threads.FollowupReplace {
			t.Fatalf("an edit answered again = %+v, %v, %v", got, changed, err)
		}
		if pending, err := s.Pending("acme", th.ID, 0); err != nil || len(pending) != 1 || pending[0].ID != "m-1" {
			t.Fatalf("pending = %+v, %v", pending, err)
		}
		// Edited once more while it waits: answered once, with the last words.
		edit.Text, edit.EditID = "cancel it today", "1700000000.000700"
		if got, _, err = s.Revise("acme", th.ID, "m-1", edit, t0.Add(4*time.Minute)); err != nil || got.Revision != 1 || got.Text != "cancel it today" {
			t.Fatalf("an edit while it waits = %+v, %v", got, err)
		}
	})
}

// A message its author deletes keeps who posted it and when, and says
// nothing: its words are found nowhere, and it is not waited on.
func TestADeletedMessageSaysNothing(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := threads.Open(st)
		if err != nil {
			t.Fatal(err)
		}
		in := shared("Globex", "renewals")
		in.Title, in.TitleSource = "Renew the lease", threads.TitleGenerated
		th, _ := start(t, s, "acme", in, onSlack("dana", "renew the lease", "1700000000.000100"))
		queued := onSlack("dana", "and the invoice", "1700000000.000200")
		queued.Followup = &threads.Followup{Outcome: threads.FollowupQueue, Waiting: []string{run}}
		post(t, s, "acme", th.ID, queued, t0.Add(time.Minute))
		for _, id := range []string{"m-1", "m-2", "m-2"} {
			got, err := s.Retract("acme", th.ID, id, "Deleted message", t0.Add(2*time.Minute))
			if err != nil || got.Text != "" || got.DeletedAt == nil || got.By != "dana" || got.Followup != nil {
				t.Fatalf("%s deleted = %+v, %v", id, got, err)
			}
		}
		again, err := threads.Open(st)
		if err != nil {
			t.Fatal(err)
		}
		if pending, err := again.Pending("acme", th.ID, 0); err != nil || len(pending) != 0 {
			t.Fatalf("pending = %+v, %v", pending, err)
		}
		rec, err := again.Summary("acme", th.ID)
		if err != nil || rec.Title != "Deleted message" || rec.First != "" || strings.Join(rec.Retracted, " ") != "m-1 m-2" {
			t.Fatalf("the thread = title %q, first %q, retracted %v, %v", rec.Title, rec.First, rec.Retracted, err)
		}
		if found, _ := again.Search("acme", "lease", time.Time{}, 10, nil); len(found) != 0 {
			t.Fatalf("its words are still found: %+v", found)
		}
		if _, _, err := again.Revise("acme", th.ID, "m-1", threads.Revision{By: "dana", Text: "back", EditID: "1700000000.000900"}, t0.Add(3*time.Minute)); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("an edit of a deleted message = %v", err)
		}
		// The place it held stays held: the same Slack message posts nothing.
		if m, fresh, err := again.Post("acme", th.ID, onSlack("dana", "renew the lease", "1700000000.000100"), t0.Add(4*time.Minute)); err != nil || fresh || m.Text != "" {
			t.Fatalf("posted again = %+v, %v, %v", m, fresh, err)
		}
	})
}

// A title a person gave is theirs, and stays when the first message goes.
func TestDeletingTheFirstMessageKeepsAPersonsTitle(t *testing.T) {
	s, err := threads.Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	in := shared("Globex", "renewals")
	in.Title, in.TitleSource = "Contract work", threads.TitlePerson
	th, _ := start(t, s, "acme", in, onSlack("dana", "renew the lease", "1700000000.000100"))
	if _, err := s.Retract("acme", th.ID, "m-1", "Deleted message", t0); err != nil {
		t.Fatal(err)
	}
	if rec, _ := s.Get("acme", th.ID); rec.Title != "Contract work" {
		t.Fatalf("title = %q", rec.Title)
	}
}
