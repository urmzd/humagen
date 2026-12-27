package spec

import (
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/projects"
)

// platformDoc is a Platform document with a workspace and agents, each
// indented under its key.
func platformDoc(workspace, agents string) string {
	doc := "api_version: humagen/v1\nkind: Platform\nmetadata: {name: default}\nspec:\n  workspace:\n" + workspace
	if agents != "" {
		doc += "  agents:\n" + agents
	}
	return doc
}

// platformAgentsYAML are two platform agents, and fileAgentsYAML those and
// one that lives in Globex.
const (
	platformAgentsYAML = `    - spec: {name: lead, provider: p, model: m, system_prompt: Lead.}
    - spec: {name: helper, provider: p, model: m, system_prompt: Help.}
`
	fileAgentsYAML = platformAgentsYAML + `    - project: Globex
      spec: {name: globex-helper, provider: p, model: m, system_prompt: Globex.}
`
)

// Rule 6: each of the agent lists' checks refuses the file, naming the
// document and the path of the list that breaks it.
func TestEachAgentCheckNamesItsPath(t *testing.T) {
	field := `      - {name: Field}
      - {name: Globex, parent: Field, kind: account}
`
	for name, tc := range map[string]struct{ workspace, agents, want string }{
		"the baseline": {"    baseline: lead\n", "", `workspace.baseline: baseline is now workspace.agents.default`},
		"an agent nobody declares": {
			"    agents: {enable: [ghost]}\n", platformAgentsYAML, `workspace.agents.enable: "ghost" is not an agent in this file or one of the platform's own`,
		},
		"star with others":       {"    agents: {enable: [\"*\", lead]}\n", platformAgentsYAML, `workspace.agents.enable: "*" stands alone`},
		"star in allow":          {"    agents: {allow: [\"*\"]}\n", platformAgentsYAML, `workspace.agents.allow: "*" is only for enable`},
		"auto enabled":           {"    agents: {enable: [auto]}\n", platformAgentsYAML, `workspace.agents.enable: auto is no agent`},
		"an empty allow list":    {"    agents: {allow: []}\n", platformAgentsYAML, `workspace.agents.allow: names at least one agent`},
		"a name not in its form": {"    agents: {enable: [Lead]}\n", platformAgentsYAML, `workspace.agents.enable: "Lead" is not an agent's name`},
		"a home not in the file": {
			"    projects:\n" + field, "    - project: Initech\n      spec: {name: x, provider: p, model: m, system_prompt: X.}\n",
			`agents[0].project: "Initech" is not a project in this file`,
		},
		"a home for the platform's own": {
			"    projects:\n" + field, "    - project: Field\n      spec: {name: approver, provider: p, model: m, system_prompt: X.}\n",
			`agents[0].project: approver is one of the platform's own agents`,
		},
		"a workspace default its allow list leaves out": {
			"    agents: {allow: [lead], default: helper}\n", platformAgentsYAML,
			`workspace.agents.default: helper is not available in the workspace: the allow list of the workspace leaves it out`,
		},
		"an agent named auto": {
			"", platformAgentsYAML + "    - spec: {name: auto, provider: p, model: m, system_prompt: X.}\n",
			`agents[2].spec.name: @auto is reserved: it is never an agent's name`,
		},
		"an agent named sme": {
			"", "    - spec: {name: sme, provider: p, model: m, system_prompt: X.}\n",
			`agents[0].spec.name: @sme is reserved`,
		},
	} {
		_, err := loadBody(t, platformDoc(tc.workspace, tc.agents))
		if want := `platform "default": ` + tc.want; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
	}
}

// The design's own example passes, and a default set where the console's
// lists may enable it is left to the start.
func TestAgentListsTheStoreTakesPass(t *testing.T) {
	workspace := `    agents: {enable: ["*"], default: "*"}
    projects:
      - {name: Field, agents: {enable: [helper], default: helper}}
      - {name: Globex, parent: Field, kind: account, agents: {allow: [globex-helper, writer], default: globex-helper}}
      - {name: Initech, parent: Field, agents: {default: analyst}}
`
	cfg, err := loadBody(t, platformDoc(workspace, fileAgentsYAML))
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.Platforms[0].Spec.Workspace
	if w.Agents.Default != OpenDefault || w.Projects[1].Agents.Allow[0] != "globex-helper" || cfg.Platforms[0].Spec.Agents[2].Project != "Globex" {
		t.Fatalf("loaded = %+v", w)
	}
	// The workspace's lists are the console's here, so a default on a
	// project may be enabled there.
	if _, err := loadBody(t, platformDoc("    projects:\n      - {name: Field, agents: {default: helper}}\n", platformAgentsYAML)); err != nil {
		t.Fatalf("a default the console may enable: %v", err)
	}
	// An agent read from a file is named only at start, so its name is
	// left to the start.
	if _, err := loadBody(t, platformDoc("    agents: {enable: [\"*\"], default: from-file}\n", "    - file: agents/x.json\n")); err != nil {
		t.Fatalf("a name only an agent file can hold: %v", err)
	}
}

// A file written while the platform had skill-runner still names it in its
// lists, and may now give an agent of its own the name.
func TestAFileThatNamesSkillRunnerStillLoads(t *testing.T) {
	if _, err := loadBody(t, platformDoc("    agents: {enable: [helper, skill-runner], default: helper}\n", platformAgentsYAML)); err != nil {
		t.Fatalf("a list that names skill-runner: %v", err)
	}
	own := "    - spec: {name: skill-runner, provider: local, model: m, system_prompt: Run it.}\n"
	if _, err := loadBody(t, platformDoc("    agents: {default: skill-runner}\n", own)); err != nil {
		t.Fatalf("an agent of the file's called skill-runner: %v", err)
	}
}

// The language's agent words and bounds are the project store's.
func TestTheLanguagesAgentWordsAreTheProjectStores(t *testing.T) {
	if OpenDefault != projects.OpenDefault || EveryAgent != projects.Everyone || maxAgentList != projects.MaxAgentList {
		t.Fatalf("spec %q %q %d, store %q %q %d", OpenDefault, EveryAgent, maxAgentList, projects.OpenDefault, projects.Everyone, projects.MaxAgentList)
	}
}

// The names the language keeps from agents are the ones the directory keeps
// from people.
func TestTheLanguagesReservedNamesAreTheDirectorys(t *testing.T) {
	if !slices.Equal(ReservedNames, people.Reserved) {
		t.Fatalf("the spec reserves %v, the directory %v", ReservedNames, people.Reserved)
	}
}
