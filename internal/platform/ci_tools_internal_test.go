package platform

import (
	"errors"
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

// Lines are counted by what changed, not by the span between two changes.
func TestChangedLinesCountsWhatChanged(t *testing.T) {
	long := strings.Repeat("same\n", 400)
	for name, c := range map[string]struct {
		before, after string
		want          int
	}{
		"both ends of a long file": {"a\n" + long + "b\n", "A\n" + long + "B\n", 4},
		"added":                    {"a\n", "a\nb\n", 1},
		"created":                  {"", "a\nb\n", 2},
		"unchanged":                {long, long, 0},
	} {
		if got := changedLines(c.before, c.after); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
