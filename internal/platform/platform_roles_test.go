package platform_test

import (
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
)

// The agents list marks each agent's job: the entry agent coordinates, the
// platform-written agents and store agents are specialists,
// and an agent the workspace made is its own.
func TestEachAgentIsMarkedWithItsJob(t *testing.T) {
	ctx := t.Context()
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: "biller", Provider: "offline", Model: "offline", SystemPrompt: "Bills."}, "ada"); err != nil {
		t.Fatal(err)
	}
	// A store agent someone changed is still the package's specialist.
	writer, err := p.Agents.Get(ctx, tenant, platform.BuiltinWriter, 0)
	if err != nil {
		t.Fatal(err)
	}
	writer.Spec.SystemPrompt += " Keep it short."
	if _, err := p.Agents.Revise(ctx, tenant, writer.Spec, writer.Rev, "ada"); err != nil {
		t.Fatal(err)
	}
	revs, _, err := p.AgentDirectory(ctx, tenant, wire.Page{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	jobs := p.AgentJobs(ctx, tenant, revs)
	for name, want := range map[string]string{
		platform.BuiltinEntry:       platform.JobCoordinator,
		platform.BuiltinApprover:    platform.JobSpecialist,
		platform.BuiltinHousekeeper: platform.JobSpecialist,
		platform.BuiltinSkillRunner: platform.JobSpecialist,
		platform.BuiltinWriter:      platform.JobSpecialist,
		platform.BuiltinCoder:       platform.JobSpecialist,
		"biller":                    platform.JobCustom,
	} {
		if jobs[name] != want {
			t.Errorf("%s's job = %q, want %q", name, jobs[name], want)
		}
	}
	if len(jobs) != len(revs) {
		t.Fatalf("jobs for %d of %d agents: %v", len(jobs), len(revs), jobs)
	}
}
