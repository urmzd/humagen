package background

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func command(t *testing.T, s *Store, now time.Time) Item {
	t.Helper()
	it, err := s.CreateCommand("acme", CommandSpec{Owner: "ada", Agent: "dev", Session: "s1", Line: "make test",
		Process: Process{Instance: "i-1", ID: "p-1", Lifetime: WithSession}}, now)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func standing(t *testing.T, s *Store) (ids []string) {
	t.Helper()
	if err := s.Commands(context.Background(), func(tenant string, it Item) { ids = append(ids, tenant+"/"+it.ID) }); err != nil {
		t.Fatal(err)
	}
	return ids
}

// Stopping a command leaves it listed until its instance is destroyed, so a
// process that dies in between leaves nothing behind.
func TestAStoppedCommandStandsUntilItIsFinished(t *testing.T) {
	now := time.Now()
	s, err := Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	it := command(t, s, now)
	if _, err := s.Finish("acme", it.ID, "", now); !errors.Is(err, ErrBusy) {
		t.Fatalf("finishing a command nobody ended: %v", err)
	}
	if it, err = s.Stop("acme", it.ID, now); err != nil || it.State != Active || it.Process.Ending != Stopped {
		t.Fatalf("stopped: %+v, %v", it, err)
	}
	if got := standing(t, s); len(got) != 1 || got[0] != "acme/"+it.ID {
		t.Fatalf("standing = %v", got)
	}
	// Whoever ends it first decides how it reads.
	if it, err = s.End("acme", it.ID, Failed, "stuck"); err != nil || it.Process.Ending != Stopped {
		t.Fatalf("ended twice: %+v, %v", it.Process, err)
	}
	if it, err = s.Finish("acme", it.ID, "done", now); err != nil || it.State != Stopped {
		t.Fatalf("finished: %+v, %v", it, err)
	}
	if got := standing(t, s); len(got) != 0 {
		t.Fatalf("standing after the end = %v", got)
	}
}

func TestObserveKeepsTheEndOfTheOutputOnce(t *testing.T) {
	s, err := Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	it := command(t, s, time.Now())
	read := func(p *Process) { p.Output += strings.Repeat("x", MaxCommandOutput) + "end"; p.Offset = 9000 }
	if it, err = s.Observe("acme", it.ID, 0, read); err != nil {
		t.Fatal(err)
	}
	if p := it.Process; len(p.Output) != MaxCommandOutput || !p.Cut || !strings.HasSuffix(p.Output, "end") {
		t.Fatalf("kept %d bytes, cut %v", len(p.Output), p.Cut)
	}
	if _, err := s.Observe("acme", it.ID, 0, read); !errors.Is(err, ErrBusy) {
		t.Fatalf("the same output read twice: %v", err)
	}
}
