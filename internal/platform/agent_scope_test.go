package platform_test

import (
	"errors"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestAgentScopeCoordinatorDelegatesInAssignedSession(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{say("Ready."), agentCall("ask-ops", "ops", "Check deploy", "Why did the deploy fail?"), say("Fixed.")}, map[string][][]sdktypes.Delta{"ops": {say("Deployment fixed.")}})
	p := stageEntry(t, c)
	field(t, p)
	ctx := t.Context()
	v, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	if err := p.SetAgentScope(ctx, admin, "ops", "Field", projects.AgentScope{Kind: "session", Session: v.ID}, false); err != nil {
		t.Fatal(err)
	}
	if err := p.Available(tenant, "Field", "ops"); !errors.Is(err, platform.ErrNotAvailable) {
		t.Fatalf("available to another root: %v", err)
	}
	if _, err := p.PostMessage(ctx, admin, v.ID, platform.MessageInput{Text: "Why did the deploy fail?"}); err != nil {
		t.Fatal(err)
	}
	answer := answers(t, p, v.ID, 2)[1]
	child := called(t, p, answer.ID, "ops", runs.Completed)
	if child.Project != "Field" || answer.Agent != platform.BuiltinEntry {
		t.Fatal("incorrect coordinator or project")
	}
	for _, m := range p.MemoryMounts(child) {
		if !m.ReadOnly {
			t.Fatalf("temporary assignment can write %v", m)
		}
	}
	if sent := c.requests(platform.BuiltinEntry); len(sent) < 2 || !strings.Contains(sent[1], "@ops (matched deploy") {
		t.Fatalf("no session specialist: %v", sent)
	}
	if err := p.SetAgentScope(ctx, admin, "ops", "Field", projects.AgentScope{Kind: "project"}, true); err != nil {
		t.Fatal(err)
	}
	if err := p.Available(tenant, "Field", "ops"); err != nil {
		t.Fatal(err)
	}
}

func TestAgentScopePromotionLeavesNotesInTheirProject(t *testing.T) {
	p := withMemoryAgent(t)
	field(t, p)
	if err := p.SetAgentScope(t.Context(), admin, "lead", "Field", projects.AgentScope{Kind: "project"}, false); err != nil {
		t.Fatal(err)
	}
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "scoped-learning", Agent: "lead", Project: "Field", Text: "Plan the launch"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, first.ID, runs.Completed)
	own := memory.AgentOwnerIn("Field", "lead")
	eventually(t, "specialist notes in Field", func() bool { notes, err := p.Memory.List(tenant, own); return err == nil && len(notes) > 0 })
	if err := p.SetAgentScope(t.Context(), admin, "lead", "~", projects.AgentScope{Kind: "workspace"}, true); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"lead", memory.ProjectOwner("Field"), memory.AgentOwnerIn("Initech", "lead")} {
		if notes, err := p.Memory.List(tenant, owner); err != nil || len(notes) > 0 {
			t.Fatalf("notes copied to %s: %v, %v", owner, notes, err)
		}
	}
	if notes, err := p.Memory.List(tenant, own); err != nil || len(notes) == 0 {
		t.Fatalf("lost original notes: %v", err)
	}
}

// A side thread goes on from its session with the agents the session has,
// one assigned to that session included, and with nobody assigned to it
// alone, which the others could not tell.
func TestASideThreadHasTheAgentsAssignedToItsSession(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{
		say("Ready."),
		agentCall("ask-ops", "ops", "Check deploy", "Why did the deploy fail?"), say("Fixed."),
	}, map[string][][]sdktypes.Delta{"ops": {say("Deployment fixed.")}})
	p := stageEntry(t, c)
	field(t, p)
	ctx := t.Context()
	open := func() platform.SessionView {
		v, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Text: "Hello"})
		if err != nil {
			t.Fatal(err)
		}
		await(t, p, sessionRun(t, v).ID, runs.Completed)
		return v
	}
	v := open()
	session := func(id string) error {
		return p.SetAgentScope(ctx, admin, "ops", "Field", projects.AgentScope{Kind: "session", Session: id}, true)
	}
	if err := session(v.ID); err != nil {
		t.Fatal(err)
	}
	side, err := p.OpenSideThread(ctx, admin, v.ID, platform.SideInput{Text: "Why did the deploy fail?"})
	if err != nil {
		t.Fatal(err)
	}
	aside := answers(t, p, side.ID, 1)[0]
	called(t, p, aside.ID, "ops", runs.Completed)
	if sent := lastRequest(t, c, platform.BuiltinEntry); aside.Answer != "Fixed." || !strings.Contains(sent, "Deployment fixed.") {
		t.Fatalf("the side thread answered %q without the session's specialist: %s", aside.Answer, sent)
	}
	if err := session(side.ID); !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("an agent was assigned to a side thread: %v", err)
	}
}
