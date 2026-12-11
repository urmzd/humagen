package platform

import (
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/wire"
)

// AutomationRule describes the published agent revision a workspace accepts for an automation.
type AutomationRule struct {
	RequireInstructions bool     `json:"require_instructions,omitempty"`
	RequiredTools       []string `json:"required_tools,omitempty"`
}

// AutomationRules are optional so a settings client that omits them keeps the saved rules.
type AutomationRules struct {
	Title  AutomationRule `json:"title,omitzero"`
	Memory AutomationRule `json:"memory,omitzero"`
	Triage AutomationRule `json:"triage,omitzero"`
}

func (r AutomationRule) normalized() AutomationRule {
	var names []string
	for _, name := range r.RequiredTools {
		if n := strings.TrimSpace(name); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	r.RequiredTools = names
	return r
}

func (r AutomationRule) allows(spec wire.AgentSpec) bool {
	if r.RequireInstructions && strings.TrimSpace(spec.SystemPrompt) == "" {
		return false
	}
	for _, name := range r.RequiredTools {
		if !slices.Contains(spec.Tools, name) {
			return false
		}
	}
	return true
}

func (r *AutomationRules) forHook(hook string) AutomationRule {
	if r != nil {
		switch hook {
		case hookTitle:
			return r.Title
		case hookMemory, hookConversation, hookHistory, hookMemoryAsk:
			return r.Memory
		case hookTriage:
			return r.Triage
		}
	}
	return AutomationRule{}
}

func (r AutomationRule) validate(spec wire.AgentSpec, previous AutomationRule, previousAgent string) error {
	if spec.Name != previousAgent || r.RequireInstructions != previous.RequireInstructions || !slices.Equal(r.RequiredTools, previous.RequiredTools) {
		if !r.allows(spec) {
			return fmt.Errorf("%w: %q does not meet the automation requirements", ErrSettings, spec.Name)
		}
	}
	return nil
}
