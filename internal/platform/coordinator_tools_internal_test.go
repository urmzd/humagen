package platform

import (
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
)

// offeredTo is the tools a turn of agent is offered when ada writes to it in
// a project: its definition's, what every turn for a person is given, and
// what the run's limits leave.
func offeredTo(t *testing.T, p *Platform, agent string) (runtime.Request, []string) {
	t.Helper()
	ctx := t.Context()
	if _, err := p.CreateProject(ctx, "acme", projects.Writer{By: "ada"}, ProjectInput{Name: "Field"}); err != nil {
		t.Fatal(err)
	}
	run, err := p.Converse(ctx, "acme", Turn{ID: "api-" + agent, Agent: agent, Text: "hi", Project: "Field", Actor: event.Actor{User: "ada"}})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := p.Catalog().Get(ctx, "acme", agent, 0)
	if err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{RunID: run.ID, Tenant: "acme", Definition: native.Revision{
		Spec:    native.Spec{Name: agent, Provider: rev.Spec.Provider, Model: rev.Spec.Model, Tools: rev.Spec.Tools},
		Version: wire.VersionOf(rev.Rev),
	}}
	got, err := p.resolveRevision(req)
	if err != nil {
		t.Fatal(err)
	}
	return req, got.Definition.Spec.Tools
}

// The coordinator of a new workspace can do every kind of work it is for,
// with nothing granted or set up first: schedules, background work, skills
// it loads and drafts, records, the web and the conversation's files.
func TestANewCoordinatorHasEveryWorkflow(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir(), PreinstallBuiltins: true, ShipBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(t.Context(), "acme"); err != nil {
		t.Fatal(err)
	}
	req, got := offeredTo(t, p, BuiltinEntry)
	for workflow, tools := range map[string][]string{
		"every coordinator's": CoordinatorTools(),
		"schedules":           ScheduleTools(),
		"background work":     BackgroundTools(),
		"skills":              {ToolLoadSkill, "draft_library_skill"},
		"records":             recordToolNames(),
		"agents":              BuilderTools(),
		"how work is going":   AnalystTools(),
		"the web":             WebTools(),
		"files":               {ToolFileList, ToolFileRead},
		"earlier work":        {ToolGetContext, ToolSearchConversations, ToolCorpusSearch, ToolSavedFileContext},
	} {
		for _, name := range tools {
			if !slices.Contains(got, name) {
				t.Errorf("%s: the coordinator is not offered %s", workflow, name)
			}
		}
	}
	// It changes no file itself: that is a specialist's work.
	for _, name := range []string{ToolFileWrite, ToolPublish, ToolShell} {
		if slices.Contains(got, name) {
			t.Errorf("the coordinator is offered %s", name)
		}
	}
	seen := map[string]bool{}
	for _, name := range got {
		if seen[name] {
			t.Errorf("%s is offered twice", name)
		}
		seen[name] = true
	}

	// Each shipped skill loads, and names no tool the coordinator lacks.
	var offers []string
	for _, o := range p.loadableOffers(req) {
		offers = append(offers, o.name)
	}
	for _, skill := range builtinSkills() {
		if !slices.Contains(offers, skill.Name) {
			t.Errorf("the coordinator may not load %s", skill.Name)
		}
		for _, name := range skill.Tools {
			if !slices.Contains(got, name) {
				t.Errorf("%s uses %s, which the coordinator does not have", skill.Name, name)
			}
		}
	}
}

// A workspace that makes its own coordinator from the template, and has none
// of the platform's agents, still has schedules, background work and the
// shipped skills.
func TestAWorkspacesOwnCoordinatorHasTheDefaultTools(t *testing.T) {
	ctx := t.Context()
	p, err := New(Config{Workspace: t.TempDir(), ShipBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	shipped := func() int {
		t.Helper()
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
		published, _, err := p.SkillLibrary.ListPublished("acme", library.Scope{Kind: "workspace"})
		if err != nil {
			t.Fatal(err)
		}
		return len(published)
	}
	if n := shipped(); n != 0 {
		t.Fatalf("a workspace with no agents has %d skills", n)
	}
	i := slices.IndexFunc(agentTemplates, func(tpl AgentTemplate) bool { return tpl.ID == "coordinator" })
	if i < 0 {
		t.Fatal("there is no coordinator template")
	}
	if _, err := p.Agents.Create(ctx, "acme", wire.AgentSpec{Name: "planner", Provider: "offline", Model: "offline", SystemPrompt: agentTemplates[i].Prompt, Tools: agentTemplates[i].Tools}, "ada"); err != nil {
		t.Fatal(err)
	}
	if n := shipped(); n != len(builtinSkills()) {
		t.Fatalf("a workspace with an agent of its own has %d skills, want %d", n, len(builtinSkills()))
	}
	_, got := offeredTo(t, p, "planner")
	for _, name := range slices.Concat(CoordinatorTools(), BackgroundTools(), []string{ToolLoadSkill, toolAskPerson}) {
		if !slices.Contains(got, name) {
			t.Errorf("the workspace's own coordinator is not offered %s", name)
		}
	}
}

// The skill that writes skills says to save one with the tool the
// coordinator has for it, and to leave it to the person without that tool.
func TestTheSkillCreatorSavesADraft(t *testing.T) {
	for _, want := range []string{"If you have `draft_library_skill`", "once the person agrees", "Save as Skill", "a draft until it is tested and published"} {
		if !strings.Contains(skillCreatorInstructions, want) {
			t.Errorf("skill-creator does not say %q", want)
		}
	}
	if strings.Contains(skillCreatorInstructions, "You cannot save a skill yourself") {
		t.Error("skill-creator still says that it cannot save a skill")
	}
}
