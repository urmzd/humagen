package memory

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

var now = time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)

func TestAddCleansAndDeduplicates(t *testing.T) {
	s := NewStore()
	a, err := s.Add("acme", "lead", "  - Releases go out\n on Tuesdays.  ", Person, Approved, "ada", now)
	if err != nil || a.Text != "Releases go out on Tuesdays." {
		t.Fatalf("got %+v, %v", a, err)
	}
	b, _ := s.Add("acme", "lead", "releases go out on tuesdays.", Consolidated, Approved, "run-1", now)
	if b.ID != a.ID || len(listOf(t, s, "acme", "lead")) != 1 {
		t.Fatalf("the same note was stored twice: %+v", listOf(t, s, "acme", "lead"))
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", MaxChars+1)} {
		if _, err := s.Add("acme", "lead", bad, Person, Approved, "ada", now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: got %v", bad[:min(len(bad), 10)], err)
		}
	}
}

func TestMemoryBelongsToOneAgentInOneTenant(t *testing.T) {
	s := NewStore()
	n, _ := s.Add("acme", "lead", "The launch is in Q4.", Person, Approved, "ada", now)
	for _, who := range [][2]string{{"acme", "helper"}, {"globex", "lead"}} {
		if got := listOf(t, s, who[0], who[1]); len(got) != 0 {
			t.Errorf("%v sees %v", who, got)
		}
		if promptOf(t, s, who[0], who[1]) != "" {
			t.Errorf("%v is sent the note", who)
		}
		if err := s.Remove(who[0], who[1], n.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v removed it: %v", who, err)
		}
	}
	if got := promptOf(t, s, "acme", "lead"); !strings.Contains(got, "- The launch is in Q4.") {
		t.Fatalf("prompt = %q", got)
	}
}

// A person's note is never pushed out by an automatic one.
func TestAFullListDropsConsolidatedNotesFirst(t *testing.T) {
	s := NewStore()
	for i := range MaxNotes - 1 {
		if _, err := s.Add("acme", "lead", fmt.Sprintf("person %d", i), Person, Approved, "ada", now); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.Add("acme", "lead", "auto 1", Consolidated, Approved, "run-1", now)
	if _, err := s.Add("acme", "lead", "auto 2", Consolidated, Approved, "run-2", now); err != nil {
		t.Fatal(err)
	}
	notes := listOf(t, s, "acme", "lead")
	if len(notes) != MaxNotes || notes[len(notes)-1].Text != "auto 2" {
		t.Fatalf("got %d notes, last %q", len(notes), notes[len(notes)-1].Text)
	}
	for _, n := range notes {
		if n.Text == "auto 1" {
			t.Fatal("the older automatic note should have made room")
		}
	}

	full := NewStore()
	for i := range MaxNotes {
		_, _ = full.Add("acme", "lead", fmt.Sprintf("person %d", i), Person, Approved, "ada", now)
	}
	if _, err := full.Add("acme", "lead", "auto", Consolidated, Approved, "run-1", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an automatic note displaced a person's: %v", err)
	}
}

// What the memory agent writes is a proposal until a person approves it.
func TestProposalsWaitForApproval(t *testing.T) {
	s := NewStore()
	a, _ := s.Add("acme", "lead", "The launch is in Q4.", Consolidated, Pending, "run-1", now)
	b, _ := s.Add("acme", "lead", "The team ships on Tuesdays.", Consolidated, Pending, "run-1", now)
	if promptOf(t, s, "acme", "lead") != "" {
		t.Fatal("a proposal was sent to the agent before anyone approved it")
	}
	if got := pendingOf(t, s, "acme"); len(got) != 2 || got[0].Agent != "lead" {
		t.Fatalf("pending = %+v", got)
	}
	if len(pendingOf(t, s, "globex")) != 0 {
		t.Fatal("another tenant sees the proposals")
	}

	// Approving for the wrong agent or tenant approves nothing.
	for _, who := range [][2]string{{"acme", "helper"}, {"globex", "lead"}} {
		if n, _ := s.Approve(who[0], who[1], []string{a.ID}); n != 0 {
			t.Fatalf("%v approved a proposal that is not theirs", who)
		}
	}
	n, err := s.Approve("acme", "lead", []string{a.ID, "ghost"})
	if err != nil || n != 1 {
		t.Fatalf("approved %d, %v", n, err)
	}
	if got := promptOf(t, s, "acme", "lead"); !strings.Contains(got, "Q4") || strings.Contains(got, "Tuesdays") {
		t.Fatalf("prompt = %q", got)
	}
	// Approving twice does nothing, and discarding is removal.
	if n, _ := s.Approve("acme", "lead", []string{a.ID}); n != 0 {
		t.Fatal("a memory was approved twice")
	}
	if err := s.Remove("acme", "lead", b.ID); err != nil {
		t.Fatal(err)
	}
	if len(pendingOf(t, s, "acme")) != 0 {
		t.Fatal("a discarded proposal is still pending")
	}
}

func TestPendingIsBounded(t *testing.T) {
	s := NewStore()
	for i := range MaxPending + 5 {
		if _, err := s.Add("acme", "lead", fmt.Sprintf("proposal %d", i), Consolidated, Pending, "run", now); err != nil {
			t.Fatal(err)
		}
	}
	got := pendingOf(t, s, "acme")
	if len(got) != MaxPending || got[0].Note.Text != "proposal 5" {
		t.Fatalf("%d pending, oldest %q", len(got), got[0].Note.Text)
	}
}

// The Humagen SDK's memory policy refuses personal data, for people and agents alike.
func TestPersonalDataIsRefused(t *testing.T) {
	s := NewStore()
	for _, text := range []string{
		"Ada can be reached at ada@example.com.",
		"Her card is 4111 1111 1111 1111.",
	} {
		if _, err := s.Add("acme", "lead", text, Consolidated, Pending, "run", now); !errors.Is(err, ErrSensitive) {
			t.Errorf("%q: got %v, want ErrSensitive", text, err)
		}
	}
	if len(listOf(t, s, "acme", "lead")) != 0 {
		t.Fatal("a refused note was stored")
	}
}

// No agent's name is a project's memory owner, the workspace's included, so
// an agent named workspace keeps its own notes and never reaches the
// workspace's.
func TestNoAgentNameIsAProjectsOwner(t *testing.T) {
	for _, project := range []string{"", "News", "workspace"} {
		owner := ProjectOwner(project)
		if err := wire.Addressable(owner); err == nil {
			t.Errorf("the owner %q of project %q is a name an agent can take", owner, project)
		}
		if got, ok := OwnerProject(owner); !ok || got != project {
			t.Errorf("OwnerProject(%q) = %q, %v, want %q", owner, got, ok, project)
		}
	}
	for _, agent := range []string{"workspace", "project", "lead"} {
		if project, ok := OwnerProject(agent); ok {
			t.Errorf("the agent %q is taken for the project %q", agent, project)
		}
	}
	s := NewStore()
	if _, err := s.Add("acme", "workspace", "The agent's own.", Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("acme", ProjectOwner(""), "Everyone's.", Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if got := promptOf(t, s, "acme", "workspace"); strings.Contains(got, "Everyone's.") || !strings.Contains(got, "The agent's own.") {
		t.Fatalf("the agent named workspace is sent %q", got)
	}
	if got := listOf(t, s, "acme", ProjectOwner("")); len(got) != 1 || got[0].Text != "Everyone's." {
		t.Fatalf("the workspace's notes are %+v", got)
	}
}

func TestExpiredAndPersonalMemoryDoesNotEnterPrompt(t *testing.T) {
	s := NewStore()
	now := time.Now()
	n, err := s.AddDetailed("acme", PersonalOwner("ada"), "Prefer brief answers", Person, Approved, "ada", now, Details{Kind: Preference, ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if got := promptAtOf(t, s, "acme", PersonalOwner("ada"), "Notes", now.Add(2*time.Hour)); got != "" {
		t.Fatalf("expired note sent: %q", got)
	}
	if n.Kind != Preference || n.ExpiresAt.IsZero() {
		t.Fatalf("metadata lost: %+v", n)
	}
	if person, ok := OwnerPerson(PersonalOwner("ada")); !ok || person != "ada" {
		t.Fatal("personal namespace lost")
	}
}

func TestRenderedMemoryUseSurvivesReplayWithoutCountingPreview(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		blobs := blob.NewMemory()
		s, err := openOn(st, blobs)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		_, err = s.AddDetailed("acme", "lead", "Launch in October", Person, Approved, "ada", now, Details{Kind: Decision, ExpiresAt: now.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		preview := promptAtOf(t, s, "acme", "lead", "Notes", now)
		if listOf(t, s, "acme", "lead")[0].Uses != 0 {
			t.Fatal("preview counted as use")
		}
		if err := s.UsedRendered("acme", "lead", preview, now); err != nil {
			t.Fatal(err)
		}
		if err := s.UsedRendered("acme", "lead", preview, now.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		s, err = openOn(st, blobs)
		if err != nil {
			t.Fatal(err)
		}
		got := listOf(t, s, "acme", "lead")[0]
		if got.Uses != 1 || got.Kind != Decision || got.LastUsedAt.IsZero() {
			t.Fatalf("use/provenance lost: %+v", got)
		}
		if promptAtOf(t, s, "acme", "lead", "Notes", now.Add(2*time.Hour)) != "" {
			t.Fatal("expired memory replayed into context")
		}
	})
}

func TestCorrectionRetainsProvenanceReviewAndExpiryAcrossReplay(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		blobs := blob.NewMemory()
		s, err := openOn(st, blobs)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		note, err := s.AddDetailed("acme", ProjectOwner("Field"), "Ship on Tuesday", Artifact, Pending, "humagen://artifacts/a?version=2", at, Details{Kind: Decision, ExpiresAt: at.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		edited, err := s.Edit("acme", ProjectOwner("Field"), note.ID, "Ship on Wednesday", "ada", at.Add(time.Minute), nil)
		if err != nil || edited.Source != Artifact || edited.By != note.By || edited.Status != Pending || !edited.ExpiresAt.Equal(note.ExpiresAt) {
			t.Fatalf("correction lost provenance/review: %+v %v", edited, err)
		}
		s, err = openOn(st, blobs)
		if err != nil {
			t.Fatal(err)
		}
		held := listOf(t, s, "acme", ProjectOwner("Field"))[0]
		if held.Text != "Ship on Wednesday" || held.EditedBy != "ada" || held.Status != Pending {
			t.Fatalf("correction not replayed: %+v", held)
		}
	})
}

// A conversation's notes are a tree of their own: no agent's name is their
// owner, another conversation holds none of them, and their proposals are
// decided in the conversation, not with the workspace's.
func TestAConversationsNotesAreItsOwn(t *testing.T) {
	owner := ConversationOwner("s_1")
	if err := wire.Addressable(owner); err == nil {
		t.Fatalf("the owner %q is a name an agent can take", owner)
	}
	if got, ok := OwnerConversation(owner); !ok || got != "s_1" {
		t.Fatalf("OwnerConversation(%q) = %q, %v", owner, got, ok)
	}
	if _, ok := OwnerConversation("lead"); ok {
		t.Fatal("an agent's name is a conversation")
	}
	tree, err := TreeOf(owner)
	if err != nil || tree.Thread != "s_1" {
		t.Fatalf("TreeOf = %+v, %v", tree, err)
	}
	if back, ok := OwnerOf(tree); !ok || back != owner {
		t.Fatalf("OwnerOf = %q, %v", back, ok)
	}
	if _, err := TreeOf(ConversationOwner("")); err == nil {
		t.Fatal("a conversation with no id is an owner")
	}
	s := NewStore()
	if _, err := s.Add("acme", owner, "We chose the blue design.", Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("acme", owner, "Ship it on Friday.", Consolidated, Pending, "run-1", now); err != nil {
		t.Fatal(err)
	}
	if got := promptOf(t, s, "acme", ConversationOwner("s_2")); got != "" {
		t.Fatalf("another conversation is sent %q", got)
	}
	if got := promptOf(t, s, "acme", owner); !strings.Contains(got, "blue design") || strings.Contains(got, "Friday") {
		t.Fatalf("the conversation is sent %q", got)
	}
	for _, p := range pendingOf(t, s, "acme") {
		if _, ok := OwnerConversation(p.Agent); ok {
			t.Fatalf("a conversation's proposal is among the workspace's: %+v", p)
		}
	}
}

// What a turn is sent of one owner's notes is bounded however many are kept:
// the newest that fit MaxPrompt, in their order, and a line that counts the
// rest, so the agent knows something was left out.
func TestAPromptIsBoundedAndKeepsTheNewest(t *testing.T) {
	s := NewStore()
	line := strings.Repeat("x", MaxChars-20)
	n := MaxPrompt/MaxChars + 5
	if n > MaxNotes {
		t.Fatalf("MaxNotes %d of MaxChars %d never pass MaxPrompt %d", MaxNotes, MaxChars, MaxPrompt)
	}
	for i := range n {
		if _, err := s.Add("acme", "lead", fmt.Sprintf("%03d %s", i, line), Person, Approved, "ada", now); err != nil {
			t.Fatal(err)
		}
	}
	got := promptOf(t, s, "acme", "lead")
	if len(got) > MaxPrompt+200 {
		t.Fatalf("the prompt is %d characters, past %d", len(got), MaxPrompt)
	}
	if !strings.Contains(got, fmt.Sprintf("%03d ", n-1)) || strings.Contains(got, "000 ") {
		t.Fatalf("the newest note is not kept first: %q", got[:200])
	}
	if !strings.Contains(got, "more earlier notes not sent)") {
		t.Fatalf("what was left out is not counted: %q", got[len(got)-80:])
	}
	if strings.Index(got, fmt.Sprintf("%03d ", n-2)) > strings.Index(got, fmt.Sprintf("%03d ", n-1)) {
		t.Fatal("the notes sent are not in their order")
	}
}

// A note as long as MaxChars is kept, and one past it is refused.
func TestANoteHoldsMaxChars(t *testing.T) {
	s := NewStore()
	if _, err := s.Add("acme", "lead", strings.Repeat("y", MaxChars), Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("acme", "lead", strings.Repeat("z", MaxChars+1), Person, Approved, "ada", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a note past MaxChars: %v", err)
	}
}

// A note's length is counted in characters, not bytes.
func TestANotesLengthIsCountedInCharacters(t *testing.T) {
	s := NewStore()
	if _, err := s.Add("acme", "lead", strings.Repeat("é", MaxChars), Person, Approved, "ada", now); err != nil {
		t.Fatalf("a note of %d two-byte characters: %v", MaxChars, err)
	}
}

// Forget drops a conversation's notes and takes its tree out of the
// tenant's listing.
func TestForgetTakesATreeOutOfTheListing(t *testing.T) {
	s := NewStore()
	owner := ConversationOwner("s_gone")
	if _, err := s.Add("acme", owner, "Kept here.", Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("acme", owner, "Proposed here.", Consolidated, Pending, "run", now); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("acme", owner); err != nil {
		t.Fatal(err)
	}
	if got := listOf(t, s, "acme", owner); len(got) != 0 {
		t.Fatalf("a forgotten conversation holds %+v", got)
	}
	trees, _, err := s.drive.Trees(t.Context(), "acme", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range trees {
		if o, _ := OwnerOf(tr); o == owner {
			t.Fatal("a forgotten conversation's tree is still listed")
		}
	}
}

// An agent's notes in a project are an owner of their own: the agent's own
// name is still its workspace-wide notes, and the two never meet.
func TestAnAgentsNotesInAProjectAreTheirOwn(t *testing.T) {
	if got := AgentOwnerIn("", "lead"); got != "lead" {
		t.Fatalf("the workspace-wide owner is %q", got)
	}
	owner := AgentOwnerIn("Field", "lead")
	if err := wire.Addressable(owner); err == nil {
		t.Fatalf("the owner %q is a name an agent can take", owner)
	}
	for in, want := range map[string][2]string{owner: {"Field", "lead"}, "lead": {"", "lead"}, AgentOwnerIn("Big Team", "a-b"): {"Big Team", "a-b"}} {
		project, agent, ok := OwnerAgent(in)
		if !ok || project != want[0] || agent != want[1] {
			t.Errorf("OwnerAgent(%q) = %q, %q, %v", in, project, agent, ok)
		}
	}
	for _, other := range []string{ProjectOwner("Field"), PersonalOwner("ada"), ConversationOwner("s_1"), "agent:Field", "agent:/lead", "agent:Field/"} {
		if _, _, ok := OwnerAgent(other); ok {
			t.Errorf("%q reads as an agent's", other)
		}
	}
	tree, err := TreeOf(owner)
	if err != nil || tree.Project != "Field" || tree.Agent != "lead" {
		t.Fatalf("TreeOf = %+v, %v", tree, err)
	}
	if back, ok := OwnerOf(tree); !ok || back != owner {
		t.Fatalf("OwnerOf = %q, %v", back, ok)
	}
	s := NewStore()
	if _, err := s.Add("acme", owner, "Field calls invoices bills.", Person, Approved, "ada", now); err != nil {
		t.Fatal(err)
	}
	if got := promptOf(t, s, "acme", "lead"); got != "" {
		t.Fatalf("the workspace-wide notes hold the project's: %q", got)
	}
	if got := promptOf(t, s, "acme", owner); !strings.Contains(got, "bills") {
		t.Fatalf("the project's notes: %q", got)
	}
}
