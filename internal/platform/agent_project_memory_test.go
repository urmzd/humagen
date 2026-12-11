package platform_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/runs"
)

// An agent's notes in a project are sent to its turns there, ahead of what
// it keeps across the workspace, and to none of its turns anywhere else.
func TestAnAgentsNotesInAProjectAreSentThereNearestFirst(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	const here, everywhere = "In Field, invoices are called bills.", "Answer in plain words."
	if _, err := p.Memory.Add(tenant, memory.AgentOwnerIn("Field", "lead"), here, memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Memory.Add(tenant, "lead", everywhere, memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	turn := func(id, project string) string {
		t.Helper()
		r, err := p.Converse(ctx, tenant, platform.Turn{ID: id, Agent: "lead", Text: "Hello", Project: project})
		if err != nil {
			t.Fatal(err)
		}
		return wire.TextOf(await(t, p, r.ID, runs.Completed).Tag())
	}
	got := turn("in-field", "Field")
	if !strings.Contains(got, here) || !strings.Contains(got, everywhere) || strings.Index(got, here) > strings.Index(got, everywhere) {
		t.Fatalf("a turn in Field: %q", got)
	}
	if !strings.Contains(got, "What you remember from earlier conversations in Field engineering:") {
		t.Fatalf("the project's notes are not headed by the project: %q", got)
	}
	for _, elsewhere := range []string{"Initech", ""} {
		if got := turn("in-"+elsewhere+"-x", elsewhere); strings.Contains(got, here) || !strings.Contains(got, everywhere) {
			t.Fatalf("a turn in %q: %q", elsewhere, got)
		}
	}
}

// A run in a project changes its agent's notes there; what the agent keeps
// across the workspace is beside them, read only.
func TestARunsAgentMemoryIsWhereTheRunIsFiled(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	who := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "filed", Agent: "lead", Text: "Hello", Project: "Field", Actor: platform.ActorOf(who)})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, r.ID, runs.Completed)
	var own, wide *drive.Mount
	for _, m := range p.MemoryMounts(run) {
		if m.Tree.Kind != drive.AgentKind {
			continue
		}
		switch m.Tree.Project {
		case "Field":
			own = &m
		case "":
			wide = &m
		default:
			t.Fatalf("an agent mount in %q", m.Tree.Project)
		}
	}
	if own == nil || own.ReadOnly || own.Dir != "project/memory/lead" {
		t.Fatalf("the agent's notes where the run is filed: %+v", own)
	}
	if wide == nil || !wide.ReadOnly || wide.Dir != "project/memory/@workspace-agent/lead" {
		t.Fatalf("the agent's workspace-wide notes: %+v", wide)
	}
}

// An agent's notes in a project are read where both the agent and the
// project are: not in a project the reader does not see.
func TestAnAgentsNotesInAProjectAreReadWhereTheProjectIs(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	if !p.Seer(admin).MemoryOwner(memory.AgentOwnerIn("Initech", "lead")) {
		t.Fatal("Initech's owner does not read lead's notes there")
	}
	if p.Seer(admin).MemoryOwner(memory.AgentOwnerIn("Nowhere", "lead")) {
		t.Fatal("lead's notes in a project the workspace does not hold are read")
	}
	other := admin
	other.Tenant = "another"
	if p.Seer(other).MemoryOwner(memory.AgentOwnerIn("Initech", "lead")) {
		t.Fatal("another tenant reads lead's notes in Initech")
	}
}

// Deleting a project forgets every agent's notes in it, so a project made
// again under the name starts with none.
func TestDeletingAProjectForgetsItsAgentsNotes(t *testing.T) {
	p := start(t, call.Limits{})
	ctx := t.Context()
	if _, err := p.CreateProject(ctx, tenant, govern, platform.ProjectInput{Name: "Temp"}); err != nil {
		t.Fatal(err)
	}
	owner := memory.AgentOwnerIn("Temp", "lead")
	if _, err := p.Memory.Add(tenant, owner, "Temp's invoices are bills.", memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteProject(ctx, tenant, "Temp", govern); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(ctx, tenant, govern, platform.ProjectInput{Name: "Temp"}); err != nil {
		t.Fatal(err)
	}
	if got := notesOf(t, p.Memory, tenant, owner); len(got) != 0 {
		t.Fatalf("a project made again keeps the old one's agent notes: %+v", got)
	}
}

// Many agents' trees in a project never push the project's own tree out of
// a memory search.
func TestManyAgentTreesDoNotCrowdOutAProjectsSearch(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	for i := range 60 {
		if _, err := p.Memory.Add(tenant, memory.AgentOwnerIn("Field", fmt.Sprintf("agent%02d", i)), fmt.Sprintf("Agent %d keeps this.", i), memory.Person, memory.Approved, "ada", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Memory.Add(tenant, memory.ProjectOwner("Field"), "The quarterly zeppelin review is on Fridays.", memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	hits, err := p.SearchMemory(t.Context(), admin, "zeppelin", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hits {
		found = found || h.Tree.Kind == drive.ProjectKind && h.Tree.Project == "Field"
	}
	if !found {
		t.Fatalf("the project's note was crowded out of the search: %+v", hits)
	}
}

// Notes agents kept under a project's name that a deletion did not forget
// (it failed after the project was gone) are forgotten before a project is
// created under the name, so none reach the new project.
func TestCreatingAProjectForgetsNotesLeftUnderItsName(t *testing.T) {
	p := start(t, call.Limits{})
	owner := memory.AgentOwnerIn("Leftover", "lead")
	if _, err := p.Memory.Add(tenant, owner, "Left behind by a failed deletion.", memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), tenant, govern, platform.ProjectInput{Name: "Leftover"}); err != nil {
		t.Fatal(err)
	}
	if got := notesOf(t, p.Memory, tenant, owner); len(got) != 0 {
		t.Fatalf("a new project inherits notes left under its name: %+v", got)
	}
}

// Creating a project under a name that is taken is refused, and forgets
// nothing of the project that holds the name: its agents' notes stay.
func TestCreatingAnExistingNameKeepsItsAgentNotes(t *testing.T) {
	p := start(t, call.Limits{})
	ctx := t.Context()
	if _, err := p.CreateProject(ctx, tenant, govern, platform.ProjectInput{Name: "Keep"}); err != nil {
		t.Fatal(err)
	}
	owner := memory.AgentOwnerIn("Keep", "lead")
	if _, err := p.Memory.Add(tenant, owner, "Keep's invoices are bills.", memory.Person, memory.Approved, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(ctx, tenant, govern, platform.ProjectInput{Name: "Keep"}); err == nil {
		t.Fatal("a second project took the name")
	}
	if got := notesOf(t, p.Memory, tenant, owner); len(got) != 1 {
		t.Fatalf("a refused create forgot the existing project's agent notes: %+v", got)
	}
}

// An agent whose memory is turned off is sent none of its notes, in a
// project or across the workspace, and is given none of its own memory to
// read; the project's own notes are not its to turn off.
func TestAnAgentWhoseMemoryIsOffIsSentNoneOfIt(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	const here, everywhere, shared = "In Field, invoices are called bills.", "Answer in plain words.", "Field ships on Fridays."
	for owner, text := range map[string]string{memory.AgentOwnerIn("Field", "lead"): here, "lead": everywhere, memory.ProjectOwner("Field"): shared} {
		if _, err := p.Memory.Add(tenant, owner, text, memory.Person, memory.Approved, "ada", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Memory.SetOff(tenant, "lead", true); err != nil {
		t.Fatal(err)
	}
	who := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
	r, err := p.Converse(ctx, tenant, platform.Turn{ID: "off-in-field", Agent: "lead", Text: "Hello", Project: "Field", Actor: platform.ActorOf(who)})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, r.ID, runs.Completed)
	got := wire.TextOf(run.Tag())
	if strings.Contains(got, here) || strings.Contains(got, everywhere) || !strings.Contains(got, shared) {
		t.Fatalf("a turn of an agent whose memory is off: %q", got)
	}
	for _, m := range p.MemoryMounts(run) {
		if m.Tree.Kind == drive.AgentKind {
			t.Fatalf("an agent whose memory is off is given its memory: %+v", m)
		}
	}
	// On again, it is sent its notes.
	if err := p.Memory.SetOff(tenant, "lead", false); err != nil {
		t.Fatal(err)
	}
	r, err = p.Converse(ctx, tenant, platform.Turn{ID: "on-in-field", Agent: "lead", Text: "Hello", Project: "Field"})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire.TextOf(await(t, p, r.ID, runs.Completed).Tag()); !strings.Contains(got, here) || !strings.Contains(got, everywhere) {
		t.Fatalf("a turn of an agent whose memory is on again: %q", got)
	}
}

// A turn reached outside the workspace when its agent was granted source
// search, a tool server's tools or a person's own; one whose agent was
// granted none did not. A person's memory learns from the first only when
// they choose it (prefs.Personal.RememberFromTools).
func TestATurnThatReachedOutsideIsKnown(t *testing.T) {
	p := start(t, call.Limits{})
	ctx := t.Context()
	if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: "private-reader", Model: "offline", Provider: "offline", SystemPrompt: "Read privately.", Tools: []string{platform.ToolSourceSearch}}, "ada"); err != nil {
		t.Fatal(err)
	}
	for agent, outside := range map[string]bool{"lead": false, "private-reader": true, "ghost": true} {
		run := runs.Run{Tenant: tenant, Agent: agent}
		if got := p.UsedOutsideTools(ctx, run); got != outside {
			t.Errorf("%s: reached outside = %v, want %v", agent, got, outside)
		}
	}
}
