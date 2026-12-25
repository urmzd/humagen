package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
)

// toolNamesIn is each registered tool name written in prompt. Only names
// with an underscore count: a name such as agent or shell is also a word.
func toolNamesIn(prompt string, names []string) []string {
	var out []string
	for _, name := range names {
		if strings.Contains(name, "_") && regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(prompt) {
			out = append(out, name)
		}
	}
	return out
}

// A prompt that names a tool the agent lacks sends the model after it, and
// the call fails as "tool not found". Every built-in agent's prompt, and
// every example agent's, names only tools the agent has, or the session
// tools every run is offered.
func TestAPromptNamesOnlyToolsItsAgentHas(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	registry, err := p.SystemTools()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range registry {
		names = append(names, tool.Name)
	}
	offered := append(slices.Clone(sessionReadTools), toolAskPerson)
	type agent struct {
		Name         string   `json:"name"`
		SystemPrompt string   `json:"system_prompt"`
		Tools        []string `json:"tools"`
	}
	var agents []agent
	for _, spec := range p.builtinSpecs() {
		agents = append(agents, agent{spec.Name, spec.SystemPrompt, spec.Tools})
	}
	examples, _ := filepath.Glob(filepath.Join("..", "..", "examples", "*", "*.json"))
	for _, path := range examples {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var a agent
		if json.Unmarshal(raw, &a) == nil && a.SystemPrompt != "" {
			a.Name = path
			agents = append(agents, a)
		}
	}
	if len(agents) < 8 {
		t.Fatalf("read %d agents", len(agents))
	}
	checked := 0
	for _, a := range agents {
		for _, name := range toolNamesIn(a.SystemPrompt, names) {
			checked++
			if !slices.Contains(a.Tools, name) && !slices.Contains(offered, name) {
				t.Errorf("%s's prompt names %s, a tool it does not have", a.Name, name)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no prompt names a tool: the check reads nothing")
	}
}

// file_read reads the conversation's working files, never a repository.
// An agent that has github_read_file is pointed to it for a repository's
// files; one without it is not told about a tool it lacks.
func TestFileReadSaysItReadsTheConversationsFiles(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	describe := func(tools ...string) string {
		req := runtime.Request{Tenant: "t", Definition: native.Revision{Spec: native.Spec{Name: "reviewer", Tools: tools}}}
		return p.fileTool(ToolFileRead, req, nil).(*sdktypes.ToolFunc).Def.Description
	}
	without := describe(ToolFileRead)
	if !strings.Contains(without, "not a repository") || strings.Contains(without, "github_read_file") {
		t.Fatalf("without the GitHub tool: %s", without)
	}
	if with := describe(ToolFileRead, "github_read_file"); !strings.Contains(with, "not a repository") || !strings.Contains(with, "use github_read_file") {
		t.Fatalf("with the GitHub tool: %s", with)
	}
}
