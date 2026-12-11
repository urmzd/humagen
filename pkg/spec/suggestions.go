package spec

import (
	"fmt"
	"slices"
	"strings"
)

// Suggestions is workspace.suggestions: whether workspace maintenance tells
// the people who can act what could be better, and which kinds it leaves
// out (RFC 0019). A suggestion is a Low alert that costs no model call and
// reaches only the people it is for. Left out, the console decides, and a
// new workspace has every kind on.
type Suggestions struct {
	// Enabled turns every kind on or off. Left out, on.
	Enabled *bool `json:"enabled,omitempty"`
	// Off names the kinds that are not raised, such as agent.flagged. A
	// kind that does not exist is an error.
	Off []string `json:"off,omitempty"`
}

// SuggestionFlagged is the suggestion about an agent whose answers were
// rated down with a reason, or failed their online checks.
const SuggestionFlagged = "agent.flagged"

// SuggestionUnused is the suggestion about an agent the workspace made 30
// days ago or more that has not run in 30 days.
const SuggestionUnused = "agent.unused"

// SuggestionNoManager is the suggestion about an agent that ran 5 times in
// 30 days with no manager, in a workspace where 2 or more people may change
// agents.
const SuggestionNoManager = "agent.no_manager"

// SuggestionWeeklyUpdate is the suggestion about a project that had 5
// sessions from 2 people in 14 days and has no schedule: a weekly update
// would tell its people what moved.
const SuggestionWeeklyUpdate = "project.weekly_update"

// SuggestionSkillProposed is the suggestion about a project's skill an
// owner of the project proposed to the workspace, for the people who may
// approve it (RFC 0020).
const SuggestionSkillProposed = "skill.proposed"

// SuggestionKinds are the kinds of suggestion, by the names
// workspace.suggestions.off takes.
func SuggestionKinds() []string {
	return []string{SuggestionFlagged, SuggestionUnused, SuggestionNoManager, SuggestionWeeklyUpdate, SuggestionSkillProposed}
}

// On reports whether suggestions are on: they are unless enabled is false.
func (s Suggestions) On() bool { return s.Enabled == nil || *s.Enabled }

// CheckSuggestionKinds refuses a list of kinds that names one there is not,
// or names one twice.
func CheckSuggestionKinds(off []string) error {
	seen := map[string]bool{}
	for _, kind := range off {
		switch {
		case !slices.Contains(SuggestionKinds(), kind):
			return fmt.Errorf("off: %q is not a kind of suggestion; the kinds are %s", kind, strings.Join(SuggestionKinds(), ", "))
		case seen[kind]:
			return fmt.Errorf("off: %q is named twice", kind)
		}
		seen[kind] = true
	}
	return nil
}
