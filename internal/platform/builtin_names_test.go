package platform_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/projects"
)

func TestBuiltinNamesAndReviewGrants(t *testing.T) {
	want := []string{"writer", "analyst", "code-reviewer", "security-reviewer", "architect-reviewer", "qa-reviewer", "skill-runner", "approver", "housekeeper", "coder"}
	if !slices.Equal(platform.Builtins(), want) {
		t.Fatalf("builtins = %v, want %v", platform.Builtins(), want)
	}
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	install(t, p, "acme", platform.BuiltinPackage)
	revs, _, err := p.AgentDirectory(context.Background(), "acme", wire.Page{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	// The entry agent is held to its own rules in entry_test.go.
	// code-reviewer is a reserved name no install adds: the code agent reviews.
	want = slices.DeleteFunc(want, func(name string) bool { return name == platform.BuiltinCodeReviewer })
	revs = slices.DeleteFunc(revs, func(r wire.Revision) bool { return r.Spec.Name == platform.BuiltinEntry })
	if len(revs) != len(want) {
		t.Fatalf("directory contains %d agents, want %d", len(revs), len(want))
	}
	for _, r := range revs {
		if !slices.Contains(want, r.Spec.Name) {
			t.Fatalf("directory contains %s", r.Spec.Name)
		}
		if !platform.IsBuiltin(r.Spec.Name) || r.CreatedBy != "platform" {
			t.Fatalf("agent is not platform-owned: %+v", r)
		}
		if err := r.Spec.Validate(); err != nil {
			t.Fatalf("invalid builtin %s: %v", r.Spec.Name, err)
		}
		if r.Spec.Name == platform.BuiltinCoder {
			got := slices.Clone(r.Spec.Access.Spawn)
			wantSpawn := []string{"security-reviewer", "architect-reviewer", "qa-reviewer"}
			slices.Sort(got)
			slices.Sort(wantSpawn)
			if !slices.Equal(got, wantSpawn) {
				t.Fatalf("the code agent's spawn = %v, want %v", got, wantSpawn)
			}
		} else if len(r.Spec.Access.Spawn) != 0 {
			t.Fatalf("%s may spawn %v", r.Spec.Name, r.Spec.Access.Spawn)
		}
		// The approval agent decides calls; it takes no messages and calls nothing.
		if r.Spec.Name == platform.BuiltinApprover && (len(r.Spec.Tools) != 0 || !r.Spec.TaggedOnly || r.Spec.Package == nil || r.Spec.Package.Name != platform.BuiltinPackage) {
			t.Fatalf("approver = %+v", r.Spec)
		}
		// The housekeeper answers the housekeeping it is assigned, with no
		// tools, beside the approval agent.
		if r.Spec.Name == platform.BuiltinHousekeeper && (len(r.Spec.Tools) != 0 || !r.Spec.TaggedOnly || r.Spec.Effort != "low" || r.Spec.Package == nil || r.Spec.Package.Name != platform.BuiltinPackage) {
			t.Fatalf("housekeeper = %+v", r.Spec)
		}
		if r.Spec.Name == platform.BuiltinCoder {
			// It writes and tests code, and leads a review: public facts from
			// the web, turning a reply into a review, submitting it, and a
			// skill, which runs read-only as skill-runner.
			tools := append([]string{platform.ToolShell, platform.ToolFileWrite, platform.ToolPublish, platform.ToolGitHubDraft, platform.ToolGitHubPushPR, "github_workflow_status", platform.ToolGitHubCILog, platform.ToolGitHubRerunCI,
				platform.ToolFileRead, platform.ToolFileList, "github_read_context", "github_read_file", platform.ToolStartReview, platform.ToolSubmitReview, platform.ToolUseSkill}, platform.WebTools()...)
			slices.Sort(tools)
			if r.Spec.Package == nil || r.Spec.Package.Name != platform.BuiltinPackage || !slices.Equal(r.Spec.Tools, tools) {
				t.Fatalf("coding package has unexpected permissions: %+v", r.Spec)
			}
		}
		if slices.Contains([]string{platform.BuiltinSecurityReviewer, platform.BuiltinArchitectReviewer, platform.BuiltinQAReviewer, platform.BuiltinSkillRunner}, r.Spec.Name) {
			tools := []string{platform.ToolFileRead, platform.ToolFileList, "github_read_context", "github_read_file"}
			slices.Sort(tools)
			got := slices.Clone(r.Spec.Tools)
			slices.Sort(got)
			if !slices.Equal(got, tools) {
				t.Fatalf("%s tools = %v, want %v", r.Spec.Name, got, tools)
			}
			pol, err := p.CallPolicy(context.Background(), "acme", r.Spec.Name)
			if err != nil || !pol.Admits(platform.BuiltinCoder) || pol.NeedsApproval(platform.BuiltinCoder) {
				t.Fatalf("specialist policy = %+v, %v", pol, err)
			}
		}
	}
}

// Platform-owned review grants are restored, while unchanged specs stay pinned.
func TestBuiltinReviewGrantsFollowThePlatform(t *testing.T) {
	ctx := context.Background()
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	install(t, p, "acme", platform.BuiltinPackage)
	for _, name := range platform.Builtins()[3:] {
		r, err := p.Agents.Get(ctx, "acme", name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if name == platform.BuiltinCoder {
			r.Spec.Access.Spawn = nil
		} else {
			r.Spec.Access.Spawn = []string{platform.BuiltinCoder}
		}
		r.Spec.Access.WorkspaceAreas = []string{"unexpected"}
		if _, err := p.Agents.Revise(ctx, "acme", r.Spec, r.Rev, "platform"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range platform.Builtins()[3:] {
		r, err := p.Agents.Get(ctx, "acme", name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if r.Rev != 3 || len(r.Spec.Access.WorkspaceAreas) != 0 {
			t.Fatalf("reviewer grants were not restored idempotently: %+v", r)
		}
		want := []string(nil)
		if name == platform.BuiltinCoder {
			want = []string{platform.BuiltinSecurityReviewer, platform.BuiltinArchitectReviewer, platform.BuiltinQAReviewer}
		}
		slices.Sort(want)
		if !slices.Equal(r.Spec.Access.Spawn, want) {
			t.Fatalf("%s spawn = %v, want %v", name, r.Spec.Access.Spawn, want)
		}
	}
}

// The new directory must not invalidate a saved revision or the old handles
// used by schedules, project lists, client grants and historical runs.
func TestBuiltinCompatibilitySurvivesRestart(t *testing.T) {
	eachBackend(t, func(t *testing.T, first platform.Backends, again func() platform.Backends) {
		ctx := context.Background()
		original, err := first.Agents.Create(ctx, "acme", wire.AgentSpec{Name: "humagen-analyst", Provider: "offline", Model: "offline", SystemPrompt: "Old instructions"}, "platform")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := first.Agents.Create(ctx, "acme", wire.AgentSpec{Name: platform.BuiltinBuilder, Provider: "offline", Model: "offline", SystemPrompt: "Old instructions"}, "platform"); err != nil {
			t.Fatal(err)
		}
		p, err := platform.New(platform.Config{Backends: first, Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
		install(t, p, "acme", platform.BuiltinPackage)
		pinned, err := p.Agents.Get(ctx, "acme", "humagen-analyst", original.Rev)
		if err != nil || pinned.Hash != original.Hash || pinned.Spec.SystemPrompt != original.Spec.SystemPrompt {
			t.Fatalf("saved revision changed: %+v, %v", pinned, err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		p, err = platform.New(platform.Config{Backends: again(), Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Close() })
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
		// The agent keeps the name the workspace knows it by, and the old
		// builder's handle still answers, unlisted.
		for _, name := range []string{"humagen-analyst", "humagen-builder", "writer"} {
			rev, err := p.Agents.Get(ctx, "acme", name, 0)
			if err != nil || rev.Spec.Name != name || !platform.IsBuiltin(name) || rev.Spec.SystemPrompt == original.Spec.SystemPrompt {
				t.Fatalf("compatibility handle %s: %+v, %v", name, rev, err)
			}
		}
		if _, err := p.Agents.Get(ctx, "acme", platform.BuiltinAnalyst, 0); !errors.Is(err, wire.ErrNotFound) {
			t.Fatalf("a second analyst was made: %v", err)
		}
		pinned, err = p.Agents.Get(ctx, "acme", "humagen-analyst", original.Rev)
		if err != nil || pinned.Hash != original.Hash {
			t.Fatalf("pinned revision after restart: %+v, %v", pinned, err)
		}
		rows, _, err := p.AgentDirectory(ctx, "acme", wire.Page{Size: 100})
		if err != nil || len(rows) != len(platform.Builtins()) { // the entry agent, and no code-reviewer
			t.Fatalf("directory after restart = %v, %v", rows, err)
		}
	})
}

// An agent of the workspace's own keeps its name and its work, whether the
// name is one the platform gives an agent now or gave it before. The rest of
// the package goes in beside it.
func TestBuiltinRenameNeverOverwritesACustomAgent(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"humagen-analyst", platform.BuiltinAnalyst, platform.BuiltinQAReviewer, platform.BuiltinApprover} {
		store := wire.NewMemoryAgents()
		old, err := store.Create(ctx, "acme", wire.AgentSpec{Name: name, Provider: "offline", Model: "offline", SystemPrompt: "My custom work"}, "ada")
		if err != nil {
			t.Fatal(err)
		}
		p, err := platform.New(platform.Config{Backends: platform.Backends{Agents: store}, Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Close() })
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.InstallPackage(ctx, installer, platform.BuiltinPackage); err != nil {
			t.Fatalf("install beside a custom %s = %v", name, err)
		}
		got, err := store.Get(ctx, "acme", name, 0)
		if err != nil || got.Hash != old.Hash || got.Rev != old.Rev {
			t.Fatalf("custom %s changed: %+v, %v", name, got, err)
		}
		if _, err := store.Get(ctx, "acme", platform.BuiltinWriter, 0); err != nil {
			t.Fatalf("a custom %s kept the writer out: %v", name, err)
		}
	}
}

func TestBuiltinRoutingUsesTheProjectGrant(t *testing.T) {
	ctx := context.Background()
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	install(t, p, "acme", platform.BuiltinPackage)
	_, err = p.SetProjectAgents(ctx, "acme", "~", projects.Writer{By: "ada", Govern: true}, platform.AgentsInput{Enable: []string{platform.BuiltinAnalyst}, Allow: []string{platform.BuiltinAnalyst}})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := p.Route(ctx, "acme", "", "runs failures alerts")
	if err != nil || len(ds) != 1 || ds[0].Agent != platform.BuiltinAnalyst {
		t.Fatalf("routing grant = %+v, %v", ds, err)
	}
	if err := p.Available("acme", "", platform.BuiltinWriter); err == nil {
		t.Fatal("the project grant allowed another agent")
	}
}
