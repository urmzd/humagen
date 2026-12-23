package platform_test

import (
	"errors"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// The coordinator works in a side thread as it does in the session: it calls
// the other agents from there, in sessions of the side thread's own. A side
// thread is also opened from an agent's own work, and the session it all
// came from lists both to the person who opened them.
func TestASideThreadIsWithTheCoordinatorOrOneOfItsAgents(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{
		agentCall("ask-ops", "ops", "Explain the deploy failure", "Why did last night's deploy fail?"),
		say("ops found a missing migration."),
		agentCall("ask-ops-aside", "ops", "Check the rollback", "Can we roll it back?"),
		say("ops says a rollback is safe."),
	}, map[string][][]sdktypes.Delta{"ops": {say("A migration was missing."), say("Yes, roll it back."), say("The migration is number 41.")}})
	p := stageEntry(t, c)
	root, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "Why did the deploy fail last night?"})
	if err != nil {
		t.Fatal(err)
	}
	answer := await(t, p, sessionRun(t, root).ID, runs.Completed)
	work := called(t, p, answer.ID, "ops", runs.Completed)

	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Through: answer.ID, Text: "Between us, can we roll it back?"})
	if err != nil {
		t.Fatal(err)
	}
	aside := answers(t, p, side.ID, 1)[0]
	if aside.Agent != platform.BuiltinEntry || aside.Answer != "ops says a rollback is safe." {
		t.Fatalf("the side thread's answer is %q by %s", aside.Answer, aside.Agent)
	}
	again := called(t, p, aside.ID, "ops", runs.Completed)
	if again.Thread == work.Thread {
		t.Fatal("the side thread's call went to the session's own specialist session")
	}
	noPick(t, p, root.ID, platform.BuiltinEntry, "ops")

	// From ops's own work, a side thread is with ops.
	own, err := p.OpenSideThread(t.Context(), admin, work.Thread, platform.SideInput{Through: work.ID, Text: "Which migration?"})
	if err != nil {
		t.Fatal(err)
	}
	if got := answers(t, p, own.ID, 1)[0]; got.Agent != "ops" || got.Answer != "The migration is number 41." {
		t.Fatalf("the side thread with ops answered %q by %s", got.Answer, got.Agent)
	}
	holds(t, "ops's side thread", lastRequest(t, c, "ops"), []string{"Why did last night's deploy fail?", "A migration was missing.", "Which migration?"}, []string{"Can we roll it back?"})

	listed, err := p.SideThreads(t.Context(), admin, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != own.ID || listed[0].Session != work.Thread || listed[0].Through != work.ID ||
		listed[1].ID != side.ID || listed[1].Session != root.ID || listed[1].Through != answer.ID || listed[1].Agent != platform.BuiltinEntry {
		t.Fatalf("side threads: %+v", listed)
	}
	if others, err := p.SideThreads(t.Context(), operator, root.ID); len(others) != 0 || (err != nil && !errors.Is(err, threads.ErrNotFound)) {
		t.Fatalf("someone else is shown %+v, %v", others, err)
	}
}
