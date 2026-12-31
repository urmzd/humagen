package platform_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	runsettings "github.com/urmzd/humagen/pkg/settings"
	"github.com/urmzd/humagen/pkg/state"
)

// loading is a platform whose agents are a cast, with the platform's own
// agents on the offline model and Built-in installed. loads sets each
// agent's skills.loadable; one it does not name may load any skill.
func loading(t *testing.T, c *cast, loads map[string][]string, cfg platform.Config) *platform.Platform {
	t.Helper()
	if c.says == nil {
		c.says = map[string][][]sdktypes.Delta{}
	}
	if c.shape == nil {
		c.shape = map[string]func(*wire.AgentSpec){}
	}
	for agent, names := range loads {
		c.shape[agent] = func(s *wire.AgentSpec) { s.Skills = &wire.Skills{Loadable: names} }
	}
	cfg.PreinstallBuiltins = true
	cfg.TestBuiltinProvider, cfg.TestBuiltinModel = "offline", "offline"
	p := stage(t, c, cfg)
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	t.Cleanup(func() {
		if t.Failed() {
			for _, r := range p.Runs.List(tenant, 20) {
				t.Logf("run %s %s %s err=%q answer=%q", r.ID, r.Agent, r.Status, r.Error, r.Answer)
			}
		}
	})
	return p
}

// publishSkill publishes a library skill in scope, as author, that says it
// uses tools when tools is not nil.
func publishSkill(t *testing.T, p *platform.Platform, author string, scope library.Scope, name, instructions string, tools []string) {
	t.Helper()
	publishDefinition(t, p, author, scope, library.Definition{Skill: projects.Skill{Name: name, Description: "Checks " + name, Instructions: instructions}, Tools: tools})
}

// publishFolder publishes a workspace skill read from a folder whose
// SKILL.md holds instructions, with a guide beside it.
func publishFolder(t *testing.T, p *platform.Platform, name, instructions, guide string) {
	t.Helper()
	publishDefinition(t, p, admin.Subject, library.Scope{Kind: "workspace"}, library.Definition{Skill: projects.Skill{Name: name}, Files: []library.File{
		{Path: "SKILL.md", Data: []byte("---\nname: " + name + "\ndescription: Checks " + name + "\n---\n" + instructions + "\n")},
		{Path: "references/guide.md", Data: []byte(guide)},
	}})
}

func publishDefinition(t *testing.T, p *platform.Platform, author string, scope library.Scope, d library.Definition) {
	t.Helper()
	draft, err := p.SkillLibrary.Draft(tenant, author, scope, d, 0, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SkillLibrary.Tested(tenant, scope, draft.Name, draft.Version, "trusted-fixture-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SkillLibrary.Publish(tenant, author, scope, draft.Name, draft.Version, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// loadingSkill is a model turn that loads skill with load_skill.
func loadingSkill(id, skill string) []sdktypes.Delta {
	return agenttest.ToolCallResponse(id, platform.ToolLoadSkill, map[string]any{"name": skill})
}

// pinnedNames is the names of the skills a run's tag was pinned with.
func pinnedNames(t *testing.T, r runs.Run) []string {
	t.Helper()
	raw := wire.Meta(r.Tag())[runs.MetaSkills]
	if raw == "" {
		return nil
	}
	var skills []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(raw), &skills); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range skills {
		out = append(out, s.Name)
	}
	return out
}

// carriedNames is the names among them its session went on with.
func carriedNames(t *testing.T, r runs.Run) []string {
	t.Helper()
	raw := wire.Meta(r.Tag())[runs.MetaSkills]
	if raw == "" {
		return nil
	}
	var skills []struct {
		Name    string `json:"name"`
		Carried bool   `json:"carried"`
	}
	if err := json.Unmarshal([]byte(raw), &skills); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range skills {
		if s.Carried {
			out = append(out, s.Name)
		}
	}
	return out
}

// lastSent is the latest request an agent's model was sent.
func lastSent(t *testing.T, c *cast, agent string) string {
	t.Helper()
	sent := c.requests(agent)
	if len(sent) == 0 {
		t.Fatalf("%s was asked nothing", agent)
	}
	return sent[len(sent)-1]
}

// askingAs is one turn of agent through the API, following after when set.
func askingAs(t *testing.T, p *platform.Platform, id, agent, text, after string) runs.Run {
	t.Helper()
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: id, Agent: agent, Text: text, After: after, NamesSkills: true, Actor: event.Actor{ID: admin.Subject, User: admin.Subject}})
	if err != nil {
		t.Fatal(err)
	}
	return await(t, p, first.ID, runs.Completed)
}

// An agent that sets nothing about skills is offered load_skill where a
// skill is published. It sees each skill's name and description, and no
// more of it until it loads one: the instructions are then the call's result
// in its own run. No other run starts, and the agent keeps every tool it
// had, whatever tools the skill lists.
func TestAnyAgentLoadsASkillIntoItsOwnTurn(t *testing.T) {
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-1", "secure-review"), say("Reviewed.")}},
		tools: map[string][]string{"lead": {platform.ToolFileRead, platform.ToolFileList}},
	}
	p := loading(t, c, nil, platform.Config{})
	workspace := library.Scope{Kind: "workspace"}
	publishSkill(t, p, admin.Subject, workspace, "secure-review", "FOLLOW THE SECURE REVIEW CHECKLIST", []string{platform.ToolFileRead})
	publishSkill(t, p, admin.Subject, workspace, "go-style", "THE GO STYLE", nil)
	lead := askingAs(t, p, "native", "lead", "Review the login change.", "")

	sent := c.requests("lead")
	if len(sent) != 2 || strings.Contains(sent[0], "FOLLOW THE SECURE REVIEW CHECKLIST") {
		t.Fatalf("the skill was sent before it was loaded: %s", sent)
	}
	if said := c.description("lead", platform.ToolLoadSkill); !strings.Contains(said, "secure-review: Checks secure-review") || !strings.Contains(said, "go-style: Checks go-style") || strings.Contains(said, "THE GO STYLE") {
		t.Fatalf("load_skill said %s", said)
	}
	if !strings.Contains(sent[1], "FOLLOW THE SECURE REVIEW CHECKLIST") || !strings.Contains(sent[1], "Your own instructions win over it") || strings.Contains(sent[1], "THE GO STYLE") {
		t.Fatalf("the load answered %s", sent[1])
	}
	turns := c.turns("lead")
	if !slices.Equal(turns[0].tools, turns[1].tools) || !slices.Contains(turns[1].tools, platform.ToolFileList) {
		t.Fatalf("loading a skill changed the tools from %v to %v", turns[0].tools, turns[1].tools)
	}
	if tree, err := p.Runs.Tree(tenant, lead.ID); err != nil || len(tree) != 1 {
		t.Fatalf("loading a skill started runs: %+v, %v", tree, err)
	}
	if got := pinnedNames(t, lead); len(got) != 0 {
		t.Fatalf("the run's own pins became %v", got)
	}
	rev, err := p.Catalog().Get(t.Context(), tenant, "lead", 0)
	if err != nil || slices.Contains(rev.Spec.Tools, platform.ToolLoadSkill) {
		t.Fatalf("the agent's own tools became %v, %v", rev.Spec.Tools, err)
	}
	// The load counts as a use of the skill, once for the run.
	if uses, err := p.SkillLibrary.Usage(tenant, library.ID(workspace, "secure-review"), time.Now()); err != nil || uses.Runs != 1 {
		t.Fatalf("the load counted %+v, %v", uses, err)
	}
}

// With no skill published where a run is, there is nothing to load and no
// tool to load it with, even for an agent whose spec names it.
func TestWithNoSkillToLoadThereIsNoTool(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {say("Done.")}}, tools: map[string][]string{"lead": {platform.ToolLoadSkill}}}
	p := loading(t, c, nil, platform.Config{})
	askingAs(t, p, "nothing", "lead", "Review it.", "")
	if offered := c.offered("lead"); slices.Contains(offered, platform.ToolLoadSkill) {
		t.Fatalf("offered %v with no skill to load", offered)
	}
}

// Loading a skill is a read, and is held as one: an action policy that
// forbids reads refuses it, one that asks waits for a person, a tool ceiling
// that leaves load_skill out takes it away, and one that names use_skill,
// the tool before it, still allows it.
func TestLoadingASkillIsHeldAsARead(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "go-style"), say("Refused."),
		loadingSkill("load-2", "go-style"), say("Allowed."),
		say("Ceiled."),
		loadingSkill("load-3", "go-style"), say("Allowed by its former name."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "THE GO STYLE", nil)
	lead := operations.Scope{Kind: "agent", Name: "lead"}
	policy, err := p.SetActionPolicy(admin, lead, map[operations.Category]operations.Level{operations.ReadContext: operations.Never}, 0)
	if err != nil {
		t.Fatal(err)
	}
	askingAs(t, p, "never", "lead", "Check it.", "")
	if sent := lastSent(t, c, "lead"); strings.Contains(sent, "THE GO STYLE") || !strings.Contains(sent, operations.ErrDenied.Error()) {
		t.Fatalf("a load the policy forbids answered %s", sent)
	}

	if policy, err = p.SetActionPolicy(admin, lead, map[operations.Category]operations.Level{operations.ReadContext: operations.Ask}, policy.Version); err != nil {
		t.Fatal(err)
	}
	held, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "ask", Agent: "lead", Text: "Check it.", Actor: event.Actor{ID: admin.Subject}})
	if err != nil {
		t.Fatal(err)
	}
	parked := await(t, p, held.ID, runs.Parked)
	if q := questionFor(t, p, parked.ID).Parts[0].Question; q.Tool == nil || q.Tool.Name != platform.ToolLoadSkill {
		t.Fatalf("the load parked on %+v", q)
	}
	if _, err := p.AnswerQuestion(t.Context(), mo, parked.ID, parked.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
		t.Fatal(err)
	}
	await(t, p, held.ID, runs.Completed)
	if sent := lastSent(t, c, "lead"); !strings.Contains(sent, "THE GO STYLE") {
		t.Fatalf("an approved load answered %s", sent)
	}

	if _, err := p.SetActionPolicy(admin, lead, map[operations.Category]operations.Level{}, policy.Version); err != nil {
		t.Fatal(err)
	}
	ceiling := func(tools ...string) {
		t.Helper()
		if err := p.SetRunSettings(tenant, runsettings.Layer{Ceilings: runsettings.Ceilings{Tools: tools}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	ceiling(platform.ToolFileRead)
	askingAs(t, p, "ceiled", "lead", "Check it.", "")
	if offered := c.offered("lead"); slices.Contains(offered, platform.ToolLoadSkill) {
		t.Fatalf("under a ceiling without load_skill the agent was offered %v", offered)
	}
	ceiling(platform.ToolFileRead, "use_skill")
	askingAs(t, p, "former", "lead", "Check it.", "")
	if sent := lastSent(t, c, "lead"); !strings.Contains(sent, "THE GO STYLE") {
		t.Fatalf("a ceiling that names use_skill refused the load: %s", sent)
	}
}

// A saved spec that names use_skill is read as naming load_skill: the agent
// is offered that one tool, once, and waits for a person where it had
// use_skill wait for one.
func TestASpecThatNamesUseSkillGetsLoadSkill(t *testing.T) {
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-1", "go-style"), say("Done.")}},
		tools: map[string][]string{"lead": {"use_skill", platform.ToolLoadSkill}},
		shape: map[string]func(*wire.AgentSpec){"lead": func(s *wire.AgentSpec) { s.Approvals = []string{"use_skill"} }},
	}
	p := loading(t, c, nil, platform.Config{})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "THE GO STYLE", nil)
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "former-name", Agent: "lead", Text: "Check it.", Actor: event.Actor{ID: admin.Subject}})
	if err != nil {
		t.Fatal(err)
	}
	parked := await(t, p, first.ID, runs.Parked)
	if q := questionFor(t, p, parked.ID).Parts[0].Question; q.Tool == nil || q.Tool.Name != platform.ToolLoadSkill {
		t.Fatalf("the load parked on %+v", q)
	}
	offered := c.offered("lead")
	if n := len(slices.DeleteFunc(slices.Clone(offered), func(n string) bool { return n != platform.ToolLoadSkill })); n != 1 || slices.Contains(offered, "use_skill") {
		t.Fatalf("offered %v", offered)
	}
}

// Only a skill the agent's spec allows loads: an empty list and "*" allow
// any skill of the run's project chain, a list only those it names. A skill
// the run's person cannot read, or that is someone's own, does not load.
func TestOnlyALoadableSkillThePersonMayReadLoads(t *testing.T) {
	refusals := func(id string) [][]sdktypes.Delta {
		return [][]sdktypes.Delta{
			// A run fails after two failed tool turns in a row, so the
			// refused loads are kept apart.
			loadingSkill(id+"-1", "bob-notes"), loadingSkill(id+"-2", "go-style"), loadingSkill(id+"-3", "elsewhere"), say("Done."),
		}
	}
	c := &cast{says: map[string][][]sdktypes.Delta{
		"named": {loadingSkill("named-1", "go-style"), say("Done.")},
		"any":   refusals("any"),
		"unset": refusals("unset"),
	}}
	p := loading(t, c, map[string][]string{"named": {"secure-review"}, "any": {wire.AnySkill}}, platform.Config{})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "GO STYLE", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "secure-review", "SECURE REVIEW", nil)
	publishSkill(t, p, "bob", library.Scope{Kind: "personal", Subject: "bob"}, "bob-notes", "BOB'S OWN NOTES", nil)
	if _, err := p.Projects.Create(tenant, projects.Project{Name: "Other", Members: []projects.Entry{{Who: admin.Subject, Role: projects.Owner}}}, platform.WriterOf(admin), time.Now()); err != nil {
		t.Fatal(err)
	}
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "project", Project: "Other"}, "elsewhere", "ANOTHER PROJECT'S SKILL", nil)

	askingAs(t, p, "load-named", "named", "Review it.", "")
	if sent := lastSent(t, c, "named"); strings.Contains(sent, "GO STYLE") || !strings.Contains(sent, "go-style") {
		t.Fatalf("an unlisted skill: %s", sent)
	}
	if said := c.description("named", platform.ToolLoadSkill); !strings.Contains(said, "secure-review") || strings.Contains(said, "go-style") {
		t.Fatalf("an agent that lists secure-review was told of %s", said)
	}
	for _, agent := range []string{"any", "unset"} {
		askingAs(t, p, "load-"+agent, agent, "Review it.", "")
		sent := lastSent(t, c, agent)
		if !strings.Contains(sent, "GO STYLE") {
			t.Fatalf("%s did not load a workspace skill: %s", agent, sent)
		}
		for _, canary := range []string{"BOB'S OWN NOTES", "ANOTHER PROJECT'S SKILL"} {
			if strings.Contains(sent, canary) {
				t.Fatalf("%s was told %q", agent, canary)
			}
		}
		if said := c.description(agent, platform.ToolLoadSkill); !strings.Contains(said, "go-style: Checks go-style") || strings.Contains(said, "bob-notes") || strings.Contains(said, "elsewhere") {
			t.Fatalf("%s was told of %s", agent, said)
		}
	}
}

// Naming a specialist in a private session does not give that specialist
// the person's own skills. Only the coordinator acts for the person.
func TestCoordinatedMentionKeepsPersonalSkillsOutOfTheChild(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{say("Done.")}, map[string][][]sdktypes.Delta{"mine": {say("Checked.")}})
	p := loading(t, c, map[string][]string{"mine": {wire.AnySkill}}, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "GO STYLE", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "personal", Subject: admin.Subject}, "ada-notes", "ADA'S OWN NOTES", nil)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "@mine Review it."})
	if err != nil {
		t.Fatal(err)
	}
	root := await(t, p, sessionRun(t, v).ID, runs.Completed)
	child := called(t, p, root.ID, "mine", runs.Completed)
	if root.Agent != platform.BuiltinEntry || child.Parent != root.ID {
		t.Fatalf("unexpected call tree: %s -> %s", root.Agent, child.Agent)
	}
	if said := c.description("mine", platform.ToolLoadSkill); !strings.Contains(said, "go-style") || strings.Contains(said, "ada-notes") {
		t.Fatalf("specialist was offered: %s", said)
	}
}

// A turn whose models run web search themselves keeps it, so it loads no
// person's own skill: a native search runs inside the model call, where
// nothing could hold it once her skill made the run private. The same turn
// on Humagen's own search loads her skill, and the chain's skills load in
// both.
func TestANativeSearchTurnLoadsNoPersonsOwnSkill(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{"mine": {say("Hello.")}}}
	p := loading(t, c, map[string][]string{"mine": {wire.AnySkill}}, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	// Exercise the person's own root run. A specialist called by the
	// coordinator acts for nobody and cannot load personal skills.
	setAgents(t, p, "~", platform.AgentsInput{Allow: []string{"mine"}, Default: "mine"})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "GO STYLE", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "personal", Subject: admin.Subject}, "ada-notes", "ADA'S OWN NOTES", nil)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "mine", Text: "Review it."})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, sessionRun(t, v).ID, runs.Completed)
	req := runtime.Request{Tenant: tenant, RunID: run.ID, Definition: native.Revision{Spec: native.Spec{Name: "mine", Provider: "offline", Model: "offline"}}}
	if got := p.LoadableSkillNames(req); !slices.Contains(got, "go-style") || !slices.Contains(got, "ada-notes") {
		t.Fatalf("on Humagen's own search the turn may load %v, want go-style and ada-notes", got)
	}
	req.Definition.Spec.Provider = platform.NativeProvider("offline")
	if got := p.LoadableSkillNames(req); !slices.Contains(got, "go-style") || slices.Contains(got, "ada-notes") {
		t.Fatalf("a native search turn may load %v, want go-style and not ada-notes", got)
	}
}

// A person's own published skill loads only in a run that acts for them in a
// conversation they alone read, under an agent that may load any skill, and
// the run is marked private before it is told the skill. The same
// conversation once shared, an agent that lists other skills, and a run
// another agent called, which acts for nobody, are neither offered it nor
// load it.
func TestAPersonsOwnSkillLoadsOnlyWhereTheyAloneRead(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{
		"mine": {
			say("Hello."),
			loadingSkill("mine-1", "ada-notes"), say("Done."),
			loadingSkill("mine-2", "ada-notes"), say("Done."),
		},
		"listed": {loadingSkill("listed-1", "ada-notes"), say("Done.")},
		"boss":   {tagging("deep", "Review it."), say("Done.")},
		"deep":   {loadingSkill("deep-1", "ada-notes"), say("Done.")},
	}, spawn: map[string][]string{"boss": {"deep"}}, continues: true}
	p := loading(t, c, map[string][]string{"listed": {"go-style"}}, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	// Exercise the person's own root run. A specialist called by the
	// coordinator acts for nobody and cannot load personal skills.
	setAgents(t, p, "~", platform.AgentsInput{Allow: []string{"mine", "listed", "boss", "deep"}, Default: "mine"})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "GO STYLE", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "personal", Subject: admin.Subject}, "ada-notes", "ADA'S OWN NOTES", nil)
	start := func(agent string) (platform.SessionView, runs.Run) {
		t.Helper()
		v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: agent, Text: "Review it."})
		if err != nil {
			t.Fatal(err)
		}
		return v, await(t, p, sessionRun(t, v).ID, runs.Completed)
	}

	// A conversation she shares. It is shared before any private context is
	// in it, so the load is refused, not held for her approval.
	v, _ := start("mine")
	share(t, p, v.ID)
	if _, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: "Review it."}); err != nil {
		t.Fatal(err)
	}
	shared := answers(t, p, v.ID, 2)[1]
	if strings.Contains(lastSent(t, c, "mine"), "ADA'S OWN NOTES") {
		t.Fatalf("a shared conversation loaded her skill: %s", lastSent(t, c, "mine"))
	}
	if said := c.description("mine", platform.ToolLoadSkill); strings.Contains(said, "ada-notes") {
		t.Fatalf("a shared conversation was offered her skill: %s", said)
	}
	if shared, _ = p.Runs.Get(tenant, shared.ID); shared.UsesPrivateContext() {
		t.Fatal("a refused load marked the run private")
	}

	// Her own private conversation: offered, loaded, and marked private. Her
	// next message there goes on with it, until she shares it.
	v, run := start("mine")
	if said := c.description("mine", platform.ToolLoadSkill); !strings.Contains(said, "ada-notes: Checks ada-notes") {
		t.Fatalf("her own run was not offered her skill: %s", said)
	}
	if !strings.Contains(lastSent(t, c, "mine"), "ADA'S OWN NOTES") {
		t.Fatalf("her own run did not load it: %s", lastSent(t, c, "mine"))
	}
	if run, _ = p.Runs.Get(tenant, run.ID); !run.UsesPrivateContext() || !p.RunRequiresReviewedSummary(t.Context(), run, projects.Root) {
		t.Fatal("the run that loaded a personal skill is not marked private")
	}
	if _, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: "And the tests?"}); err != nil {
		t.Fatal(err)
	}
	next := answers(t, p, v.ID, 2)[1]
	if got := carriedNames(t, next); !slices.Equal(got, []string{"ada-notes"}) || !p.ContextFlags.Has(tenant, next.ID) {
		t.Fatalf("her next message went on with %v", got)
	}

	// An agent whose list names other skills does not load it.
	start("listed")
	if strings.Contains(lastSent(t, c, "listed"), "ADA'S OWN NOTES") {
		t.Fatalf("an agent that lists go-style loaded her skill: %s", lastSent(t, c, "listed"))
	}

	// A run another agent called acts for nobody, even in her conversation.
	_, run = start("boss")
	called(t, p, run.ID, "deep", runs.Completed)
	if strings.Contains(lastSent(t, c, "deep"), "ADA'S OWN NOTES") {
		t.Fatalf("a called run loaded her skill: %s", lastSent(t, c, "deep"))
	}
	if said := c.description("deep", platform.ToolLoadSkill); strings.Contains(said, "ada-notes") {
		t.Fatalf("a called run was offered her skill: %s", said)
	}
}

// A person's own skill never stands in for one of the run's project chain
// with the same name: a listed name, and any, load the reviewed one.
func TestAPersonsOwnSkillCannotShadowAWorkspaceSkill(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{
		"listed": {loadingSkill("listed-1", "go-style"), say("Done.")},
		"any":    {loadingSkill("any-1", "go-style"), say("Done.")},
	}}
	p := loading(t, c, map[string][]string{"listed": {"go-style"}}, platform.Config{})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "THE REVIEWED GO STYLE", nil)
	publishSkill(t, p, "bob", library.Scope{Kind: "personal", Subject: "bob"}, "go-style", "BOB'S SHADOW", nil)
	bob := event.Actor{ID: "bob", User: "bob", Display: "Bob"}
	for _, agent := range []string{"listed", "any"} {
		first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "shadow-" + agent, Agent: agent, Text: "Review it.", Actor: bob})
		if err != nil {
			t.Fatal(err)
		}
		run := await(t, p, first.ID, runs.Completed)
		if told := lastSent(t, c, agent); !strings.Contains(told, "THE REVIEWED GO STYLE") || strings.Contains(told, "BOB'S SHADOW") {
			t.Fatalf("%s loaded Bob's shadow of go-style: %s", agent, told)
		}
		if run.UsesPrivateContext() {
			t.Fatalf("%s's load of the workspace skill was marked private", agent)
		}
	}
}

// A session goes on with the skills it was given. One the agent loaded and
// one the person named both lead its next turn, each told apart from what
// that message asks for; loading one again answers that it is there. A new
// session starts with none.
func TestASessionGoesOnWithItsSkills(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"), say("Step one."),
		loadingSkill("load-2", "secure-review"), say("Step two."),
		say("Step three."),
		say("Fresh."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	workspace := library.Scope{Kind: "workspace"}
	publishSkill(t, p, admin.Subject, workspace, "secure-review", "FOLLOW THE SECURE REVIEW CHECKLIST", nil)
	publishSkill(t, p, admin.Subject, workspace, "go-style", "THE GO STYLE", nil)

	first := askingAs(t, p, "goes-on-1", "lead", "$go-style Review the login change.", "")
	if got := carriedNames(t, first); len(got) != 0 || !slices.Equal(pinnedNames(t, first), []string{"go-style"}) {
		t.Fatalf("the first turn was given %v, and carried %v", pinnedNames(t, first), got)
	}
	second := askingAs(t, p, "goes-on-2", "lead", "Go on.", first.ID)
	if got := carriedNames(t, second); !slices.Equal(got, []string{"go-style", "secure-review"}) {
		t.Fatalf("the second turn went on with %v", got)
	}
	sent := lastSent(t, c, "lead")
	for _, want := range []string{"You were given these skills earlier in this conversation", "FOLLOW THE SECURE REVIEW CHECKLIST", "THE GO STYLE", "You already have the skill secure-review in this turn"} {
		if !strings.Contains(sent, want) {
			t.Fatalf("the second turn was not told %q: %s", want, sent)
		}
	}
	if strings.Contains(sent, "The person asked you to use these skills for this turn") || strings.Count(sent, "FOLLOW THE SECURE REVIEW CHECKLIST") != 1 {
		t.Fatalf("the second turn was told of what it carries wrongly: %s", sent)
	}
	// Named again, it is asked for now, and the other is still carried.
	third := askingAs(t, p, "goes-on-3", "lead", "$secure-review Go on.", second.ID)
	if got := carriedNames(t, third); !slices.Equal(got, []string{"go-style"}) || !slices.Equal(pinnedNames(t, third), []string{"secure-review", "go-style"}) {
		t.Fatalf("the third turn was given %v, and carried %v", pinnedNames(t, third), got)
	}
	// What a session went on with was counted when it was given.
	if uses, err := p.SkillLibrary.Usage(tenant, library.ID(workspace, "go-style"), time.Now()); err != nil || uses.Runs != 1 {
		t.Fatalf("a carried skill counted %+v, %v", uses, err)
	}
	if fresh := askingAs(t, p, "fresh", "lead", "Review the logout change.", ""); len(pinnedNames(t, fresh)) != 0 {
		t.Fatalf("a new session was given %v", pinnedNames(t, fresh))
	}
}

// What a session goes on with is resolved for each turn as it is then: the
// latest published revision, and, for a skill the agent loaded itself, only
// while its spec still allows it. One a person named is theirs to ask for,
// as it was when they named it.
func TestACarriedSkillIsResolvedAsItIsNow(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"), say("Step one."), say("Step two."), say("Step three."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	workspace := library.Scope{Kind: "workspace"}
	publishSkill(t, p, admin.Subject, workspace, "secure-review", "THE FIRST CHECKLIST", nil)
	publishSkill(t, p, admin.Subject, workspace, "go-style", "THE GO STYLE", nil)
	first := askingAs(t, p, "now-1", "lead", "$go-style Review it.", "")
	draft, err := p.SkillLibrary.Draft(tenant, admin.Subject, workspace, library.Definition{Skill: projects.Skill{Name: "secure-review", Description: "Checks secure-review", Instructions: "THE SECOND CHECKLIST"}}, 1, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	second := askingAs(t, p, "now-2", "lead", "Go on.", first.ID)
	if sent := lastSent(t, c, "lead"); !strings.Contains(sent, "THE FIRST CHECKLIST") || strings.Contains(sent, "THE SECOND CHECKLIST") {
		t.Fatalf("a draft reached the session: %s", sent)
	}
	if err := p.SkillLibrary.Tested(tenant, workspace, draft.Name, draft.Version, "trusted-fixture-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SkillLibrary.Publish(tenant, admin.Subject, workspace, draft.Name, draft.Version, time.Now()); err != nil {
		t.Fatal(err)
	}
	third := askingAs(t, p, "now-3", "lead", "Go on.", second.ID)
	if sent := lastSent(t, c, "lead"); !strings.Contains(sent, "THE SECOND CHECKLIST") || strings.Contains(sent, "THE FIRST CHECKLIST") {
		t.Fatalf("the session went on with an old revision: %s", sent)
	}
	rev, err := p.Catalog().Get(t.Context(), tenant, "lead", 0)
	if err != nil {
		t.Fatal(err)
	}
	spec := rev.Spec
	spec.Skills = &wire.Skills{Loadable: []string{"other"}}
	if _, err := p.Agents.Revise(t.Context(), tenant, spec, rev.Rev, "test"); err != nil {
		t.Fatal(err)
	}
	fourth := askingAs(t, p, "now-4", "lead", "Go on.", third.ID)
	if got := carriedNames(t, fourth); !slices.Equal(got, []string{"go-style"}) {
		t.Fatalf("an agent that may no longer load it went on with %v", got)
	}
}

// What a session goes on with is kept in the state store: a process that
// starts later, or runs beside the one that loaded the skill, sends it too.
func TestASessionsSkillsOutliveTheProcess(t *testing.T) {
	shared := platform.Backends{State: state.NewMemory(), Agents: wire.NewMemoryAgents()}
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-1", "secure-review"), say("Step one.")}}}
	p := loading(t, c, nil, platform.Config{Backends: shared})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "secure-review", "FOLLOW THE SECURE REVIEW CHECKLIST", nil)
	first := askingAs(t, p, "outlives-1", "lead", "Review it.", "")

	// The agents are shared, so the later process makes only its own.
	after := &cast{says: map[string][][]sdktypes.Delta{"later": {say("Aside.")}}}
	next := stage(t, after, platform.Config{Backends: shared})
	after.says = map[string][][]sdktypes.Delta{"lead": {say("Step two.")}, "later": {say("Aside.")}}
	second := askingAs(t, next, "outlives-2", "lead", "Go on.", first.ID)
	if got := carriedNames(t, second); !slices.Equal(got, []string{"secure-review"}) || !strings.Contains(lastSent(t, after, "lead"), "FOLLOW THE SECURE REVIEW CHECKLIST") {
		t.Fatalf("in another process the session went on with %v", got)
	}
	// They are the agent's that was given them, not another's of the session.
	if run := askingAs(t, next, "outlives-3", "later", "Go on.", second.ID); len(pinnedNames(t, run)) != 0 {
		t.Fatalf("another agent of the session was given %v", pinnedNames(t, run))
	}
}

// A session keeps at most four skills for each agent, the newest, and none
// once it is deleted.
func TestASessionKeepsItsNewestSkills(t *testing.T) {
	says := make([][]sdktypes.Delta, 0, 7)
	for i := range 6 {
		says = append(says, loadingSkill(fmt.Sprintf("load-%d", i), fmt.Sprintf("skill-%d", i)))
	}
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": append(says, say("Done."))}}
	p := loading(t, c, nil, platform.Config{})
	for i := range 6 {
		publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, fmt.Sprintf("skill-%d", i), "DO IT", nil)
	}
	setAgents(t, p, "~", platform.AgentsInput{Allow: []string{"lead"}, Default: "lead"})
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "lead", Text: "Review it."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	if kept := p.KeptSkillNames(tenant, v.ID, "lead"); !slices.Equal(kept, []string{"skill-2", "skill-3", "skill-4", "skill-5"}) {
		t.Fatalf("the session keeps %v", kept)
	}
	if err := p.ForgetConversation(tenant, v.ID); err != nil {
		t.Fatal(err)
	}
	if kept := p.KeptSkillNames(tenant, v.ID, "lead"); len(kept) != 0 {
		t.Fatalf("a forgotten session keeps %v", kept)
	}
}

// A turn is sent at most 64,000 characters of the skills its session goes on
// with, the newest first. One that does not fit is left out of that turn, and
// the session keeps it.
func TestCarriedSkillsAreBoundedTogether(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "oldest"), loadingSkill("load-2", "older"), loadingSkill("load-3", "newest"), say("Read."), say("Went on."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	for _, name := range []string{"oldest", "older", "newest"} {
		publishFolder(t, p, name, strings.Repeat("Look. ", 5_000), "A guide.")
	}
	first := askingAs(t, p, "bounded-1", "lead", "Review it.", "")
	second := askingAs(t, p, "bounded-2", "lead", "Go on.", first.ID)
	if got := carriedNames(t, second); !slices.Equal(got, []string{"older", "newest"}) {
		t.Fatalf("the second turn went on with %v", got)
	}
	if kept := p.KeptSkillNames(tenant, second.Thread, "lead"); !slices.Equal(kept, []string{"oldest", "older", "newest"}) {
		t.Fatalf("the session keeps %v", kept)
	}
}

// A skill loaded in the middle of a turn has its supporting files read in
// that same turn, with the tool and the paths the load names. A skill the
// turn did not load, and one its spec does not allow, has none to read.
func TestASkillLoadedMidTurnHasItsFilesRead(t *testing.T) {
	read := func(id, path string) []sdktypes.Delta {
		return agenttest.ToolCallResponse(id, platform.ToolSkillFileRead, map[string]any{"path": path})
	}
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"),
		read("read-1", "skill:secure-review/references/guide.md"),
		read("read-2", "skill:elsewhere/references/guide.md"),
		say("Done."),
	}}}
	p := loading(t, c, map[string][]string{"lead": {"secure-review"}}, platform.Config{})
	publishFolder(t, p, "secure-review", "Read references/guide.md first.", "THE SECURE GUIDE")
	publishFolder(t, p, "elsewhere", "Read references/guide.md first.", "THE OTHER GUIDE")
	askingAs(t, p, "files", "lead", "Review it.", "")
	sent := c.requests("lead")
	if len(sent) != 4 {
		t.Fatalf("the model was asked %d times", len(sent))
	}
	if !strings.Contains(sent[1], "skill:secure-review/references/guide.md") || !strings.Contains(sent[1], platform.ToolSkillFileRead) || strings.Contains(sent[1], "THE SECURE GUIDE") {
		t.Fatalf("the load answered %s", sent[1])
	}
	if !strings.Contains(sent[2], "THE SECURE GUIDE") {
		t.Fatalf("the read answered %s", sent[2])
	}
	if strings.Contains(sent[3], "THE OTHER GUIDE") {
		t.Fatalf("a skill the agent may not load was read: %s", sent[3])
	}
}

// Blocking load_skill reaches the sessions that loaded a skill already: while
// the action policy forbids reads, or a tool ceiling leaves load_skill out, a
// later turn is admitted without it, its newest revision included. One the
// person named needed no load and stays, and once loads are allowed again the
// session goes on with both.
func TestABlockedLoadIsNotCarried(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"), say("One."), say("Two."), say("Three."), say("Four."), say("Five."), say("Six."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	workspace := library.Scope{Kind: "workspace"}
	publishSkill(t, p, admin.Subject, workspace, "secure-review", "THE FIRST CHECKLIST", nil)
	publishSkill(t, p, admin.Subject, workspace, "go-style", "THE GO STYLE", nil)
	last := askingAs(t, p, "blocked-1", "lead", "$go-style Review it.", "")
	draft, err := p.SkillLibrary.Draft(tenant, admin.Subject, workspace, library.Definition{Skill: projects.Skill{Name: "secure-review", Description: "Checks secure-review", Instructions: "THE SECOND CHECKLIST"}}, 1, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SkillLibrary.Tested(tenant, workspace, draft.Name, draft.Version, "trusted-fixture-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SkillLibrary.Publish(tenant, admin.Subject, workspace, draft.Name, draft.Version, time.Now()); err != nil {
		t.Fatal(err)
	}

	lead, version := operations.Scope{Kind: "agent", Name: "lead"}, 0
	reads := func(rules map[operations.Category]operations.Level) {
		t.Helper()
		policy, err := p.SetActionPolicy(admin, lead, rules, version)
		if err != nil {
			t.Fatal(err)
		}
		version = policy.Version
	}
	ceiling := func(tools []string) {
		t.Helper()
		if err := p.SetRunSettings(tenant, runsettings.Layer{Ceilings: runsettings.Ceilings{Tools: tools}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	goesOnWith := func(id string, want ...string) {
		t.Helper()
		last = askingAs(t, p, id, "lead", "Go on.", last.ID)
		if got := carriedNames(t, last); !slices.Equal(got, want) {
			t.Fatalf("%s went on with %v, want %v", id, got, want)
		}
		sent := lastSent(t, c, "lead")
		if strings.Contains(sent, "THE FIRST CHECKLIST") || strings.Contains(sent, "THE SECOND CHECKLIST") != slices.Contains(want, "secure-review") {
			t.Fatalf("%s was sent %s", id, sent)
		}
	}
	reads(map[operations.Category]operations.Level{operations.ReadContext: operations.Never})
	goesOnWith("reads-forbidden", "go-style")
	// One that asks is no block: the skill was loaded already.
	reads(map[operations.Category]operations.Level{operations.ReadContext: operations.Ask})
	goesOnWith("reads-ask", "go-style", "secure-review")
	reads(map[operations.Category]operations.Level{})
	ceiling([]string{platform.ToolFileRead})
	goesOnWith("ceiled", "go-style")
	ceiling([]string{"use_skill"})
	goesOnWith("former-name", "go-style", "secure-review")
	ceiling(nil)
	goesOnWith("allowed", "go-style", "secure-review")
}

// A policy that forbids reads closes the files of a skill the session loaded
// before it, too.
func TestAForbiddenReadClosesALoadedSkillsFiles(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"), say("One."),
		agenttest.ToolCallResponse("read-1", platform.ToolSkillFileRead, map[string]any{"path": "skill:secure-review/references/guide.md"}), say("Two."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	publishFolder(t, p, "secure-review", "Read references/guide.md first.", "THE SECURE GUIDE")
	first := askingAs(t, p, "closed-1", "lead", "Review it.", "")
	if _, err := p.SetActionPolicy(admin, operations.Scope{Kind: "agent", Name: "lead"}, map[operations.Category]operations.Level{operations.ReadContext: operations.Never}, 0); err != nil {
		t.Fatal(err)
	}
	askingAs(t, p, "closed-2", "lead", "Go on.", first.ID)
	if sent := lastSent(t, c, "lead"); strings.Contains(sent, "THE SECURE GUIDE") || !strings.Contains(sent, "skill secure-review is not one this turn uses") {
		t.Fatalf("a forbidden read answered %s", sent)
	}
}

// Where each load waits for a person, by the agent's own approvals or by the
// action policy, a skill's supporting files wait with it: they are refused
// until the skill is approved and loaded, and read in the same run after.
// A called run, which has no session to keep the skill, is held alike.
func TestASkillsFilesWaitForItsApproval(t *testing.T) {
	read := func(id string) []sdktypes.Delta {
		return agenttest.ToolCallResponse(id, platform.ToolSkillFileRead, map[string]any{"path": "skill:secure-review/references/guide.md"})
	}
	script := [][]sdktypes.Delta{read("early"), loadingSkill("load", "secure-review"), read("late"), say("Done.")}
	for _, tc := range []struct {
		name           string
		approvals      []string
		policy, called bool
	}{
		{name: "the agent's approvals", approvals: []string{platform.ToolLoadSkill}},
		{name: "the tool's former name", approvals: []string{"use_skill"}},
		{name: "the action policy", policy: true},
		{name: "a called run", approvals: []string{platform.ToolLoadSkill}, called: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &cast{
				says:  map[string][][]sdktypes.Delta{"lead": script, "boss": {tagging("lead", "Review it."), say("Done.")}},
				spawn: map[string][]string{"boss": {"lead"}},
				shape: map[string]func(*wire.AgentSpec){"lead": func(s *wire.AgentSpec) {
					if tc.approvals != nil {
						s.Tools, s.Approvals = append(s.Tools, tc.approvals...), tc.approvals
					}
				}},
			}
			p := loading(t, c, nil, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
			publishFolder(t, p, "secure-review", "Read references/guide.md first.", "THE SECURE GUIDE")
			// The agent's own approvals hold even where the policy allows reads.
			level := operations.Allow
			if tc.policy {
				level = operations.Ask
			}
			if _, err := p.SetActionPolicy(admin, operations.Scope{Kind: "agent", Name: "lead"}, map[operations.Category]operations.Level{operations.ReadContext: level}, 0); err != nil {
				t.Fatal(err)
			}
			agent := "lead"
			if tc.called {
				agent = "boss"
			}
			run, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "files", Agent: agent, Text: "Review it.", Actor: event.Actor{ID: admin.Subject}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.called {
				run = called(t, p, run.ID, "lead", runs.Parked)
			}
			parked := await(t, p, run.ID, runs.Parked)
			if q := questionFor(t, p, parked.ID).Parts[0].Question; q.Tool == nil || q.Tool.Name != platform.ToolLoadSkill {
				t.Fatalf("the run parked on %+v", q)
			}
			if sent := lastSent(t, c, "lead"); strings.Contains(sent, "THE SECURE GUIDE") || !strings.Contains(sent, "skill secure-review is not one this turn uses") {
				t.Fatalf("before the skill was approved, its file answered %s", sent)
			}
			if _, err := p.AnswerQuestion(t.Context(), mo, parked.ID, parked.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
				t.Fatal(err)
			}
			await(t, p, parked.ID, runs.Completed)
			if sent := lastSent(t, c, "lead"); !strings.Contains(sent, "THE SECURE GUIDE") {
				t.Fatalf("once the skill was loaded, its file answered %s", sent)
			}
		})
	}
}

// A session message that names a skill nobody has says so: a library skill's
// before anything is posted, and a repository's, which only the run's own
// repository can answer for, on the tag that named it. Neither is read as
// the name of an agent, and nothing goes unanswered without a reason.
func TestAnUnknownSkillIsNamedInWhatRefusesIt(t *testing.T) {
	p := loading(t, &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("Hello.")}}}, nil, platform.Config{})
	setAgents(t, p, "~", platform.AgentsInput{Allow: []string{"lead"}, Default: "lead"})
	const unknown = "there is no skill called nope"
	if _, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "lead", Text: "$nope Do it."}); err == nil || !strings.Contains(err.Error(), unknown) {
		t.Fatalf("a new session that names an unknown skill = %v", err)
	}
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "lead", Text: "Hello."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	if _, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: "$nope Go on."}); err == nil || !strings.Contains(err.Error(), unknown) {
		t.Fatalf("a message that names an unknown skill = %v", err)
	}
	for _, text := range []string{"$repo:nope Go on.", "/repo:nope Go on."} {
		posted, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		last := posted.Messages[len(posted.Messages)-1].Message
		if last == nil || len(last.Mentions) != 1 || last.Mentions[0].Refused != "no repository here offers the skill repo:nope" {
			t.Fatalf("%q came to %+v", text, last)
		}
	}
}

// A side thread goes on with the skills its session was given, and what it
// is given there stays there.
func TestASideThreadGoesOnWithItsSessionsSkills(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		loadingSkill("load-1", "secure-review"), say("Reviewed."),
		loadingSkill("load-2", "go-style"), say("Between us, yes."),
	}}}
	p := loading(t, c, nil, platform.Config{})
	setAgents(t, p, "~", platform.AgentsInput{Allow: []string{"lead"}, Default: "lead"})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "secure-review", "THE CHECKLIST", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "THE GO STYLE", nil)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "lead", Text: "Review it."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	side, err := p.OpenSideThread(t.Context(), admin, v.ID, platform.SideInput{Text: "Is it any good?"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range sessionAnswers(t, p, admin, side.ID) {
		if got := carriedNames(t, r); !slices.Equal(got, []string{"secure-review"}) {
			t.Fatalf("the side thread went on with %v", got)
		}
	}
	if kept := p.KeptSkillNames(tenant, side.ID, "lead"); !slices.Equal(kept, []string{"secure-review", "go-style"}) {
		t.Fatalf("the side thread keeps %v", kept)
	}
	if kept := p.KeptSkillNames(tenant, v.ID, "lead"); !slices.Equal(kept, []string{"secure-review"}) {
		t.Fatalf("the session keeps %v", kept)
	}
}

// A run skill-runner made of a skill before this release, still unfinished,
// was held to its caller's rules. Nothing holds it to them now, so it is
// refused and not started again.
func TestARunASkillWasHandedToIsNotGoneOnWith(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {say("Done.")}}}
	p := loading(t, c, nil, platform.Config{})
	tag := wire.NewEvent(wire.Raise{ID: "handed", Tenant: tenant, Agent: "lead", Origin: runs.OriginAPI, Text: "Check it."})
	wire.EditMeta(&tag, func(m map[string]string) { m[platform.MetaLoadedSkill] = `{"name":"go-style","caller":"boss"}` })
	run, err := p.Invoke(t.Context(), tag)
	if err != nil {
		t.Fatal(err)
	}
	if run = await(t, p, run.ID, runs.Failed); !strings.Contains(run.Error, "ask again") || len(c.requests("lead")) != 0 {
		t.Fatalf("a handed-off skill's run went on: %q", run.Error)
	}
}

// The skill-runner an earlier release installed is retired, and its name is
// not given to another agent. One a person changed is theirs and stays.
func TestAnInstalledSkillRunnerIsRetired(t *testing.T) {
	for _, tc := range []struct {
		name, by string
		stays    bool
	}{{"the platform's", "platform", false}, {"one a person changed", "ada", true}} {
		t.Run(tc.name, func(t *testing.T) {
			p := shipping(t, platform.Config{})
			install(t, p, tenant, platform.BuiltinPackage)
			reviewer, err := p.Catalog().Get(t.Context(), tenant, platform.BuiltinQAReviewer, 0)
			if err != nil {
				t.Fatal(err)
			}
			spec := reviewer.Spec
			spec.Name = "skill-runner"
			if _, err := p.Agents.Create(t.Context(), tenant, spec, "platform"); err != nil {
				t.Fatal(err)
			}
			if tc.stays {
				spec.SystemPrompt = "Ours now."
				if _, err := p.Agents.Revise(t.Context(), tenant, spec, 1, tc.by); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
					t.Fatal(err)
				}
			}
			if has := slices.Contains(directory(t, p), "skill-runner"); has != tc.stays {
				t.Fatalf("the workspace has skill-runner: %v, want %v", has, tc.stays)
			}
			if retired := p.AgentRetired(tenant, "skill-runner"); retired == tc.stays {
				t.Fatalf("skill-runner is retired: %v", retired)
			}
			if _, err := p.Catalog().Get(t.Context(), tenant, "skill-runner", 1); err != nil {
				t.Fatalf("its earlier runs no longer read: %v", err)
			}
		})
	}
}
