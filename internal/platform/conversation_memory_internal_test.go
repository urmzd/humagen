package platform

import (
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/orchestration/event"
)

// A session-notes hook run that finishes after its session is gone (deleted
// between the turn and the filing) writes no notes for it: they would bring
// back the tree the deletion removed.
func TestNotesAreNotFiledForASessionThatIsGone(t *testing.T) {
	const tn = "acme"
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	ctx := t.Context()
	for _, name := range []string{"lead", "scribe"} {
		if _, err := p.Agents.Create(ctx, tn, wire.AgentSpec{Name: name, Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	const gone = "th-deleted"
	turn := wire.NewEvent(wire.Raise{ID: "turn-1", Origin: runs.OriginAPI, Tenant: tn, Agent: "lead", Actor: event.Actor{ID: "ana", User: "ana"}, At: time.Now(), Context: map[string]string{runs.MetaThread: gone}})
	if err := p.Runs.Record("turn-1", turn, 1); err != nil {
		t.Fatal(err)
	}
	owner := memory.ConversationOwner(gone)
	hook := wire.NewEvent(wire.Raise{ID: "hook-1", Origin: runs.OriginSystem, Tenant: tn, Agent: "scribe", Actor: event.Actor{ID: "system:" + hookConversation, Bot: true}, At: time.Now(),
		Context: map[string]string{metaHook: hookConversation, metaFor: owner, metaHookTurn: "turn-1", metaPlaceThread: gone}})
	if err := p.Runs.Record("hook-1", hook, 1); err != nil {
		t.Fatal(err)
	}
	run, err := p.Runs.Get(tn, "hook-1")
	if err != nil {
		t.Fatal(err)
	}
	run.Answer, run.Status = "We chose blue.", runs.Completed
	if err := p.fileHook(run); err != nil {
		t.Fatal(err)
	}
	notes, err := p.Memory.List(tn, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatalf("notes were filed for a conversation that does not exist: %+v", notes)
	}
}

// Whether a session's notes may learn from a turn is one rule for every turn
// on its branch: a turn before it that was sent a person's own notes, or
// read a private library skill, keeps the memory agent from being asked, as
// one that read private context does.
func TestASessionsNotesLearnFromNoBranchThatCarriedPrivateContext(t *testing.T) {
	const tn = "acme"
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	ctx := t.Context()
	if _, err := p.Agents.Create(ctx, tn, wire.AgentSpec{Name: "lead", Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
		t.Fatal(err)
	}
	record := func(id, prev string, meta map[string]string) runs.Run {
		t.Helper()
		m := map[string]string{runs.MetaThread: "th-1"}
		if prev != "" {
			m[runs.MetaPrev] = prev
		}
		for k, v := range meta {
			m[k] = v
		}
		tag := wire.NewEvent(wire.Raise{ID: id, Origin: runs.OriginAPI, Tenant: tn, Agent: "lead", Actor: event.Actor{ID: "ana", User: "ana"}, At: time.Now(), Context: m})
		if err := p.Runs.Record(id, tag, 1); err != nil {
			t.Fatal(err)
		}
		r, err := p.Runs.Get(tn, id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for name, meta := range map[string]map[string]string{
		"personal notes":  {MetaPersonalMemoryContext: "true"},
		"private library": {MetaPrivateLibraryContext: "true"},
	} {
		t.Run(name, func(t *testing.T) {
			first := record("first-"+name[:4], "", meta)
			second := record("second-"+name[:4], first.ID, nil)
			if path, err := p.Runs.Path(tn, second.ID); err != nil || len(path) != 2 {
				t.Fatalf("the branch is %d turns: %v", len(path), err)
			}
			learn, err := p.conversationNotesMayLearn(ctx, second)
			if err != nil {
				t.Fatal(err)
			}
			if learn {
				t.Fatalf("a turn after one that carried %s is taught", name)
			}
		})
	}
	plain := record("plain", "", nil)
	if learn, err := p.conversationNotesMayLearn(ctx, plain); err != nil || !learn {
		t.Fatalf("a turn that carried nothing private is not taught: %v, %v", learn, err)
	}
}
