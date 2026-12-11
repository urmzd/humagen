package memory

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// A change asked for in words is a proposal: nothing is sent until a person
// keeps it, an edit then takes the note's place under its id, and a forget
// removes the note.
func TestProposedChangesWaitForAPerson(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		s, err := Open(open(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		deploy, _ := s.AddDetailed("acme", "lead", "Deploys run from the old script.", Person, Approved, "ada", now, Details{Kind: Decision})
		owner, _ := s.Add("acme", "lead", "Ada owns the release checklist.", Person, Approved, "ada", now)
		filed, err := s.Propose("acme", "lead", []Change{
			{Op: OpAdd, Text: "Releases happen on Tuesdays.", Kind: Decision},
			{Op: OpEdit, ID: deploy.ID, Text: "Deploys run from the pipeline."},
			{Op: OpForget, ID: owner.ID},
		}, "ben", now)
		if err != nil || len(filed) != 3 {
			t.Fatalf("filed %+v, %v", filed, err)
		}
		for _, n := range filed {
			if n.Status != Pending || n.By != "ben" {
				t.Fatalf("not a proposal by its asker: %+v", n)
			}
		}
		if filed[1].Replaces != deploy.ID || filed[1].Kind != Decision || filed[2].Replaces != owner.ID || !filed[2].Forget || filed[2].Text != owner.Text {
			t.Fatalf("edit and forget: %+v %+v", filed[1], filed[2])
		}
		if got := promptOf(t, s, "acme", "lead"); strings.Contains(got, "Tuesdays") || strings.Contains(got, "pipeline") || !strings.Contains(got, "old script") || !strings.Contains(got, "checklist") {
			t.Fatalf("a proposal was sent before it was kept: %q", got)
		}
		// Read back from the files, the proposals are what was filed.
		for _, n := range listOf(t, s, "acme", "lead") {
			if n.Status == Approved && (n.Replaces != "" || n.Forget) {
				t.Fatalf("an approved note replaces another: %+v", n)
			}
			if n.ID == filed[2].ID && (!n.Forget || n.Replaces != owner.ID) {
				t.Fatalf("the forget was not kept as written: %+v", n)
			}
		}
		if _, err := s.Approve("acme", "lead", []string{filed[0].ID, filed[1].ID, filed[2].ID}, Review{By: "ada", At: now}); err != nil {
			t.Fatal(err)
		}
		notes := listOf(t, s, "acme", "lead")
		if len(notes) != 2 {
			t.Fatalf("notes = %+v", notes)
		}
		if notes[0].ID != deploy.ID || notes[0].Text != "Deploys run from the pipeline." || notes[0].By != "ada" || notes[0].EditedBy != "ada" || notes[0].Kind != Decision {
			t.Fatalf("the edit did not take the note's place: %+v", notes[0])
		}
		if notes[1].Text != "Releases happen on Tuesdays." || notes[1].Status != Approved || notes[1].ReviewedBy != "ada" {
			t.Fatalf("the addition: %+v", notes[1])
		}
	})
}

// What changes nothing, names no note or repeats one is not proposed, and a
// note has one open change at a time.
func TestProposeLeavesOutWhatChangesNothing(t *testing.T) {
	s := NewStore()
	a, _ := s.Add("acme", "lead", "The launch is in Q4.", Person, Approved, "ada", now)
	filed, err := s.Propose("acme", "lead", []Change{
		{Op: OpAdd, Text: "the launch is in q4."},
		{Op: OpEdit, ID: a.ID, Text: "The launch is in Q4."},
		{Op: OpEdit, ID: "m_missing", Text: "Something else."},
		{Op: OpForget, ID: "m_missing"},
		{Op: "rename", ID: a.ID, Text: "x"},
	}, "ben", now)
	if err != nil || len(filed) != 0 {
		t.Fatalf("filed %+v, %v", filed, err)
	}
	if _, err := s.Propose("acme", "lead", []Change{{Op: OpForget, ID: a.ID}}, "ben", now); err != nil {
		t.Fatal(err)
	}
	if filed, _ := s.Propose("acme", "lead", []Change{{Op: OpEdit, ID: a.ID, Text: "The launch is in Q1."}}, "ben", now); len(filed) != 0 {
		t.Fatalf("a second open change for one note: %+v", filed)
	}
	if _, err := s.Propose("acme", "lead", make([]Change, MaxChanges+1), "ben", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too many changes: %v", err)
	}
	if _, err := s.Propose("acme", "lead", nil, "", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nobody asked: %v", err)
	}
}

// A forget whose note was removed since keeps nothing; an edit whose note
// was removed since is added.
func TestKeepingAChangeToAGoneNote(t *testing.T) {
	s := NewStore()
	a, _ := s.Add("acme", "lead", "Standup is at nine.", Person, Approved, "ada", now)
	b, _ := s.Add("acme", "lead", "Retros are on Fridays.", Person, Approved, "ada", now)
	filed, _ := s.Propose("acme", "lead", []Change{{Op: OpForget, ID: a.ID}, {Op: OpEdit, ID: b.ID, Text: "Retros are on Thursdays."}}, "ben", now)
	_ = s.Remove("acme", "lead", a.ID)
	_ = s.Remove("acme", "lead", b.ID)
	if n, err := s.Approve("acme", "lead", []string{filed[0].ID, filed[1].ID}); err != nil || n != 2 {
		t.Fatalf("approved %d, %v", n, err)
	}
	notes := listOf(t, s, "acme", "lead")
	if len(notes) != 1 || notes[0].Text != "Retros are on Thursdays." || notes[0].Replaces != "" {
		t.Fatalf("notes = %+v", notes)
	}
}

// Memory turned off stays off when its notes are deleted, and is one owner's.
func TestMemoryOffOutlivesItsNotes(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		s, err := Open(open(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		if off, err := s.Off("acme", "lead"); err != nil || off {
			t.Fatalf("a new owner is off: %v, %v", off, err)
		}
		_, _ = s.Add("acme", "lead", "The launch is in Q4.", Person, Approved, "ada", now)
		if err := s.SetOff("acme", "lead", true); err != nil {
			t.Fatal(err)
		}
		if err := s.Drop("acme", "lead"); err != nil {
			t.Fatal(err)
		}
		if off, _ := s.Off("acme", "lead"); !off {
			t.Fatal("deleting the notes turned memory back on")
		}
		if len(listOf(t, s, "acme", "lead")) != 0 {
			t.Fatal("notes outlived Drop")
		}
		for _, other := range [][2]string{{"acme", "helper"}, {"globex", "lead"}} {
			if off, _ := s.Off(other[0], other[1]); off {
				t.Fatalf("%v is off", other)
			}
		}
		if err := s.SetOff("acme", "lead", false); err != nil {
			t.Fatal(err)
		}
		if off, _ := s.Off("acme", "lead"); off {
			t.Fatal("still off")
		}
	})
}
