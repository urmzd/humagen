package platform_test

import (
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// besideOpens is how the list of the coordinator's other work opens.
const besideOpens = "You are also working on these other messages"

// Two people ask the coordinator at once, and both asks need the same
// specialist: it works on both side by side, each in a session of its own,
// and each person's next ask goes back to the session that did theirs.
func TestOneSpecialistWorksForSeveralPeopleAtOnce(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{
		say("Hello, both."),
		agentCall("ask-ops", "ops", "Explain the failure", "Why did the deploy fail?"),
		agentCall("ask-ops", "ops", "Roll the key", "Rotate the staging key."),
		say("Answered one."),
		say("Answered the other."),
		agentCall("ask-ops", "ops", "Check the key", "Is the staging key live?"),
		say("The key is live."),
	}, map[string][][]sdktypes.Delta{"ops": {say("Done one."), say("Done the other."), say("It is live.")}})
	c.gates = map[string]chan struct{}{"ops": make(chan struct{})}
	p := stageEntry(t, c)
	field(t, p)
	seePeople(t, p, admin, operator)
	workIn(t, p, "Field", operator)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "Field", Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	th, err := p.Threads.Get(tenant, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetParticipants(t.Context(), admin, v.ID, platform.ParticipantsUpdate{Version: th.Version, Add: []threads.Participant{{Kind: threads.Person, Name: operator.Subject}}}); err != nil {
		t.Fatal(err)
	}
	asked := post(t, p, admin, v.ID, platform.MessageInput{Text: "Why did the deploy fail last night?"})
	if len(asked.Runs) != 1 {
		t.Fatalf("the first ask = %+v", asked)
	}
	ada := asked.Runs[0]
	adaOps := called(t, p, ada.ID, "ops", runs.Running)
	posted := post(t, p, operator, v.ID, platform.MessageInput{Text: "Please rotate the staging key"})
	if len(posted.Runs) != 1 || posted.Message.Followup != nil {
		t.Fatalf("a second person's message = %+v", posted)
	}
	opal := posted.Runs[0]
	opalOps := called(t, p, opal.ID, "ops", runs.Running)
	if opalOps.Thread == adaOps.Thread {
		t.Fatalf("both calls share the specialist's session %s", adaOps.Thread)
	}

	// The second turn was told of the first, and of who is on it.
	sent := c.requests(platform.BuiltinEntry)
	if len(sent) != 3 || strings.Contains(sent[1], besideOpens) ||
		!strings.Contains(sent[2], besideOpens) || !strings.Contains(sent[2], `for Ada: "Why did the deploy fail last night?", working with ops`) {
		t.Fatalf("the coordinator was sent %d requests: %v", len(sent), sent)
	}

	c.release("ops")
	await(t, p, ada.ID, runs.Completed)
	await(t, p, opal.ID, runs.Completed)

	// It was told for that turn alone: the next one, with nothing beside it,
	// reads both exchanges and no list of work.
	next := post(t, p, operator, v.ID, platform.MessageInput{Text: "Is the staging key live?"})
	if len(next.Runs) != 1 {
		t.Fatalf("the next message = %+v", next)
	}
	again := called(t, p, next.Runs[0].ID, "ops", runs.Completed)
	await(t, p, next.Runs[0].ID, runs.Completed)
	if again.Thread != opalOps.Thread {
		t.Fatalf("Opal's next ask went to %s, want the session %s that did their last", again.Thread, opalOps.Thread)
	}
	last := c.requests(platform.BuiltinEntry)[5]
	if strings.Contains(last, besideOpens) || !strings.Contains(last, "Why did the deploy fail last night?") || !strings.Contains(last, "Please rotate the staging key") {
		t.Fatalf("the later turn was sent %q", last)
	}
	view, err := p.ReadSession(t.Context(), admin, v.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, child := range view.Children {
		if child.Agent == "ops" {
			labels = append(labels, child.Label)
		}
	}
	slices.Sort(labels)
	if !slices.Equal(labels, []string{"specialist", "specialist-2"}) {
		t.Fatalf("the specialist's sessions are %v", labels)
	}
}
