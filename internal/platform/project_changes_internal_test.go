package platform

import (
	"testing"

	"github.com/urmzd/humagen/pkg/projects"
)

// A model's project name is matched among the projects this reader may read
// only: a hidden project never makes a visible one ambiguous, and never says
// it exists. Two visible matches are refused, the same way every time.
func TestProjectNamedMatchesOnlyProjectsTheReaderMayRead(t *testing.T) {
	all := func(string) bool { return true }
	only := func(names ...string) func(string) bool {
		return func(n string) bool {
			for _, name := range names {
				if n == name {
					return true
				}
			}
			return false
		}
	}
	for _, c := range []struct {
		name     string
		projects []projects.Project
		open     func(string) bool
		asked    string
		want     string
	}{
		{"exact name", []projects.Project{{Name: "Field"}, {Name: "field"}}, all, "field", "field"},
		{"name ignoring case", []projects.Project{{Name: "Field"}}, all, "FIELD", "Field"},
		{"two names ignoring case", []projects.Project{{Name: "Field"}, {Name: "FIELD"}}, all, "field", "field"},
		{"a hidden name ignoring case", []projects.Project{{Name: "Field"}, {Name: "FIELD"}}, only("Field"), "field", "Field"},
		{"a hidden name only", []projects.Project{{Name: "Vault"}}, only(), "vault", "vault"},
		{"title", []projects.Project{{Name: "field", Title: "Field Ops"}}, all, "field ops", "field"},
		{"a title shared with a hidden project", []projects.Project{{Name: "field", Title: "Ops"}, {Name: "vault", Title: "Ops"}}, only("field"), "ops", "field"},
		{"a title shared by two visible projects", []projects.Project{{Name: "field", Title: "Ops"}, {Name: "vault", Title: "Ops"}}, all, "ops", "ops"},
		{"a hidden title only", []projects.Project{{Name: "vault", Title: "Ops"}}, only(), "ops", "ops"},
	} {
		// The same answer every time, whatever order the tree gives.
		for range 20 {
			if got := projectNamed(c.projects, c.open, c.asked); got != c.want {
				t.Fatalf("%s: %q named %q, want %q", c.name, c.asked, got, c.want)
			}
		}
	}
}
