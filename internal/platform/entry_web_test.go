package platform

import (
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/wire"
)

// The entry agent answers a question about the public web itself: it holds
// web_search and web_fetch, cites what it read, and is told to keep private
// content out of a query or an address. The tools stay held for the person
// once a run has read their private context (leavesAlways).
func TestTheEntryAgentSearchesTheWebItself(t *testing.T) {
	spec := (&Platform{}).entrySpec(wire.AgentSpec{})
	for _, tool := range WebTools() {
		if !slices.Contains(spec.Tools, tool) {
			t.Fatalf("the entry agent lacks %s: %v", tool, spec.Tools)
		}
		if !slices.Contains(leavesAlways, tool) {
			t.Fatalf("%s is not held after private context", tool)
		}
	}
	for _, want := range []string{
		"cite each claim with the address you read",
		"Never put private conversation, file or plugin content in a search query or an address.",
		"call a researcher agent when the workspace has one",
	} {
		if !strings.Contains(spec.SystemPrompt, want) {
			t.Fatalf("the entry prompt does not say %q", want)
		}
	}
	if strings.Contains(spec.SystemPrompt, "delegate to a specialist with web access") {
		t.Fatal("the entry prompt still sends web questions away")
	}
}
