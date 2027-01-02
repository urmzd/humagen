package platform

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
)

// A fix nobody asked for by hand is small, deletes nothing and leaves how CI
// runs alone.
func TestAnUnaskedFixIsSmall(t *testing.T) {
	change := func(lines int, files ...github.FileEdit) pullChange {
		return pullChange{changes: github.ChangeRequest{Files: files}, lines: lines}
	}
	file := github.FileEdit{Path: "a.go"}
	if err := ciFixAllowed(change(MaxCIFixLines, file, file, file, file, file)); err != nil {
		t.Fatalf("the largest small fix: %v", err)
	}
	for name, c := range map[string]pullChange{
		"too many files": change(1, file, file, file, file, file, file),
		"too many lines": change(MaxCIFixLines+1, file),
		"a deletion":     change(1, github.FileEdit{Path: "a_test.go", Delete: true}),
		"a workflow":     change(1, github.FileEdit{Path: ".github/workflows/ci.yml"}),
		"an action":      change(1, github.FileEdit{Path: ".GitHub/actions/x/action.yml"}),
	} {
		if err := ciFixAllowed(c); !errors.Is(err, operations.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Lines are counted by what changed, not by the span between two changes. A
// line that moved is removed and added, so a file whose lines were all moved
// is no small fix.
func TestChangedLinesCountsWhatChanged(t *testing.T) {
	long := strings.Repeat("same\n", 400)
	var steps []string
	for i := range 1000 {
		steps = append(steps, fmt.Sprintf("step_%d()\n", i))
	}
	inOrder := strings.Join(steps, "")
	lastFirst := steps[999] + strings.Join(steps[:999], "")
	slices.Reverse(steps)
	reversed := strings.Join(steps, "")
	for name, c := range map[string]struct {
		before, after string
		want          int
	}{
		"both ends of a long file": {"a\n" + long + "b\n", "A\n" + long + "B\n", 4},
		"added":                    {"a\n", "a\nb\n", 1},
		"created":                  {"", "a\nb\n", 2},
		"unchanged":                {long, long, 0},
		"emptied":                  {"a\nb\n", "", 2},
		"one line moved":           {inOrder, lastFirst, 2},
		"every line moved":         {inOrder, reversed, MaxCIFixLines + 1},
		"at the bound":             {"", strings.Repeat("new\n", MaxCIFixLines), MaxCIFixLines},
		"over the bound":           {"", strings.Repeat("new\n", MaxCIFixLines+50), MaxCIFixLines + 1},
	} {
		if got := changedLines(c.before, c.after); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
	err := ciFixAllowed(pullChange{changes: github.ChangeRequest{Files: []github.FileEdit{{Path: "a.go", Content: reversed}}}, lines: changedLines(inOrder, reversed)})
	if !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "1 files and more than 200 lines") {
		t.Errorf("a file whose lines were all moved: %v", err)
	}
}
