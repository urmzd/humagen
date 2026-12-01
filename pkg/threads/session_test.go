package threads_test

import (
	"errors"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestSessionIdentitySurvivesRestartAndCannotBeReassigned(t *testing.T) {
	db := state.NewMemory()
	s, err := threads.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	const id = "s_00000000000000000000000000000001"
	th, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Session: &threads.SessionIdentity{Agent: "lead", Parent: "console://ana"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*threads.Thread) error{
		func(th *threads.Thread) error { th.Session = nil; return nil },
		func(th *threads.Thread) error {
			th.Session.Agent = "other"
			th.Default = "other"
			th.Agents = []string{"other"}
			return nil
		},
		func(th *threads.Thread) error { th.Agents = append(th.Agents, "other"); return nil },
	} {
		if _, err := s.Update("acme", id, th.Version, t0, change); !errors.Is(err, threads.ErrInvalid) {
			t.Fatalf("session reassignment = %v", err)
		}
	}
	th.Session.Label = "changed outside store"
	reopened, err := threads.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get("acme", id)
	if err != nil || got.Session.Agent != "lead" || got.Session.Label != "" {
		t.Fatalf("stored identity changed: %+v, %v", got, err)
	}
	if _, err := reopened.Get("other", id); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("cross tenant read = %v", err)
	}
}

func TestASessionIsHandedOffOnlyByHandOffAndTheTranscriptSaysSo(t *testing.T) {
	db := state.NewMemory()
	s, err := threads.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	const id = "s_00000000000000000000000000000002"
	th, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Session: &threads.SessionIdentity{Agent: "lead", Parent: "console://ana"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Post("acme", id, threads.Message{By: "ana", Text: "hello"}, t0); err != nil {
		t.Fatal(err)
	}
	// Update never changes who answers a session: only HandOff does, with a record.
	if _, err := s.Update("acme", id, th.Version, t0, func(th *threads.Thread) error {
		th.Default, th.Agents = "scribe", []string{"scribe"}
		return nil
	}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("Update changing a session's agent = %v", err)
	}
	handoff := func(from, to string) threads.Message {
		return threads.Message{By: "ana", Name: "Ana", Text: threads.HandoffText(from, to), Handoff: &threads.Handoff{From: from, To: to}}
	}
	if _, _, err := s.HandOff("acme", id, th.Version, handoff("scribe", "lead"), t0); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("handing off from an agent that does not answer = %v", err)
	}
	if _, _, err := s.HandOff("acme", id, th.Version+1, handoff("lead", "scribe"), t0); !errors.Is(err, threads.ErrVersion) {
		t.Fatalf("handing off at a stale version = %v", err)
	}
	bad := handoff("lead", "scribe")
	bad.Text = "something else"
	if _, _, err := s.HandOff("acme", id, th.Version, bad, t0); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("a handoff saying something else = %v", err)
	}
	got, m, err := s.HandOff("acme", id, th.Version, handoff("lead", "scribe"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Answering() != "scribe" || got.Session.Agent != "lead" || got.Handoffs != 1 || got.Version != th.Version+1 {
		t.Fatalf("after a handoff: %+v", got)
	}
	if m.ID != "m-2" || m.Prev != "m-1" || m.Handoff == nil || m.Handoff.To != "scribe" {
		t.Fatalf("handoff message = %+v", m)
	}
	reopened, err := threads.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := reopened.Get("acme", id); err != nil || kept.Answering() != "scribe" || kept.Agents[0] != "scribe" {
		t.Fatalf("stored handoff = %+v, %v", kept, err)
	}
	// Handed back, the session's first agent answers again; the count stays.
	back, _, err := s.HandOff("acme", id, got.Version, handoff("scribe", "lead"), t0)
	if err != nil || back.Answering() != "lead" || back.Handoffs != 2 {
		t.Fatalf("handed back = %+v, %v", back, err)
	}
}

func TestWhoAnswersIsSetOnItsOwnAndDefaultsByTheRoom(t *testing.T) {
	s := threads.NewStore()
	const id = "s_00000000000000000000000000000003"
	th, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Session: &threads.SessionIdentity{Agent: "lead", Parent: "console://ana"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if mode, chosen := threads.WhoAnswersOf(th); mode != threads.AnswersAgent || chosen {
		t.Fatalf("a one-to-one session = %s, %v", mode, chosen)
	}
	two := th
	two.Participants = []threads.Participant{{Kind: threads.Person, Name: "ana"}, {Kind: threads.Person, Name: "bo"}, {Kind: threads.Agent, Name: "lead"}}
	if mode, chosen := threads.WhoAnswersOf(two); mode != threads.AnswersAgent || chosen {
		t.Fatalf("a session with two people = %s, %v", mode, chosen)
	}
	shared := th
	shared.Visibility = threads.Shared
	if mode, chosen := threads.WhoAnswersOf(shared); mode != threads.AnswersAgent || chosen {
		t.Fatalf("a shared session = %s, %v", mode, chosen)
	}
	slack := two
	slack.Surface = &threads.Surface{Client: "slack", Channel: "C1", TS: "1.2"}
	if mode, _ := threads.WhoAnswersOf(slack); mode != threads.AnswersAgent {
		t.Fatalf("a surface's session = %s", mode)
	}
	child := two
	child.Session = &threads.SessionIdentity{Agent: "lead", Parent: "s_00000000000000000000000000000009"}
	if mode, _ := threads.WhoAnswersOf(child); mode != threads.AnswersAgent {
		t.Fatalf("a child session = %s", mode)
	}
	if _, err := s.Update("acme", id, th.Version, t0, func(th *threads.Thread) error { th.WhoAnswers = threads.AnswersNamed; return nil }); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("Update setting who answers = %v", err)
	}
	if _, _, err := s.SetWhoAnswers("acme", id, "everyone", threads.Message{By: "ana"}, t0); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("an unknown mode = %v", err)
	}
	got, _, err := s.SetWhoAnswers("acme", id, threads.AnswersDecide, threads.Message{By: "ana"}, t0)
	if err != nil || got.WhoAnswers != threads.AnswersDecide || got.Version != th.Version {
		t.Fatalf("SetWhoAnswers = %+v, %v", got, err)
	}
	if mode, chosen := threads.WhoAnswersOf(got); mode != threads.AnswersDecide || !chosen {
		t.Fatalf("chosen = %s, %v", mode, chosen)
	}
	if got, _, err = s.SetWhoAnswers("acme", id, "", threads.Message{By: "ana"}, t0); err != nil || got.WhoAnswers != "" {
		t.Fatalf("back to the default = %+v, %v", got, err)
	}
}

// A session keeps its agent answering when a second person joins or it is
// shared: nothing changes who answers but a person choosing, and the mode
// still reads as the default, not as chosen.
func TestASecondPersonOrAShareKeepsTheAgentAnswering(t *testing.T) {
	s := threads.NewStore()
	const id = "s_00000000000000000000000000000004"
	th, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true}}, Session: &threads.SessionIdentity{Agent: "lead", Parent: threads.ConsolePlace + "ana"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Post("acme", id, threads.Message{By: "ana", Text: "hello"}, t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("acme", id); got.WhoAnswers != "" {
		t.Fatalf("the starter posting pinned %q", got.WhoAnswers)
	}
	if _, _, err := s.Post("acme", id, threads.Message{By: "bo", Text: "hi all"}, t0); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get("acme", id)
	if mode, chosen := threads.WhoAnswersOf(got); got.WhoAnswers != "" || mode != threads.AnswersAgent || chosen {
		t.Fatalf("a second person joining by posting: %q, %q, %v", got.WhoAnswers, mode, chosen)
	}

	const other = "s_00000000000000000000000000000005"
	if _, err := s.Create("acme", threads.Thread{ID: other, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true}}, Session: &threads.SessionIdentity{Agent: "lead", Parent: threads.ConsolePlace + "ana2"}}, t0); err != nil {
		t.Fatal(err)
	}
	cur, _ := s.Get("acme", other)
	shared, err := s.Update("acme", other, cur.Version, t0, func(th *threads.Thread) error { th.Visibility = threads.Shared; return nil })
	if mode, chosen := threads.WhoAnswersOf(shared); err != nil || mode != threads.AnswersAgent || chosen {
		t.Fatalf("shared: %q, %v, %v", mode, chosen, err)
	}
	_ = th
}

// Handing a session off does not make the person who did it a participant,
// so it changes nobody's default; only posting does.
func TestAHandoffDoesNotAddItsActor(t *testing.T) {
	s := threads.NewStore()
	const id = "s_00000000000000000000000000000006"
	th, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true}}, Session: &threads.SessionIdentity{Agent: "lead", Parent: threads.ConsolePlace + "ana"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := s.HandOff("acme", id, th.Version, threads.Message{By: "owner", Text: threads.HandoffText("lead", "scribe"), Handoff: &threads.Handoff{From: "lead", To: "scribe"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Participants) != 1 || got.WhoAnswers != "" {
		t.Fatalf("after a project owner's handoff: %+v, %q", got.Participants, got.WhoAnswers)
	}
}

// A change of who answers is recorded in the transcript, said by who made it.
func TestAChangeOfWhoAnswersIsATranscriptLine(t *testing.T) {
	s := threads.NewStore()
	const id = "s_00000000000000000000000000000007"
	if _, err := s.Create("acme", threads.Thread{ID: id, Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Default: "lead", Agents: []string{"lead"}, Session: &threads.SessionIdentity{Agent: "lead", Parent: threads.ConsolePlace + "ana"}}, t0); err != nil {
		t.Fatal(err)
	}
	got, m, err := s.SetWhoAnswers("acme", id, threads.AnswersNamed, threads.Message{By: "ana", Name: "Ana"}, t0)
	if err != nil || got.WhoAnswers != threads.AnswersNamed {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if m == nil || m.WhoAnswers == nil || m.WhoAnswers.From != threads.AnswersAgent || m.WhoAnswers.To != threads.AnswersNamed || m.Text != threads.WhoAnswersText(threads.AnswersAgent, threads.AnswersNamed) {
		t.Fatalf("the line: %+v", m)
	}
	if _, m, err = s.SetWhoAnswers("acme", id, threads.AnswersNamed, threads.Message{By: "ana"}, t0); err != nil || m != nil {
		t.Fatalf("setting it again wrote %+v, %v", m, err)
	}
}
