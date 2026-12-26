package platform

import (
	"slices"
	"testing"

	"github.com/urmzd/humagen/internal/wire"
)

// The housekeeper ships beside the approval agent, in the one
// package, on the small models sessions are named with, at low effort, with no tools,
// and takes no messages of its own.
func TestTheHousekeeperShipsBesideTheApprovalAgent(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir(), PreinstallBuiltins: true, ShipBuiltins: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	specs := p.builtinSpecs()
	i := slices.IndexFunc(specs, func(s wire.AgentSpec) bool { return s.Name == BuiltinHousekeeper })
	j := slices.IndexFunc(specs, func(s wire.AgentSpec) bool { return s.Name == BuiltinApprover })
	if i < 0 || j < 0 {
		t.Fatalf("housekeeper at %d, approver at %d", i, j)
	}
	h, a := specs[i], specs[j]
	if h.Package == nil || a.Package == nil || h.Package.Name != BuiltinPackage || a.Package.Name != BuiltinPackage {
		t.Fatalf("housekeeper's package %+v, approver's %+v", h.Package, a.Package)
	}
	chain := append([]wire.ModelRef{{Provider: h.Provider, Model: h.Model}}, h.Fallbacks...)
	want := []wire.ModelRef{{Provider: KindAnthropic, Model: "claude-haiku-5-5"}, {Provider: KindOpenAI, Model: "gpt-5-mini"}, {Provider: KindGoogle, Model: "gemini-3.8-flash"}}
	if !slices.Equal(chain, want) {
		t.Fatalf("housekeeper's models = %v, want %v", chain, want)
	}
	if len(h.Tools) != 0 || len(h.Access.Spawn) != 0 || !h.TaggedOnly || h.Effort != "low" || h.SystemPrompt == "" {
		t.Fatalf("housekeeper = %+v", h)
	}
}

// Each agent's version is its own spec's hash, so a release that changes
// another agent revises no workspace's entry agent. A deliberate change to
// the entry agent's spec changes these.
func TestTheEntryAgentsPackageIsUnchanged(t *testing.T) {
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{Workspace: t.TempDir(), PreinstallBuiltins: true, ShipBuiltins: true}, "sha256:134c28bf95134e8e41623e1a6927a1a933ecd4e18385342bd0f3b207254dd56a"},
		{Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"}, "sha256:534afa2d45d7410157657ef559ee4d1fc9052eae06946612eeb5357c3bf3c904"},
	} {
		p, err := New(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		specs := p.builtinSpecs()
		_ = p.Close()
		entry := specs[len(specs)-1]
		if entry.Name != BuiltinEntry || entry.Package == nil || entry.Package.Name != BuiltinPackage || entry.Package.Version != c.want {
			t.Errorf("the entry agent's package = %+v, want version %s", entry.Package, c.want)
		}
	}
}

// A workspace whose own agent held the housekeeper's name keeps it: the
// built-ins are still made sure of, and the workspace goes without the
// platform's housekeeper.
func TestAWorkspacesOwnHousekeeperKeepsItsName(t *testing.T) {
	ctx := t.Context()
	store := wire.NewMemoryAgents()
	mine, err := store.Create(ctx, "acme", wire.AgentSpec{Name: BuiltinHousekeeper, Provider: "offline", Model: "offline", SystemPrompt: "Mine"}, "ada")
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Backends: Backends{Agents: store}, Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	for range 2 {
		if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
			t.Fatalf("the built-ins over a workspace's own housekeeper: %v", err)
		}
	}
	got, err := store.Get(ctx, "acme", BuiltinHousekeeper, 0)
	if err != nil || got.Hash != mine.Hash || got.Rev != mine.Rev || got.CreatedBy != "ada" {
		t.Fatalf("the workspace's own housekeeper changed: %+v, %v", got, err)
	}
	if _, err := store.Get(ctx, "acme", BuiltinApprover, 0); err != nil {
		t.Fatalf("the approval agent was not made: %v", err)
	}
}
