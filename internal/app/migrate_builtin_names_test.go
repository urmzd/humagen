package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/durable/ledger"
	dqueue "github.com/urmzd/humagen-sdk/durable/queue"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// The command renames the built-in agents of every workspace, those with no
// runs yet included, on models it has never heard of, and only with -apply.
func TestMigrateBuiltinNames(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		testMigrateBuiltinNames(t, platform.Backends{
			State: state.NewMemory(), Agents: wire.NewMemoryAgentsAccepting(func(string) bool { return true }),
			Ledger: ledger.NewMemory(), Queue: dqueue.NewMemory(),
		})
	})
	t.Run("postgres", func(t *testing.T) {
		b, release, err := platform.OpenPostgres(t.Context(), statetest.Pool(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = release() }()
		testMigrateBuiltinNames(t, b)
	})
}

func testMigrateBuiltinNames(t *testing.T, b platform.Backends) {
	open := func() *platform.Platform {
		p, err := platform.New(platform.Config{Backends: b, Workspace: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	seed := open()
	for _, tenant := range []string{"acme", "bolt"} {
		spec := wire.AgentSpec{Name: "humagen-writer", Provider: "acme-gateway", Model: "house-1", SystemPrompt: "Write.", Package: &wire.PackageBase{Name: "humagen/core", Version: "1"}}
		if _, err := seed.Agents.Create(t.Context(), tenant, spec, "platform"); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	if _, err := seed.Operations.SetControl("acme", "humagen-writer", operations.Control{Paused: true}, 0, "ada", at); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Memory.Add("acme", "humagen-writer", "Short sentences.", memory.Person, memory.Approved, "ada", at); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Agents.Create(t.Context(), "bolt", wire.AgentSpec{Name: "writer", Provider: "acme-gateway", Model: "house-1", SystemPrompt: "Ours."}, "bo"); err != nil {
		t.Fatal(err)
	}
	_ = seed.Close()

	run := func(tenant string, apply bool) string {
		t.Helper()
		var out bytes.Buffer
		if err := builtinNamesWith(t.Context(), b, "postgres db/humagen", tenant, apply, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	has := func(tenant, name string) bool {
		p := open()
		defer func() { _ = p.Close() }()
		_, err := p.Agents.Get(t.Context(), tenant, name, 0)
		return err == nil
	}
	dry := run("", false)
	for _, want := range []string{
		"dry run: nothing is written", "tenants: acme, bolt",
		"@humagen-writer becomes @writer, with its 1 revision\n", "pauses and action policies: 1", "memory: ",
		"LEFT @humagen-writer: the workspace has its own agent called @writer", "would write ",
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("the dry run did not say %q:\n%s", want, dry)
		}
	}
	if has("acme", "writer") {
		t.Fatal("a dry run renamed an agent")
	}
	if got := run("acme", true); !strings.Contains(got, "(applied)") || strings.Contains(got, "bolt") || !has("acme", "writer") {
		t.Fatalf("applied to acme:\n%s", got)
	}
	if got := run("acme", true); !strings.Contains(got, "nothing to rename") || !strings.Contains(got, "wrote 0 changes in 1 tenant\n") {
		t.Fatalf("applied again:\n%s", got)
	}
	p := open()
	defer func() { _ = p.Close() }()
	if c, err := p.AgentControl("acme", "writer"); err != nil || !c.Paused {
		t.Errorf("control = %+v, %v", c, err)
	}
	if notes, err := p.Memory.List("acme", "writer"); err != nil || len(notes) != 1 || notes[0].Text != "Short sentences." {
		t.Errorf("memory = %+v, %v", notes, err)
	}
	if err := builtinNamesWith(t.Context(), b, "postgres db/humagen", "nobody", false, &bytes.Buffer{}); !errors.Is(err, errNothingToMigrate) {
		t.Errorf("a tenant that is not there = %v", err)
	}
}

func TestMigrateBuiltinNamesRefusesMemory(t *testing.T) {
	err := migrateBuiltinNames(t.Context(), []string{"-state", "memory"}, &bytes.Buffer{}, func(string) string { return "" })
	if !errors.Is(err, errNothingToMigrate) {
		t.Fatalf("migrate builtin-names -state memory = %v", err)
	}
}
