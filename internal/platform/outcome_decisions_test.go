package platform

import (
	"slices"
	"strings"
	"testing"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/runtime"
)

// record_outcome declares decisions as what its description says they are,
// an array of strings, so a model that sends one is not refused before the
// tool runs.
func TestRecordOutcomeDeclaresDecisionsAsAnArrayOfStrings(t *testing.T) {
	def := registryPlatform(t).fileTool(ToolOutcome, runtime.Request{}, nil).Definition()
	got := def.Parameters.Properties["decisions"]
	if got.Type != saigetypes.SchemaArray || got.Items == nil || got.Items.Type != saigetypes.SchemaString {
		t.Fatalf("decisions is declared as %+v, want an array of strings", got)
	}
	if !strings.Contains(def.Description, "decisions is an array of strings") || strings.Contains(def.Description+got.Description, "JSON array") {
		t.Errorf("the description and the schema disagree: %q, %q", def.Description, got.Description)
	}
	args := map[string]any{"kind": "update", "summary": "Done.", "decisions": []any{"Keep the Tuesday launch"}}
	if err := saigetypes.ValidateToolArgs(def.Parameters, args); err != nil {
		t.Errorf("an array of decisions is refused: %v", err)
	}
}

// Decisions are read from an array, and from a string holding that array as
// JSON, which is the form the tool took before. The bounds are the same for
// both.
func TestOutcomeDecisionsReadsAnArrayOrAStringHoldingOne(t *testing.T) {
	many := make([]any, 21)
	for i := range many {
		many[i] = "d"
	}
	for _, c := range []struct {
		name string
		in   any
		want []string
		bad  bool
	}{
		{name: "absent"},
		{name: "empty string", in: ""},
		{name: "array", in: []any{"Keep the Tuesday launch", "Ship the deck"}, want: []string{"Keep the Tuesday launch", "Ship the deck"}},
		{name: "strings", in: []string{"Keep the Tuesday launch"}, want: []string{"Keep the Tuesday launch"}},
		{name: "string holding an array", in: `["Keep the Tuesday launch","Ship the deck"]`, want: []string{"Keep the Tuesday launch", "Ship the deck"}},
		{name: "empty array", in: []any{}},
		{name: "an item that is not a string", in: []any{"a", 3.0}, bad: true},
		{name: "too many in an array", in: many, bad: true},
		{name: "a string that is not an array", in: "Keep the Tuesday launch", bad: true},
		{name: "a string holding an array of numbers", in: "[1,2]", bad: true},
		{name: "a string past the size limit", in: `["` + strings.Repeat("x", 22000) + `"]`, bad: true},
		{name: "an object", in: map[string]any{"a": "b"}, bad: true},
	} {
		got, err := outcomeDecisions(c.in)
		if (err != nil) != c.bad || !slices.Equal(got, c.want) {
			t.Errorf("%s: outcomeDecisions = %q, %v", c.name, got, err)
		}
	}
}
