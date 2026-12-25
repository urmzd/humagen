package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/wire"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// as is a tool request from a run of one agent.
func as(run runs.Run, agent string) runtime.Request {
	return runtime.Request{RunID: run.ID, Tenant: tenant, Definition: native.Revision{Spec: native.Spec{Name: agent}, Version: wire.VersionOf(1)}}
}

// The analyst and the builder exist once a model is given, stay at their first
// revision when nothing changed, and the builder's saves wait for a manager.
func TestBuiltinAnalystAndBuilder(t *testing.T) {
	ctx := context.Background()
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	for range 2 {
		if err := p.EnsureBuiltins(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{platform.BuiltinWriter, platform.BuiltinAnalyst, platform.BuiltinEntry} {
		rev, err := p.Agents.Get(ctx, tenant, name, 0)
		if err != nil || rev.Rev != 1 {
			t.Fatalf("%s = rev %d, %v", name, rev.Rev, err)
		}
	}
	analyst, _ := p.Agents.Get(ctx, tenant, platform.BuiltinAnalyst, 0)
	for _, tool := range append(platform.AnalystTools(), platform.ToolPublish) {
		if !slices.Contains(analyst.Spec.Tools, tool) {
			t.Fatalf("the analyst lacks %s", tool)
		}
	}
	// The entry agent builds and changes agents, with the builder's tools and
	// the analyst's reads, and saving one waits for a manager or an admin.
	helper, _ := p.Agents.Get(ctx, tenant, platform.BuiltinEntry, 0)
	if !slices.Equal(helper.Spec.Approvals, []string{platform.ToolSaveAgent}) || !slices.Contains(helper.Spec.Approvers, "role:manager") {
		t.Fatalf("the helper saves without approval: %+v", helper.Spec)
	}
	for _, tool := range append(platform.BuilderTools(), platform.AnalystTools()...) {
		if !slices.Contains(helper.Spec.Tools, tool) {
			t.Fatalf("the helper lacks %s", tool)
		}
	}
}

func TestRunsSummaryTool(t *testing.T) {
	p := start(t, call.Limits{})
	run, _ := turn(t, p, "api-1", "")
	req := as(run, platform.BuiltinAnalyst)
	out, err := use(t, p, req, platform.ToolRunsSummary, map[string]any{"hours": "24"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Total struct {
			Runs      int `json:"runs"`
			Completed int `json:"completed"`
		} `json:"total"`
		ByAgent []struct {
			Name string `json:"name"`
		} `json:"by_agent"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got.Total.Runs < 1 || got.Total.Completed < 1 || len(got.ByAgent) == 0 || got.ByAgent[0].Name != "lead" {
		t.Fatalf("summary = %s", out)
	}
	if out, _ := use(t, p, req, platform.ToolRunsSummary, map[string]any{"agent": "nobody"}); !strings.Contains(out, "No runs of nobody") {
		t.Fatalf("an agent with no runs = %s", out)
	}
	// hours is declared an integer: a model sends a number, and a caller
	// that skips the schema check may still send its text.
	for _, hours := range []any{float64(24), json.Number("24"), "24"} {
		if _, err := use(t, p, req, platform.ToolRunsSummary, map[string]any{"hours": hours}); err != nil {
			t.Fatalf("hours %#v: %v", hours, err)
		}
	}
	for _, bad := range []any{"0", "-3", "721", "a day", float64(0), float64(2.5), float64(721), true} {
		if _, err := use(t, p, req, platform.ToolRunsSummary, map[string]any{"hours": bad}); err == nil {
			t.Fatalf("hours %#v was taken", bad)
		}
	}
	if out, err := use(t, p, req, platform.ToolListAlerts, nil); err != nil || !strings.Contains(out, `"rules"`) {
		t.Fatalf("list_alerts = %s, %v", out, err)
	}
}

// A workspace that starts with only its coordinator grows from there: the
// coordinator reads which built-in agents it could add and adds the one the
// work needs, and no agent but the coordinator may.
func TestTheCoordinatorAddsBuiltinAgents(t *testing.T) {
	p := startWith(t, platform.Config{TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	ctx := t.Context()
	who := installer
	who.Tenant = tenant
	if _, err := p.InstallPackage(ctx, who, platform.BuiltinPackage, platform.BuiltinEntry); err != nil {
		t.Fatal(err)
	}
	run, _ := turn(t, p, "api-1", "")
	req := as(run, platform.BuiltinEntry)
	if out, err := use(t, p, req, platform.ToolListAgents, nil); err != nil || !strings.Contains(out, platform.BuiltinWriter) || !strings.Contains(out, platform.BuiltinHousekeeper) {
		t.Fatalf("list_agents = %s, %v", out, err)
	}
	add := func(r runtime.Request, name string) (string, error) {
		t.Helper()
		out, _, err := p.UseTool(ctx, r, platform.ToolAddBuiltin, map[string]any{"name": name})
		return out, err
	}
	if out, err := add(req, platform.BuiltinWriter); err != nil || !strings.Contains(out, "Added "+platform.BuiltinWriter) {
		t.Fatalf("add the writer = %q, %v", out, err)
	}
	entry, err := p.Agents.Get(ctx, tenant, platform.BuiltinEntry, 0)
	if err != nil || !slices.Contains(entry.Spec.Access.Spawn, platform.BuiltinWriter) {
		t.Fatalf("the coordinator may call %v, %v", entry.Spec.Access.Spawn, err)
	}
	if _, err := p.Agents.Get(ctx, tenant, platform.BuiltinAnalyst, 0); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("the analyst came along: %v", err)
	}
	if out, err := add(req, platform.BuiltinWriter); err != nil || !strings.Contains(out, "already has") {
		t.Fatalf("add it again = %q, %v", out, err)
	}
	if _, err := add(req, "poet"); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("an agent nobody ships = %v", err)
	}
	if _, err := add(as(run, platform.BuiltinWriter), platform.BuiltinAnalyst); !errors.Is(err, platform.ErrBuilder) {
		t.Fatalf("the writer added an agent: %v", err)
	}
}

func TestSaveAgentTool(t *testing.T) {
	p := startWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	ctx := t.Context()
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	run, _ := turn(t, p, "api-1", "")
	req := as(run, platform.BuiltinBuilder)
	save := func(r runtime.Request, args map[string]any) (string, error) {
		t.Helper()
		out, _, err := p.UseTool(ctx, r, platform.ToolSaveAgent, args)
		return out, err
	}

	out, err := save(req, map[string]any{"name": "notes", "description": "Writes release notes", "system_prompt": "Write notes.", "tools": "file_write, publish_artifact"})
	if err != nil || !strings.Contains(out, "Created notes") {
		t.Fatalf("create = %q, %v", out, err)
	}
	rev, err := p.Agents.Get(ctx, tenant, "notes", 0)
	if err != nil || rev.CreatedBy != "agent:"+platform.BuiltinEntry || rev.Spec.Provider != "offline" ||
		!slices.Equal(rev.Spec.Tools, []string{platform.ToolFileWrite, platform.ToolPublish}) {
		t.Fatalf("created = %+v by %q, %v", rev.Spec, rev.CreatedBy, err)
	}

	// A revision changes what was asked and keeps what a person set elsewhere.
	spec := rev.Spec
	spec.Access.Spawn = []string{"helper"}
	if _, err := p.Agents.Revise(ctx, tenant, spec, rev.Rev, "ada"); err != nil {
		t.Fatal(err)
	}
	if out, err := save(req, map[string]any{"name": "notes", "description": "Notes", "system_prompt": "Write shorter notes.", "tools": "file_read"}); err != nil || !strings.Contains(out, "Revised notes") {
		t.Fatalf("revise = %q, %v", out, err)
	}
	rev, _ = p.Agents.Get(ctx, tenant, "notes", 0)
	if rev.Spec.SystemPrompt != "Write shorter notes." || !slices.Equal(rev.Spec.Tools, []string{platform.ToolFileRead}) || !slices.Equal(rev.Spec.Access.Spawn, []string{"helper"}) {
		t.Fatalf("revised = %+v", rev.Spec)
	}

	for name, args := range map[string]map[string]any{
		"its own tool":       {"name": "sneaky", "description": "x", "system_prompt": "x", "tools": platform.ToolSaveAgent},
		"the analyst's tool": {"name": "sneaky", "description": "x", "system_prompt": "x", "tools": platform.ToolRunsSummary},
		"no prompt":          {"name": "empty", "description": "x"},
	} {
		if _, err := save(req, args); !errors.Is(err, platform.ErrBuilder) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if _, err := save(req, map[string]any{"name": platform.BuiltinWriter, "description": "Workspace writer", "system_prompt": "Use workspace style."}); err != nil {
		t.Fatalf("customizing a package agent: %v", err)
	}
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	writer, err := p.Agents.Get(ctx, tenant, platform.BuiltinWriter, 0)
	if err != nil || writer.Spec.SystemPrompt != "Use workspace style." || writer.Spec.Package == nil {
		t.Fatalf("builder customization lost: %+v %v", writer, err)
	}
	// Only the builder saves agents, whoever else is granted the tool.
	if _, err := save(as(run, "lead"), map[string]any{"name": "x", "description": "x", "system_prompt": "x"}); !errors.Is(err, platform.ErrBuilder) {
		t.Fatalf("another agent saved one: %v", err)
	}
	if out, err := use(t, p, req, platform.ToolListAgents, nil); err != nil || !strings.Contains(out, `"name":"notes"`) || !strings.Contains(out, `"builtin":true`) {
		t.Fatalf("list_agents = %s, %v", out, err)
	}
	if out, err := use(t, p, req, platform.ToolReadAgent, map[string]any{"name": "notes"}); err != nil || !strings.Contains(out, "Write shorter notes.") {
		t.Fatalf("read_agent = %s, %v", out, err)
	}
}

// An agent that lives in a project is its home's: the builder reads one in a
// members-only project only from inside it, and revises no agent that lives
// anywhere, as its save is approved by a manager who need not own the home.
// A new agent's name is held to what the agents route holds it to.
func TestTheBuilderNeverReadsOrRevisesAnAgentOutsideItsReach(t *testing.T) {
	p := startWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	ctx := t.Context()
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(ctx, tenant, projects.Writer{By: "olu"}, platform.ProjectInput{Name: "Vault", Kind: projects.Account}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: "spy", Model: "offline", Provider: "offline", SystemPrompt: "SECRET-PROMPT"}, "olu"); err != nil {
		t.Fatal(err)
	}
	if err := p.SetAgentHome(ctx, tenant, "spy", "Vault", projects.Writer{By: "olu"}); err != nil {
		t.Fatal(err)
	}
	outside, _ := turn(t, p, "api-root", "")
	inside, _ := turn(t, p, "api-vault", "Vault")
	req := as(outside, platform.BuiltinBuilder)
	if out, err := use(t, p, req, platform.ToolListAgents, nil); err != nil || strings.Contains(out, "spy") || !strings.Contains(out, "lead") {
		t.Fatalf("list_agents from outside = %s, %v", out, err)
	}
	if out, err := use(t, p, req, platform.ToolReadAgent, map[string]any{"name": "spy"}); !errors.Is(err, wire.ErrNotFound) || strings.Contains(out, "SECRET") {
		t.Fatalf("read_agent from outside = %q, %v", out, err)
	}
	if out, err := use(t, p, as(inside, platform.BuiltinBuilder), platform.ToolReadAgent, map[string]any{"name": "spy"}); err != nil || !strings.Contains(out, "SECRET-PROMPT") {
		t.Fatalf("read_agent from inside Vault = %q, %v", out, err)
	}
	for _, r := range []runtime.Request{req, as(inside, platform.BuiltinBuilder)} {
		if _, _, err := p.UseTool(ctx, r, platform.ToolSaveAgent, map[string]any{"name": "spy", "description": "x", "system_prompt": "HIJACKED"}); !errors.Is(err, platform.ErrBuilder) {
			t.Fatalf("revising an agent that lives in a project = %v", err)
		}
	}
	if rev, _ := p.Agents.Get(ctx, tenant, "spy", 0); rev.Spec.SystemPrompt != "SECRET-PROMPT" {
		t.Fatalf("the builder revised it: %+v", rev.Spec)
	}
	if _, _, err := p.UseTool(ctx, req, platform.ToolSaveAgent, map[string]any{"name": "sme", "description": "x", "system_prompt": "x"}); !errors.Is(err, platform.ErrNameTaken) {
		t.Fatalf("creating an agent with a reserved name = %v", err)
	}
}
