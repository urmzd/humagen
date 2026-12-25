package platform_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/state"
)

// Every console page reads the agents list as it opens. The built-in agents
// are made sure of once a BuiltinsRecheck, not on each read, and at once
// after a write to the workspace's agents through this process.
func TestReadingTheAgentsChecksTheBuiltinsOnceUntilAnAgentChanges(t *testing.T) {
	ctx := t.Context()
	var mu sync.Mutex
	clock := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	later := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(d)
	}
	defs, err := wire.OpenAgents(state.NewMemory(), "offline")
	if err != nil {
		t.Fatal(err)
	}
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), Now: now, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline", Backends: platform.Backends{Agents: defs}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	const tenant = "acme"
	read := func() {
		t.Helper()
		if err := p.EnsureBuiltinsOnRead(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	// stale writes the approval agent as an earlier release shipped it.
	stale := func(to wire.AgentStore) {
		t.Helper()
		r, err := to.Get(ctx, tenant, platform.BuiltinApprover, 0)
		if err != nil {
			t.Fatal(err)
		}
		old := r.Spec.Clone()
		old.Package.Version, old.SystemPrompt = "sha256:earlier", "As it shipped."
		if _, err := to.Revise(ctx, tenant, old, r.Rev, "platform"); err != nil {
			t.Fatal(err)
		}
	}
	current := func() bool {
		t.Helper()
		r, err := p.Catalog().Get(ctx, tenant, platform.BuiltinApprover, 0)
		if err != nil {
			t.Fatal(err)
		}
		return r.Spec.SystemPrompt != "As it shipped."
	}

	// The first read writes the built-ins, so the next checks again and is trusted.
	read()
	read()
	if !current() {
		t.Fatal("the first read did not install the approval agent")
	}

	// Reads within BuiltinsRecheck do not check: what another process, as a
	// replica on an earlier release would, wrote past this one stands.
	stale(wire.NewAgents(defs.Source(), "offline"))
	for range 5 {
		read()
	}
	if current() {
		t.Fatal("a read within the interval checked the built-ins again")
	}

	// Once the interval has passed, a read checks and brings it up to date.
	later(platform.BuiltinsRecheck)
	read()
	if !current() {
		t.Fatal("a read after the interval left the approval agent as it was")
	}

	// A write through this process is seen by the very next read.
	read()
	stale(p.Agents)
	read()
	if !current() {
		t.Fatal("the read after a write did not check the built-ins")
	}

	// One the workspace removes stays removed.
	approver, err := p.Catalog().Get(ctx, tenant, platform.BuiltinApprover, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Agents.Delete(ctx, tenant, platform.BuiltinApprover, approver.Rev); err != nil {
		t.Fatal(err)
	}
	read()
	if _, err := p.Catalog().Get(ctx, tenant, platform.BuiltinApprover, 0); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("a read put back an agent the workspace removed: %v", err)
	}

	// Another workspace is checked on its own: its first read installs its built-ins.
	if err := p.EnsureBuiltinsOnRead(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Catalog().Get(ctx, "other", platform.BuiltinApprover, 0); err != nil {
		t.Fatalf("another workspace was trusted on this one's check: %v", err)
	}
}
