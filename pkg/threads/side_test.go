package threads_test

import (
	"errors"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A side thread stays a private branch of its session: no write the store
// takes can make it shared or take it out of its session, whoever asks. Its
// starter may add people to it.
func TestASideThreadStaysPrivateUnderItsSession(t *testing.T) {
	s, err := threads.Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	const parent = "s_00000000000000000000000000000001"
	const id = "s_00000000000000000000000000000002"
	side := threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Session: &threads.SessionIdentity{Agent: "lead", Parent: parent, Side: true}}

	for name, bad := range map[string]func(threads.Thread) threads.Thread{
		"shared":     func(th threads.Thread) threads.Thread { th.Visibility = threads.Shared; return th },
		"no starter": func(th threads.Thread) threads.Thread { th.CreatedBy = ""; return th },
		"under a place": func(th threads.Thread) threads.Thread {
			s := *th.Session
			s.Parent = "console://x"
			th.Session = &s
			return th
		},
	} {
		if _, err := s.Create("acme", bad(side), t0); !errors.Is(err, threads.ErrInvalid) {
			t.Errorf("%s side thread = %v", name, err)
		}
	}

	th, err := s.Create("acme", side, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !threads.Side(th) {
		t.Fatal("the record does not read as a side thread")
	}
	// An agent answering joins it, as in any conversation.
	if _, err := s.Join("acme", id, []threads.Participant{{Kind: threads.Agent, Name: "lead"}}, t0); err != nil {
		t.Fatalf("the answering agent could not join: %v", err)
	}
	th, _ = s.Get("acme", id)
	if th, err = s.Participants("acme", id, th.Version, []threads.Participant{{Kind: threads.Person, Name: "bo"}}, nil, nil, "ana", t0); err != nil {
		t.Fatalf("a person could not be added to the side thread: %v", err)
	}
	if _, err := s.Share("acme", id, th.Version, "", "general", "lead", []string{"lead"}, "", nil, nil, "ana", t0); !errors.Is(err, threads.ErrInvalid) {
		t.Errorf("the side thread was shared: %v", err)
	}
	if _, err := s.Update("acme", id, th.Version, t0, func(th *threads.Thread) error { th.Visibility = threads.Shared; return nil }); !errors.Is(err, threads.ErrInvalid) {
		t.Errorf("the side thread was made shared: %v", err)
	}
	if _, err := s.Update("acme", id, th.Version, t0, func(th *threads.Thread) error { th.Session.Side = false; return nil }); !errors.Is(err, threads.ErrInvalid) {
		t.Errorf("the side thread stopped being one: %v", err)
	}
	got, err := s.Get("acme", id)
	if err != nil || got.Visibility != threads.Private || len(got.Participants) != 3 || !threads.Side(got) {
		t.Fatalf("the side thread changed: %+v, %v", got, err)
	}
}
