package main

import (
	"os"
	"strings"
	"testing"

	"github.com/urmzd/humagen/examples/distribution/kinds/embedder"
	"github.com/urmzd/humagen/examples/distribution/kinds/glossary"
)

// The spec selects each part by the name its package gives, and grants the
// agent the tool by the name the tool has. `make distribution` then checks
// the whole file with the built program.
func TestTheSpecNamesWhatThisProgramRegisters(t *testing.T) {
	b, err := os.ReadFile("humagen.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"kind: " + embedder.Kind,
		"kind: " + glossary.Kind,
		"tools: [" + glossary.ToolName + "]",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("humagen.yaml lacks %q", want)
		}
	}
}
