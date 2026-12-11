package platform

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/memory"
)

func TestAskNotesBudgetsApprovedNotesAndOpenProposalsTogether(t *testing.T) {
	var notes []memory.Note
	for i := 0; i < 30; i++ {
		notes = append(notes, memory.Note{ID: fmt.Sprintf("n%d", i), Status: memory.Approved, Kind: "fact", Text: strings.Repeat("界", memory.MaxChars)})
	}
	for i := 0; i < memory.MaxPending; i++ {
		notes = append(notes, memory.Note{Status: memory.Pending, Text: strings.Repeat("p", memory.MaxChars)})
	}
	prompt := askNotes(notes, time.Now())
	if n := utf8.RuneCountInString(prompt); n > memoryAskNotes {
		t.Fatalf("notes including separators and truncation notice occupy %d characters; maximum %d", n, memoryAskNotes)
	}
	if !strings.Contains(prompt, "[n29]") || strings.Contains(prompt, "[n0]") || !strings.Contains(prompt, "older notes not shown)") {
		t.Fatal("expected the newest approved note and a truncation notice")
	}
	if n := strings.Count(prompt, "(proposed, not kept yet)"); n != memory.MaxPending {
		t.Fatalf("got %d open proposals, want %d", n, memory.MaxPending)
	}
}
