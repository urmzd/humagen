package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/threads"
)

// installer is someone who may install and remove the store's packages.
var installer = auth.Principal{Tenant: tenant, Subject: "ada", Kind: auth.User, Roles: []auth.Role{auth.Admin}}

// install adds store packages to a workspace, as a test's setup.
func install(t *testing.T, p *platform.Platform, tenant string, packages ...string) {
	t.Helper()
	who := installer
	who.Tenant = tenant
	for _, name := range packages {
		if _, err := p.InstallPackage(t.Context(), who, name); err != nil {
			t.Fatalf("install %s: %v", name, err)
		}
	}
}

// shipping is a platform that ships its own agents on the offline model.
func shipping(t *testing.T, cfg platform.Config) *platform.Platform {
	t.Helper()
	cfg.Workspace = t.TempDir()
	cfg.TestBuiltinProvider, cfg.TestBuiltinModel = "offline", "offline"
	p, err := platform.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	return p
}

func directory(t *testing.T, p *platform.Platform) []string {
	t.Helper()
	rows, _, err := p.AgentDirectory(t.Context(), tenant, wire.Page{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rows {
		names = append(names, r.Spec.Name)
	}
	slices.Sort(names)
	return names
}

func storePackage(t *testing.T, p *platform.Platform, name string) platform.StorePackage {
	t.Helper()
	all, err := p.StorePackages(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range all {
		if pkg.Name == name {
			return pkg
		}
	}
	t.Fatalf("the store has no %s: %+v", name, all)
	return platform.StorePackage{}
}

var (
	workAgents   = []string{platform.BuiltinWriter, platform.BuiltinAnalyst}
	reviewAgents = []string{platform.BuiltinCoder, platform.BuiltinSecurityReviewer, platform.BuiltinArchitectReviewer, platform.BuiltinQAReviewer, platform.BuiltinSkillRunner}
	// coreAgents are the ones people ask, or their work brings in.
	coreAgents = append(slices.Clone(workAgents), reviewAgents...)
	// allAgents is everything Built-in holds, in the order it lists them.
	allAgents = append(append([]string{platform.BuiltinEntry}, coreAgents...), platform.BuiltinApprover, platform.BuiltinHousekeeper)
)

// A new workspace has no agents: Built-in waits, not installed, for someone
// to choose it over making their own.
func TestANewWorkspaceHasNoAgents(t *testing.T) {
	p := shipping(t, platform.Config{})
	if got := directory(t, p); len(got) != 0 {
		t.Fatalf("a new workspace has %v", got)
	}
	all, err := p.StorePackages(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Name != "built-in" || all[0].Title != "Built-in" {
		t.Fatalf("packages = %+v", all)
	}
	if pkg := all[0]; pkg.Installed || !slices.Equal(pkg.Missing, allAgents) || pkg.Description == "" || !strings.HasPrefix(pkg.Version, "sha256:") || len(pkg.Agents) != len(allAgents) {
		t.Fatalf("built-in = %+v", pkg)
	}
	// Ensuring again adds nothing.
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	if got := directory(t, p); len(got) != 0 {
		t.Fatalf("ensuring added %v", got)
	}
}

// A workspace set up by hand answers with its own agents: a message that
// names nobody reaches one, an agent of its own may go by an ordinary name
// the platform's also uses, and nothing of the platform's appears beside it.
func TestAWorkspaceSetUpByHandRunsOnItsOwnAgents(t *testing.T) {
	p := shipping(t, platform.Config{})
	for _, name := range []string{platform.BuiltinWriter, "planner"} {
		if err := p.CheckAgentName(tenant, name); err != nil {
			t.Fatalf("@%s is refused: %v", name, err)
		}
		if _, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{Name: name, Provider: "offline", Model: "offline", Description: "Ours", SystemPrompt: "Ours."}, "ada"); err != nil {
			t.Fatal(err)
		}
	}
	// The names the platform does its own work under stay its own.
	for _, name := range []string{platform.BuiltinEntry, platform.BuiltinBuilder, platform.BuiltinApprover, platform.BuiltinHousekeeper, platform.BuiltinSkillRunner} {
		if err := p.CheckAgentName(tenant, name); !errors.Is(err, platform.ErrNameTaken) {
			t.Fatalf("@%s may be taken: %v", name, err)
		}
	}
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "Good morning"})
	if err != nil || !slices.Contains([]string{platform.BuiltinWriter, "planner"}, v.Agent) {
		t.Fatalf("a message that names nobody came to %q, %v", v.Agent, err)
	}
	if got := directory(t, p); !slices.Equal(got, []string{"planner", platform.BuiltinWriter}) {
		t.Fatalf("the workspace has %v", got)
	}
	mine, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.PlatformAgents(t.Context(), tenant, []wire.Revision{mine}); len(got) != 0 {
		t.Fatalf("the workspace's own writer is taken for the platform's: %v", got)
	}
	if r := p.PackageRevision(mine); r.Spec.Package != nil || r.Package != nil || r.UpdateAvailable {
		t.Fatalf("the workspace's own writer reads as a package's: %+v", r)
	}
	if err := p.RetireAgent(t.Context(), installer, platform.BuiltinWriter, 0); err != nil {
		t.Fatalf("the workspace may not retire its own writer: %v", err)
	}
}

// A deployment may start every workspace with the coordinator and what is
// recommended with it. The rest waits to be asked for, and what a workspace
// removes stays removed.
func TestAPreinstalledWorkspaceKeepsWhatItRemovesAway(t *testing.T) {
	p := shipping(t, platform.Config{PreinstallBuiltins: true})
	started := []string{platform.BuiltinApprover, platform.BuiltinHousekeeper, platform.BuiltinEntry}
	if got := directory(t, p); !slices.Equal(got, started) {
		t.Fatalf("a new workspace has %v", got)
	}
	if out, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, false); err != nil || len(out.Retired) != len(started) {
		t.Fatalf("remove = %+v, %v", out, err)
	}
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	if got := directory(t, p); len(got) != 0 {
		t.Fatalf("ensuring restored %v", got)
	}
}

// A workspace needs one agent, the coordinator, and takes the others by name
// as it wants them. Each says which part it plays, and one it takes back
// leaves the rest as they are.
func TestAgentsAreTakenOneAtATime(t *testing.T) {
	p := shipping(t, platform.Config{})
	parts := map[string][]string{}
	for _, a := range pkgOf(t, p, "built-in").Agents {
		parts[a.Part] = append(parts[a.Part], a.Name)
	}
	if !slices.Equal(parts[platform.PartCoordinator], []string{platform.BuiltinEntry}) ||
		!slices.Equal(parts[platform.PartRecommended], []string{platform.BuiltinApprover, platform.BuiltinHousekeeper}) ||
		!slices.Equal(parts[platform.PartOptional], coreAgents) {
		t.Fatalf("parts = %v", parts)
	}

	out, err := p.InstallPackage(t.Context(), installer, "built-in", platform.BuiltinEntry)
	if err != nil || !slices.Equal(out.Added, []string{platform.BuiltinEntry}) || !out.Package.Installed || len(out.Package.Missing) != len(allAgents)-1 {
		t.Fatalf("the coordinator alone = %+v, %v", out, err)
	}
	if got := directory(t, p); !slices.Equal(got, []string{platform.BuiltinEntry}) {
		t.Fatalf("the workspace has %v", got)
	}
	// By any name each has had. One the workspace has is left as it is.
	// The code agent comes with the reviewers it calls.
	reviewers := []string{platform.BuiltinSecurityReviewer, platform.BuiltinArchitectReviewer, platform.BuiltinQAReviewer}
	out, err = p.InstallPackage(t.Context(), installer, "built-in", "@coder", "humagen-writer", platform.BuiltinEntry)
	if err != nil || !slices.Equal(out.Added, append([]string{platform.BuiltinWriter, platform.BuiltinCoder}, reviewers...)) {
		t.Fatalf("two more = %+v, %v", out, err)
	}
	entry, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinEntry, 0)
	if err != nil || !slices.Contains(entry.Spec.Access.Spawn, platform.BuiltinWriter) || !slices.Contains(entry.Spec.Access.Spawn, platform.BuiltinCoder) {
		t.Fatalf("the coordinator may call %v, %v", entry.Spec.Access.Spawn, err)
	}

	// One it calls may still go: it is called no more, and the code agent
	// goes on without it.
	gone, err := p.RemovePackage(t.Context(), installer, "built-in", false, platform.BuiltinWriter, platform.BuiltinQAReviewer)
	if err != nil || !slices.Equal(gone.Retired, []string{platform.BuiltinWriter, platform.BuiltinQAReviewer}) || !gone.Package.Installed {
		t.Fatalf("remove one = %+v, %v", gone, err)
	}
	left := []string{platform.BuiltinArchitectReviewer, platform.BuiltinCoder, platform.BuiltinEntry, platform.BuiltinSecurityReviewer}
	if got := directory(t, p); !slices.Equal(got, left) {
		t.Fatalf("after removing two: %v", got)
	}
	coder, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinCoder, 0)
	if err != nil || !slices.Equal(slices.Sorted(slices.Values(coder.Spec.Access.Spawn)), slices.Sorted(slices.Values(reviewers[:2]))) || coder.CreatedBy != "platform" {
		t.Fatalf("the code agent may call %v, %v", coder.Spec.Access.Spawn, err)
	}
	if entry, err = p.Agents.Get(t.Context(), tenant, platform.BuiltinEntry, 0); err != nil || slices.Contains(entry.Spec.Access.Spawn, platform.BuiltinWriter) || !slices.Contains(entry.Spec.Access.Spawn, platform.BuiltinCoder) {
		t.Fatalf("the coordinator still calls the writer: %v, %v", entry.Spec.Access.Spawn, err)
	}

	// A name Built-in does not have, and one that is the workspace's own,
	// refuse the whole request.
	if _, err := p.InstallPackage(t.Context(), installer, "built-in", platform.BuiltinAnalyst, "poet"); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("an agent nobody ships = %v", err)
	}
	if _, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{Name: platform.BuiltinAnalyst, Provider: "offline", Model: "offline", SystemPrompt: "Ours."}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.InstallPackage(t.Context(), installer, "built-in", platform.BuiltinSkillRunner, platform.BuiltinAnalyst); !errors.Is(err, platform.ErrStoreConflict) || !strings.Contains(err.Error(), "@"+platform.BuiltinAnalyst) {
		t.Fatalf("a taken name = %v", err)
	}
	if got := directory(t, p); !slices.Equal(got, slices.Sorted(slices.Values(append(left, platform.BuiltinAnalyst)))) {
		t.Fatalf("a refused request added something: %v", got)
	}
}

// Installing Built-in adds exactly its agents, as platform revisions on the
// package's current version; installing again adds nothing.
func TestInstallingAddsExactlyItsAgents(t *testing.T) {
	p := shipping(t, platform.Config{})
	core, err := p.InstallPackage(t.Context(), installer, platform.BuiltinPackage)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(core.Added, allAgents) || !core.Package.Installed || len(core.Package.Missing) != 0 {
		t.Fatalf("install core = %+v", core)
	}
	want := slices.Sorted(slices.Values(allAgents))
	if got := directory(t, p); !slices.Equal(got, want) {
		t.Fatalf("after core: %v, want %v", got, want)
	}
	revs := map[string]int{}
	for _, a := range core.Package.Agents {
		r, err := p.Agents.Get(t.Context(), tenant, a.Name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if r.CreatedBy != "platform" || r.Spec.Package == nil || r.Spec.Package.Name != core.Package.Name || !strings.HasPrefix(r.Spec.Package.Version, "sha256:") || !a.Installed || a.Customized {
			t.Fatalf("%s = %+v, %+v", a.Name, r, a)
		}
		revs[a.Name] = r.Rev
	}
	// The code agent brings in the review specialists.
	cr, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinCoder, 0)
	if got := slices.Sorted(slices.Values(cr.Spec.Access.Spawn)); !slices.Equal(got, slices.Sorted(slices.Values(reviewAgents[1:4]))) {
		t.Fatalf("the code agent's spawn = %v", got)
	}
	// Every installed agent may take work, including an event handler.
	entry, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinEntry, 0)
	for _, name := range coreAgents {
		if !slices.Contains(entry.Spec.Access.Spawn, name) {
			t.Fatalf("the entry agent may not call %s: %v", name, entry.Spec.Access.Spawn)
		}
	}
	// A name an older script knows it by is the same package.
	again, err := p.InstallPackage(t.Context(), installer, "core")
	if err != nil || len(again.Added) != 0 || !again.Package.Installed {
		t.Fatalf("install again = %+v, %v", again, err)
	}
	for name, rev := range revs {
		if r, _ := p.Agents.Get(t.Context(), tenant, name, 0); r.Rev != rev {
			t.Fatalf("installing again revised %s: %d, was %d", name, r.Rev, rev)
		}
	}
	// The install that added something is audited, once.
	records, err := p.AuditRecords(installer, audit.Query{Resource: "agent_package", From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("audit = %+v", records)
	}
	for _, r := range records {
		if r.Action != "agent.package.install" || r.Actor != installer.Subject || r.Outcome != audit.Succeeded {
			t.Fatalf("audit record = %+v", r)
		}
	}
}

// Removing retires a package's agents: the directory no longer lists them,
// their history reads as before, and installing again brings them back.
func TestRemovingAPackageRetiresItsAgentsAndInstallingAgainRestoresThem(t *testing.T) {
	p := shipping(t, platform.Config{})
	install(t, p, tenant, platform.BuiltinPackage)
	writer, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	if err != nil {
		t.Fatal(err)
	}
	removed, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(removed.Retired, allAgents) || len(removed.Customized) != 0 || removed.Package.Installed || !slices.Equal(removed.Package.Missing, allAgents) {
		t.Fatalf("remove = %+v", removed)
	}
	if got := directory(t, p); len(got) != 0 {
		t.Fatalf("after removing: %v", got)
	}
	if _, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("the writer is still current: %v", err)
	}
	if pinned, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, writer.Rev); err != nil || pinned.Hash != writer.Hash {
		t.Fatalf("pinned revision after removal: %+v, %v", pinned, err)
	}
	if history, err := p.Agents.History(t.Context(), tenant, platform.BuiltinWriter); err != nil || len(history) == 0 {
		t.Fatalf("history after removal: %v, %v", history, err)
	}
	// Ensuring never brings a removed package back.
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	if got := directory(t, p); len(got) != 0 {
		t.Fatalf("ensuring restored %v", got)
	}
	// Removing again retires nothing.
	if again, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, false); err != nil || len(again.Retired) != 0 {
		t.Fatalf("remove again = %+v, %v", again, err)
	}
	back, err := p.InstallPackage(t.Context(), installer, platform.BuiltinPackage)
	if err != nil || !slices.Equal(back.Added, allAgents) {
		t.Fatalf("reinstall = %+v, %v", back, err)
	}
	for _, name := range []string{platform.BuiltinWriter, platform.BuiltinAnalyst} {
		r, err := p.Agents.Get(t.Context(), tenant, name, 0)
		if err != nil || r.CreatedBy != "platform" || r.Spec.Package == nil || name == platform.BuiltinWriter && *r.Spec.Package != *writer.Spec.Package {
			t.Fatalf("%s after reinstall = %+v, %v", name, r, err)
		}
	}
	// Its versions continue: the revision it was at is still its own.
	if r, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0); r.Rev < writer.Rev || !r.Spec.SameContent(writer.Spec) {
		t.Fatalf("writer after reinstall = %+v", r)
	}
}

// An agent someone changed is retired only when the removal is forced, and
// the removal says so; installing again starts it from the package's base.
func TestRemovingACustomizedAgentTakesForce(t *testing.T) {
	p := shipping(t, platform.Config{})
	install(t, p, tenant, platform.BuiltinPackage)
	base, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	custom := base.Spec.Clone()
	custom.SystemPrompt = "Write in the house style."
	if _, err := p.Agents.Revise(t.Context(), tenant, custom, base.Rev, "ana"); err != nil {
		t.Fatal(err)
	}
	if a := storePackage(t, p, platform.BuiltinPackage).Agents[1]; !a.Customized || !a.Installed {
		t.Fatalf("customized writer reads %+v", a)
	}
	_, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, false)
	if !errors.Is(err, platform.ErrStoreConflict) || !strings.Contains(err.Error(), "@writer has changes made in this workspace") {
		t.Fatalf("unforced removal = %v", err)
	}
	if got := directory(t, p); !slices.Contains(got, platform.BuiltinWriter) || !slices.Contains(got, platform.BuiltinAnalyst) {
		t.Fatalf("a refused removal retired something: %v", got)
	}
	removed, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, true)
	if err != nil || !slices.Equal(removed.Retired, allAgents) || !slices.Equal(removed.Customized, []string{platform.BuiltinWriter}) {
		t.Fatalf("forced removal = %+v, %v", removed, err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	r, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	if r.CreatedBy != "platform" || !r.Spec.SameContent(base.Spec) {
		t.Fatalf("reinstalled writer = %+v", r)
	}
	// The workspace's changes are still in its history.
	history, _ := p.Agents.History(t.Context(), tenant, platform.BuiltinWriter)
	if !slices.ContainsFunc(history, func(h wire.Revision) bool { return h.Spec.SystemPrompt == custom.SystemPrompt }) {
		t.Fatal("the customization left the history")
	}
}

// A workspace that has every agent keeps them: ensuring keeps them current
// and Built-in reads as installed.
func TestAWorkspaceWithEveryAgentKeepsThem(t *testing.T) {
	p := shipping(t, platform.Config{})
	install(t, p, tenant, platform.BuiltinPackage)
	writer, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	older := writer.Spec.Clone()
	older.Package.Version = "sha256:previous"
	older.SystemPrompt = "An earlier package prompt."
	if _, err := p.Agents.Revise(t.Context(), tenant, older, writer.Rev, "platform"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
			t.Fatal(err)
		}
	}
	if got := directory(t, p); len(got) != 10 {
		t.Fatalf("directory = %v", got)
	}
	upgraded, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinWriter, 0)
	if !upgraded.Spec.SameContent(writer.Spec) || *upgraded.Spec.Package != *writer.Spec.Package {
		t.Fatalf("an installed agent was not kept current: %+v", upgraded)
	}
	if pkg := storePackage(t, p, platform.BuiltinPackage); !pkg.Installed || len(pkg.Missing) != 0 {
		t.Fatalf("core = %+v", pkg)
	}
}

// A package one of whose agents was retired reads as installed with that
// agent missing, and installing again restores only it.
func TestInstallingRestoresAPartlyRemovedPackage(t *testing.T) {
	p := shipping(t, platform.Config{})
	install(t, p, tenant, platform.BuiltinPackage)
	qa, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinQAReviewer, 0)
	if err := p.Agents.Delete(t.Context(), tenant, platform.BuiltinQAReviewer, qa.Rev); err != nil {
		t.Fatal(err)
	}
	pkg := storePackage(t, p, platform.BuiltinPackage)
	if !pkg.Installed || !slices.Equal(pkg.Missing, []string{platform.BuiltinQAReviewer}) {
		t.Fatalf("partly removed = %+v", pkg)
	}
	out, err := p.InstallPackage(t.Context(), installer, platform.BuiltinPackage)
	if err != nil || !slices.Equal(out.Added, []string{platform.BuiltinQAReviewer}) || len(out.Package.Missing) != 0 {
		t.Fatalf("restore = %+v, %v", out, err)
	}
}

// Installing and removing take agents:write. A name one of the workspace's
// own agents or a person holds stays theirs: the rest is installed beside it,
// and it is never retired.
func TestTheStoreKeepsToPermissionsAndNamesTheWorkspaceOwns(t *testing.T) {
	p := shipping(t, platform.Config{})
	reader := auth.Principal{Tenant: tenant, Subject: "rae", Scopes: []auth.Permission{auth.AgentsRead}}
	if _, err := p.InstallPackage(t.Context(), reader, platform.BuiltinPackage); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("a reader installed: %v", err)
	}
	if _, err := p.RemovePackage(t.Context(), reader, platform.BuiltinPackage, true); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("a reader removed: %v", err)
	}
	for _, name := range []string{"", "humagen", "nope"} {
		if _, err := p.InstallPackage(t.Context(), installer, name); !errors.Is(err, wire.ErrNotFound) {
			t.Fatalf("install %s = %v", name, err)
		}
	}
	mine, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{Name: platform.BuiltinCoder, Provider: "offline", Model: "offline", SystemPrompt: "Our own reviewer."}, "ada")
	if err != nil {
		t.Fatal(err)
	}
	pkg := storePackage(t, p, platform.BuiltinPackage)
	if pkg.Installed || !pkg.Agents[3].Taken || slices.Contains(pkg.Missing, platform.BuiltinCoder) {
		t.Fatalf("a taken name reads %+v", pkg)
	}
	// Someone has gone by @writer since before the platform had an agent of
	// that name: a tag must name one of them.
	if p.People, err = people.Open(nil); err != nil {
		t.Fatal(err)
	}
	if who, err := p.People.Seen(tenant, people.Sighting{Subject: "wren", Name: "Writer", Source: people.SignIn}, time.Now()); err != nil || who.Handle != platform.BuiltinWriter {
		t.Fatalf("a person's handle = %+v, %v", who, err)
	}
	rest := slices.DeleteFunc(slices.Clone(allAgents), func(n string) bool { return n == platform.BuiltinCoder || n == platform.BuiltinWriter })
	out, err := p.InstallPackage(t.Context(), installer, platform.BuiltinPackage)
	if err != nil || !slices.Equal(out.Added, rest) || !out.Package.Installed || len(out.Package.Missing) != 0 || !out.Package.Agents[1].Taken || !out.Package.Agents[3].Taken {
		t.Fatalf("install beside taken names = %+v, %v", out, err)
	}
	if out, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, true); err != nil || !slices.Equal(out.Retired, rest) {
		t.Fatalf("remove beside a taken name = %+v, %v", out, err)
	}
	if got, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinCoder, 0); err != nil || got.Hash != mine.Hash {
		t.Fatalf("the workspace's own agent changed: %+v, %v", got, err)
	}
	// Ensuring leaves it alone too.
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	// A server that ships no agents of its own offers no package.
	bare, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bare.Close() })
	if all, err := bare.StorePackages(t.Context(), tenant); err != nil || len(all) != 0 {
		t.Fatalf("bare store = %+v, %v", all, err)
	}
	if _, err := bare.InstallPackage(t.Context(), installer, platform.BuiltinPackage); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("bare install = %v", err)
	}
}

// A run for one of the platform's agents that the workspace has not installed
// is refused saying what to install, and a schedule's refusal
// reaches a person as an alert.
func TestAStoreAgentNotInstalledIsRefusedSayingWhatToInstall(t *testing.T) {
	p := shipping(t, platform.Config{})
	_, err := p.Invoke(t.Context(), wire.NewEvent(wire.Raise{ID: "ask-writer", Tenant: tenant, Agent: platform.BuiltinWriter, Origin: "api", Text: "Write a report"}))
	if !errors.Is(err, platform.ErrNotAvailable) || !strings.Contains(err.Error(), "@writer is not installed: add it from the Agent Store") {
		t.Fatalf("a run for an uninstalled writer = %v", err)
	}
	_, err = p.Invoke(t.Context(), wire.NewEvent(wire.Raise{ID: "scheduled", Tenant: tenant, Agent: platform.BuiltinAnalyst, Origin: "cron", At: time.Now(), Text: "Recap", Context: map[string]string{wire.MetaCronSchedule: "weekly-recap"}}))
	if !errors.Is(err, platform.ErrNotAvailable) {
		t.Fatalf("a scheduled run for an uninstalled analyst = %v", err)
	}
	all, err := p.Alerts.Alerts(tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all, func(a alerts.Alert) bool {
		return strings.Contains(a.Title, "weekly-recap could not start: @analyst is not installed: add it from the Agent Store")
	}) {
		t.Fatalf("no alert says what to install: %+v", all)
	}
	if why := p.NotInstalled(t.Context(), tenant, "humagen-analyst"); !strings.Contains(why, "add it from the Agent Store") {
		t.Fatalf("an old handle = %q", why)
	}
	if why := p.NotInstalled(t.Context(), tenant, "someone-else"); why != "" {
		t.Fatalf("an agent nobody ships = %q", why)
	}
	// An eval of one says the same, and starts nothing.
	suite := evals.Suite{Name: "writer-checks", Target: evals.Agent, Subject: platform.BuiltinWriter, Cases: []evals.Case{{ID: "c1", Input: "hello", Checks: []evals.Check{{Kind: evals.Contains, Value: "offline"}}}}}
	if err := p.Evals.Put(tenant, suite, false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.StartEval(t.Context(), tenant, suite.Name, "ada"); !errors.Is(err, wire.ErrNotFound) || !strings.Contains(err.Error(), "add it from the Agent Store") {
		t.Fatalf("an eval of an uninstalled writer = %v", err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	if why := p.NotInstalled(t.Context(), tenant, platform.BuiltinWriter); why != "" {
		t.Fatalf("an installed writer = %q", why)
	}
}

// A message that mentions one of the store's agents the workspace has not
// installed says which package to install, where a name nobody goes by
// otherwise names no one. The agent tool says the same of a call to one, and
// both work once the package is installed.
func TestAMentionOrACallOfAnUninstalledStoreAgentSaysWhatToInstall(t *testing.T) {
	p := shipping(t, platform.Config{})
	const hint = "@writer is not installed: add it from the Agent Store"
	first := startThread(t, p, operator, platform.ThreadInput{Text: "@writer draft the launch plan, with @nobody-here"})
	var told, noOne bool
	for _, mn := range first.Refused {
		told = told || mn.Name == platform.BuiltinWriter && strings.Contains(mn.Refused, hint)
		noOne = noOne || mn.Name == "nobody-here" && mn.Refused == threads.NoOne("nobody-here").Refused
	}
	if !told || !noOne {
		t.Fatalf("the mentions came to %+v", first.Refused)
	}
	for _, r := range first.Runs {
		if r.Agent == platform.BuiltinWriter {
			t.Fatalf("an uninstalled writer answered: %+v", r)
		}
	}

	install(t, p, tenant, platform.BuiltinPackage)
	if err := p.Agents.Delete(t.Context(), tenant, platform.BuiltinWriter, 1); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	asked, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "api-entry", Agent: platform.BuiltinEntry, Text: "Plan the launch"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Call(t.Context(), tenant, asked.ID, call.Request{Key: "writer", Agent: platform.BuiltinWriter, Text: "Draft the plan", Mode: call.Subagent})
	if !errors.Is(err, platform.ErrNotAvailable) || !strings.Contains(err.Error(), hint) {
		t.Fatalf("a call to an uninstalled writer = %v", err)
	}

	install(t, p, tenant, platform.BuiltinPackage)
	again := startThread(t, p, operator, platform.ThreadInput{Text: "@writer draft the launch plan"})
	for _, mn := range again.Refused {
		if mn.Name == platform.BuiltinWriter {
			t.Fatalf("an installed writer was refused: %+v", mn)
		}
	}
	if _, err := p.Call(t.Context(), tenant, asked.ID, call.Request{Key: "writer", Agent: platform.BuiltinWriter, Text: "Draft the plan", Mode: call.Subagent}); err != nil && strings.Contains(err.Error(), "not installed") {
		t.Fatalf("a call to an installed writer = %v", err)
	}
}

// Before a package is installed, its listing says what each of its agents
// is granted: the model, the tools, the connectors those tools need and the
// agents it may call, read from the spec the package ships.
func TestTheStoreSaysWhatEachAgentIsGrantedBeforeInstall(t *testing.T) {
	p := shipping(t, platform.Config{})
	core := storePackage(t, p, platform.BuiltinPackage)
	if core.Installed || len(core.Agents) != len(allAgents) {
		t.Fatalf("core = %+v", core)
	}
	for _, a := range core.Agents {
		if !slices.Contains(reviewAgents, a.Name) {
			continue
		}
		if a.Installed || a.Provider != "offline" || a.Model != "offline" || a.Fallbacks == nil || len(a.Fallbacks) != 0 {
			t.Errorf("%s runs on %s/%s with %v", a.Name, a.Provider, a.Model, a.Fallbacks)
		}
		granted := []string{platform.ToolFileRead, platform.ToolFileList, "github_read_context", "github_read_file"}
		if a.Name == platform.BuiltinCoder {
			// The code agent writes, and leads reviews: it looks up public
			// facts on the web, may turn a reply into a review, and load a
			// skill.
			writes := []string{platform.ToolShell, platform.ToolFileWrite, platform.ToolPublish, platform.ToolGitHubDraft, platform.ToolGitHubPushPR, "github_workflow_status", platform.ToolGitHubCILog, platform.ToolGitHubRerunCI}
			granted = append(append(append(writes, granted...), platform.WebTools()...), platform.ToolStartReview, platform.ToolSubmitReview, platform.ToolUseSkill)
		}
		if !slices.Equal(a.Tools, granted) {
			t.Errorf("%s tools = %v, want %v", a.Name, a.Tools, granted)
		}
		if !slices.Equal(a.Connectors, []string{"github"}) || a.ToolServers == nil || len(a.ToolServers) != 0 {
			t.Errorf("%s needs %v and %v", a.Name, a.Connectors, a.ToolServers)
		}
		want := []string{}
		if a.Name == platform.BuiltinCoder {
			want = []string{platform.BuiltinSecurityReviewer, platform.BuiltinArchitectReviewer, platform.BuiltinQAReviewer}
		}
		if len(a.ToolEffects) != len(a.Tools) || a.ToolEffects[platform.ToolFileRead] != platform.ToolReads || a.ToolEffects["github_read_file"] != platform.ToolReads {
			t.Errorf("%s says its tools do %v", a.Name, a.ToolEffects)
		}
		if e := a.ToolEffects; a.Name == platform.BuiltinCoder &&
			(e[platform.ToolShell] != platform.ToolDestructive || e[platform.ToolGitHubPushPR] != platform.ToolDestructive || e[platform.ToolFileWrite] != platform.ToolWrites || e[platform.ToolUseSkill] != platform.ToolWrites) {
			t.Errorf("coder says its tools do %v", e)
		}
		if a.Access.Spawn == nil || !slices.Equal(a.Access.Spawn, want) {
			t.Errorf("%s may call %v, want %v", a.Name, a.Access.Spawn, want)
		}
	}
	// The writer's tools act through no connection: its files, and the
	// public web.
	writer := core.Agents[1]
	if writer.Name != platform.BuiltinWriter || !slices.Equal(writer.Tools, append(platform.FileTools(), platform.WebTools()...)) || len(writer.Connectors) != 0 || len(writer.Access.Spawn) != 0 {
		t.Fatalf("writer = %+v", writer)
	}
	// It is the package's spec, not the workspace's: a change made to an
	// installed agent does not change what the store says the package grants.
	install(t, p, tenant, "core")
	have, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinQAReviewer, 0)
	if err != nil {
		t.Fatal(err)
	}
	spec := have.Spec.Clone()
	spec.Tools = []string{platform.ToolFileRead}
	if _, err := p.Agents.Revise(t.Context(), tenant, spec, have.Rev, "ada"); err != nil {
		t.Fatal(err)
	}
	for _, a := range storePackage(t, p, platform.BuiltinPackage).Agents {
		if a.Name == platform.BuiltinQAReviewer && (!a.Customized || len(a.Tools) != 4) {
			t.Fatalf("a changed agent's listing = %+v", a)
		}
	}
}

// oldReview makes a workspace as it was when Review was a package of its own:
// code-reviewer, its specialists and the skill runner, and nothing that writes.
func oldReview(t *testing.T, p *platform.Platform) []string {
	t.Helper()
	have := append([]string{platform.BuiltinCodeReviewer}, reviewAgents[1:]...)
	for _, name := range have {
		spec := wire.AgentSpec{Name: name, Provider: "offline", Model: "offline", SystemPrompt: "As it shipped.", Package: &wire.PackageBase{Name: "humagen/review", Version: "sha256:before"}}
		if _, err := p.Agents.Create(t.Context(), tenant, spec, "platform"); err != nil {
			t.Fatal(err)
		}
	}
	return have
}

// A workspace that installed Review before it became part of Built-in keeps
// its agents, code-reviewer among them, moved to Built-in and as read-only as they
// were. It is given no agent it did not ask for, the one that writes least of
// all, and an agent someone changed is left as it is.
func TestAWorkspaceWithTheOldReviewPackKeepsJustItsAgents(t *testing.T) {
	p := shipping(t, platform.Config{})
	have := oldReview(t, p)
	qa, _ := p.Agents.Get(t.Context(), tenant, platform.BuiltinQAReviewer, 0)
	custom := qa.Spec.Clone()
	custom.SystemPrompt = "Our own checklist."
	mine, err := p.Agents.Revise(t.Context(), tenant, custom, qa.Rev, "ada")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	pkg := storePackage(t, p, platform.BuiltinPackage)
	rest := append(append([]string{platform.BuiltinEntry}, workAgents...), platform.BuiltinCoder, platform.BuiltinApprover, platform.BuiltinHousekeeper)
	if !pkg.Installed || !slices.Equal(pkg.Missing, rest) {
		t.Fatalf("core = installed %v, missing %v", pkg.Installed, pkg.Missing)
	}
	for _, name := range have {
		r, err := p.Agents.Get(t.Context(), tenant, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if name == platform.BuiltinQAReviewer {
			if r.Rev != mine.Rev || r.Spec.SystemPrompt != custom.SystemPrompt {
				t.Fatalf("a changed agent was rewritten: %+v", r)
			}
			continue
		}
		if r.Spec.Package.Name != platform.BuiltinPackage || r.Spec.Package.Version == "sha256:before" || r.Spec.SystemPrompt == "As it shipped." {
			t.Fatalf("%s was not kept current: %+v", name, r.Spec)
		}
		for _, tool := range []string{platform.ToolShell, platform.ToolFileWrite, platform.ToolPublish, platform.ToolGitHubDraft, platform.ToolGitHubPushPR} {
			if slices.Contains(r.Spec.Tools, tool) {
				t.Errorf("%s was given %s", name, tool)
			}
		}
	}
	// The rest come only when someone installs them, beside code-reviewer.
	out, err := p.InstallPackage(t.Context(), installer, "core")
	if err != nil || !slices.Equal(out.Added, rest) || len(out.Package.Missing) != 0 {
		t.Fatalf("install the rest = %+v, %v", out, err)
	}
	if _, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinCodeReviewer, 0); err != nil {
		t.Fatalf("installing the rest took code-reviewer away: %v", err)
	}
	// Removing Built-in retires it too, and nothing brings it back: the code
	// agent does its work, and whoever asks for it is told so.
	removed, err := p.RemovePackage(t.Context(), installer, platform.BuiltinPackage, true)
	if err != nil || !slices.Contains(removed.Retired, platform.BuiltinCodeReviewer) {
		t.Fatalf("remove = %+v, %v", removed, err)
	}
	why := p.NotInstalled(t.Context(), tenant, platform.BuiltinCodeReviewer)
	if !strings.Contains(why, "@coder reviews code now; @coder is not installed: add it from the Agent Store") {
		t.Fatalf("code-reviewer is not installed: %q", why)
	}
	back, err := p.InstallPackage(t.Context(), installer, "core")
	if err != nil || !slices.Equal(back.Added, allAgents) {
		t.Fatalf("install again = %+v, %v", back, err)
	}
	if why := p.NotInstalled(t.Context(), tenant, platform.BuiltinCodeReviewer); why != "@code-reviewer is not installed: @coder reviews code now" {
		t.Fatalf("with the code agent installed: %q", why)
	}
}

// The names of the packages Built-in took in still install it, since scripts and
// links hold them. Removing by one is refused: it would retire far more than
// the person named.
func TestAnOldPackNameInstallsBuiltinAndRemovesNothing(t *testing.T) {
	for _, name := range []string{"core", "humagen/core", "review", "humagen/review", "code", "humagen/code"} {
		p := shipping(t, platform.Config{})
		out, err := p.InstallPackage(t.Context(), installer, name)
		if err != nil || out.Package.Name != platform.BuiltinPackage || !slices.Equal(out.Added, allAgents) {
			t.Fatalf("install %s = %+v, %v", name, out, err)
		}
		_, err = p.RemovePackage(t.Context(), installer, name, true)
		if !errors.Is(err, platform.ErrStoreConflict) || !strings.Contains(err.Error(), "part of Built-in now") || !strings.Contains(err.Error(), "remove built-in to do so") {
			t.Fatalf("remove %s = %v", name, err)
		}
		if pkg := storePackage(t, p, platform.BuiltinPackage); len(pkg.Missing) != 0 {
			t.Fatalf("remove %s retired %v", name, pkg.Missing)
		}
	}
}

// Each of the platform's agents says what it is for when it is not installed.
func TestEachMissingAgentSaysWhatInstallingGives(t *testing.T) {
	p := shipping(t, platform.Config{})
	for _, name := range allAgents {
		if why := p.NotInstalled(t.Context(), tenant, name); !strings.Contains(why, "add it from the Agent Store to ") {
			t.Errorf("%s: %q", name, why)
		}
	}
}

// pkgOf is a package as the workspace has it.
func pkgOf(t *testing.T, p *platform.Platform, name string) platform.StorePackage {
	t.Helper()
	all, err := p.StorePackages(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range all {
		if pkg.Name == name {
			return pkg
		}
	}
	t.Fatalf("there is no package %s", name)
	return platform.StorePackage{}
}
