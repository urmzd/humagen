package platform_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
)

// readsSide is a model turn that reads a side thread: the one id names, or,
// with none, whichever there is.
func readsSide(id string) []sdktypes.Delta {
	args := map[string]any{}
	if id != "" {
		args["side_thread"] = id
	}
	return agenttest.ToolCallResponse("read-side", platform.ToolReadSideThread, args)
}

// lastRequest is what an agent's model was sent last.
func lastRequest(t *testing.T, c *cast, agent string) string {
	t.Helper()
	all := c.requests(agent)
	if len(all) == 0 {
		t.Fatalf("%s was sent nothing", agent)
	}
	return all[len(all)-1]
}

// The session's agent reads what its asker worked out in their side thread,
// and only what was said there. To anyone else who asks, there is none.
func TestTheSessionReadsItsAskersSideThread(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {
		say("one"), say("The kit costs 40."), readsSide(""), say("Ada found the kit costs 40."), readsSide(""), say("Nothing."),
	}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "What does the kit cost?"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, side.ID)

	asked := await(t, p, says(t, p, root.ID, "Use what I found about the kit."), runs.Completed)
	if asked.Answer != "Ada found the kit costs 40." {
		t.Fatalf("the session answered %q", asked.Answer)
	}
	holds(t, "what the session's agent read", lastRequest(t, c, "lead"),
		[]string{side.ID, "What does the kit cost?", "The kit costs 40."}, []string{"private context"})

	other := post(t, p, operator, root.ID, platform.MessageInput{Text: "Use what Ada found about the kit."})
	await(t, p, other.Runs[0].ID, runs.Completed)
	holds(t, "what the session's agent read for opal", lastRequest(t, c, "lead"), []string{"has no side thread in this session"}, []string{side.ID})

	// Opal reads the run, and that it read a side thread, and nothing it
	// read of one.
	held, err := p.Journal.Events(tenant, []string{asked.ID})
	if err != nil {
		t.Fatal(err)
	}
	shown := func(who auth.Principal) string {
		t.Helper()
		var b strings.Builder
		for _, e := range held {
			if v, ok := p.ShownAPI(who, e); ok && (v.Type == event.TypeToolDone || v.Type == event.TypeToolCall) {
				b.Write(v.Data)
			}
			if legacy := p.ShownEvent(who, e); legacy.Type == event.TypeToolDone || legacy.Type == event.TypeToolCall {
				raw, err := json.Marshal(legacy.Data)
				if err != nil {
					t.Fatal(err)
				}
				b.Write(raw)
			}
		}
		return b.String()
	}
	holds(t, "the events ada is shown", shown(admin), []string{platform.ToolReadSideThread, side.ID, "The kit costs 40."}, nil)
	holds(t, "the events opal is shown", shown(operator), []string{platform.ToolReadSideThread}, []string{side.ID, "The kit costs 40."})
}

// Naming a side thread opens no one else's: another person's reads as one
// that is not there.
func TestASideThreadIsReadForItsStarterAlone(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("one"), say("SECRET-41"), say("done")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Between me and you"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, side.ID)
	c.mu.Lock()
	c.scripts["lead"].Responses = [][]sdktypes.Delta{say("one"), say("SECRET-41"), readsSide(side.ID), say("done")}
	c.mu.Unlock()
	asked := post(t, p, operator, root.ID, platform.MessageInput{Text: "Read " + side.ID})
	await(t, p, asked.Runs[0].ID, runs.Completed)
	holds(t, "what the session's agent read for opal", lastRequest(t, c, "lead"), []string{"has no side thread with the ID"}, []string{"SECRET-41"})
}

// An answer made with a person's private context is left out where others
// read the session.
func TestReadingASideThreadLeavesPrivateAnswersOut(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("one"), say("SECRET-41"), say("Public part."), readsSide(""), say("done")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Check my mail"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range sessionAnswers(t, p, admin, side.ID) {
		if err := p.ContextFlags.Mark(tenant, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	await(t, p, says(t, p, side.ID, "And the public part?"), runs.Completed)
	await(t, p, says(t, p, root.ID, "Use what I found."), runs.Completed)
	holds(t, "what the session's agent read", lastRequest(t, c, "lead"), []string{"Public part.", "share a summary"}, []string{"SECRET-41"})
}

// Several side threads are listed for the agent to choose from.
func TestSeveralSideThreadsAreListed(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("one"), say("aside"), say("aside"), readsSide(""), say("Which?")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	var ids []string
	for _, text := range []string{"The kit", "The discount"} {
		side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		sessionAnswers(t, p, admin, side.ID)
		ids = append(ids, side.ID)
	}
	await(t, p, says(t, p, root.ID, "Use what I found."), runs.Completed)
	holds(t, "the list", lastRequest(t, c, "lead"), append(ids, "Call again with the ID"), []string{"aside"})
}
