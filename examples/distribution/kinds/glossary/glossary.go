// Package glossary is a registered kind for the tools slot. It gives agents
// one read-only tool, glossary_lookup, over terms the spec file lists:
//
//	tools:
//	  - name: glossary
//	    kind: glossary
//	    glossary:
//	      terms: {SLA: The response time a customer contract promises.}
//
// It is a stand-in for a system of your own. Keep New; replace the tool with
// ones that call that system.
package glossary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
)

// Kind is the name a spec file selects these tools by.
const Kind = "glossary"

// ToolName is the tool an agent's spec lists to use the glossary.
const ToolName = "glossary_lookup"

// block is the kind's settings. An unknown field is an error, as it is for a
// built-in kind.
type block struct {
	// Terms maps a term to its meaning. At least one is required.
	Terms map[string]string `json:"terms"`
}

// New builds the tools from their block in the spec file. Its signature is
// humagen.Factory's, and what it returns is a runtime.Catalog: a function
// called for each turn, which may choose tools by the turn's tenant.
func New(_ context.Context, raw json.RawMessage) (any, error) {
	var b block
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("glossary: %w", err)
	}
	if len(b.Terms) == 0 {
		return nil, fmt.Errorf("glossary: terms is empty, want at least one term")
	}
	terms := make(map[string]string, len(b.Terms))
	for term, meaning := range b.Terms {
		terms[strings.ToLower(strings.TrimSpace(term))] = meaning
	}
	tools := native.StaticTools(lookup{terms: terms})
	return runtime.Catalog(func(runtime.Request, func(event.Action) error) (native.Tools, error) {
		return tools, nil
	}), nil
}

// lookup is the one tool. It reads and changes nothing.
type lookup struct{ terms map[string]string }

func (lookup) Definition() sdktypes.ToolDef {
	return sdktypes.ToolDef{
		Name:        ToolName,
		Description: "Look up what a company term means.",
		Capability:  sdktypes.ToolCapabilityRead,
		Parameters: sdktypes.ParameterSchema{
			Type:     "object",
			Required: []string{"term"},
			Properties: map[string]sdktypes.PropertyDef{
				"term": {Type: "string", Description: "The term to look up, such as SLA."},
			},
		},
	}
}

func (l lookup) Execute(_ context.Context, args map[string]any) (string, error) {
	term, _ := args["term"].(string)
	if meaning, ok := l.terms[strings.ToLower(strings.TrimSpace(term))]; ok {
		return meaning, nil
	}
	known := make([]string, 0, len(l.terms))
	for t := range l.terms {
		known = append(known, t)
	}
	sort.Strings(known)
	return fmt.Sprintf("%q is not in the glossary. Known terms: %s.", term, strings.Join(known, ", ")), nil
}
