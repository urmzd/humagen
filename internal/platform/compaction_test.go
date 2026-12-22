package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/settings"
)

// longText is about as long as a message may be, and begins with word.
func longText(word string) string {
	return word + strings.Repeat(" plan the next step of the launch", 235)
}

// longSession is a session of an agent on c whose first three messages take
// over three quarters of its budget, where the first two do not.
func longSession(t *testing.T, c *cast) (*platform.Platform, string) {
	t.Helper()
	p := stage(t, c, platform.Config{})
	each, err := sdktypes.EstimatingTokenizer{}.CountTokens(t.Context(), []sdktypes.Message{sdktypes.UserMsg(sdktypes.Text(longText("alpha")))})
	if err != nil {
		t.Fatal(err)
	}
	// The transcript holds each message twice: as what the run was asked, and
	// in the context of what started it.
	if err := p.SetRunSettings(tenant, settings.Layer{Preferences: settings.Preferences{CompactionTokens: each * 20 / 3}}, nil); err != nil {
		t.Fatal(err)
	}
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "scribe", Text: longText("alpha")})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	await(t, p, says(t, p, v.ID, longText("bravo")), runs.Completed)
	await(t, p, says(t, p, v.ID, longText("charlie")), runs.Completed)
	return p, v.ID
}

func says(t *testing.T, p *platform.Platform, id, text string) string {
	t.Helper()
	posted, err := p.PostSession(t.Context(), admin, id, platform.MessageInput{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if posted.Posted == nil || len(posted.Posted.Runs) != 1 {
		t.Fatalf("the message started %+v", posted.Posted)
	}
	return posted.Posted.Runs[0].ID
}

func holds(t *testing.T, what, text string, want, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not hold %q", what, w)
		}
	}
	for _, w := range not {
		if strings.Contains(text, w) {
			t.Errorf("%s holds %q", what, w)
		}
	}
}

// A long session's oldest messages are summarized once. The message that
// passes the budget pays for the summary, and every later one is sent the
// same summary with no call of its own to write it. Deleting the session
// removes it.
func TestALongSessionIsSummarizedOnce(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"scribe": {
		say("one"), say("two"), say("three"), say("SUMMARY of the start"), say("four"), say("five"),
	}}}
	p, id := longSession(t, c)
	if got := len(c.requests("scribe")); got != 3 {
		t.Fatalf("%d model calls for three messages", got)
	}
	fourth := await(t, p, says(t, p, id, "what is left?"), runs.Completed)
	if fourth.Answer != "four" {
		t.Fatalf("answered %q", fourth.Answer)
	}
	if fourth.Usage.Total.ModelCalls != 2 {
		t.Errorf("the summary is not on the run's usage: %+v", fourth.Usage.Total)
	}
	fifth := await(t, p, says(t, p, id, "and then?"), runs.Completed)
	if fifth.Answer != "five" || fifth.Usage.Total.ModelCalls != 1 {
		t.Fatalf("answered %q in %d calls", fifth.Answer, fifth.Usage.Total.ModelCalls)
	}
	sent := c.requests("scribe")
	if len(sent) != 6 {
		t.Fatalf("%d model calls, want 6", len(sent))
	}
	holds(t, "the request for a summary", sent[3], []string{"You summarize the earlier part", "alpha", "bravo"}, []string{"charlie", "what is left?"})
	if tools := c.turns("scribe")[3].tools; len(tools) != 0 {
		t.Errorf("the summary's model was offered %v", tools)
	}
	holds(t, "the fourth turn", sent[4], []string{"SUMMARY of the start", "charlie", "three", "what is left?"}, []string{"alpha", "bravo", "You summarize"})
	if !p.HasTranscriptSummary(tenant, id) {
		t.Fatal("the session keeps no summary")
	}
	if _, err := p.ArchiveThread(admin, id, true); err != nil {
		t.Fatal(err)
	}
	if err := p.ApproveDeletion(admin, id); err != nil {
		t.Fatal(err)
	}
	if p.HasTranscriptSummary(tenant, id) {
		t.Error("a deleted session keeps its summary")
	}
	holds(t, "the fifth turn", sent[5], []string{"SUMMARY of the start", "charlie", "what is left?", "four", "and then?"}, []string{"alpha", "bravo"})
}

// A summary that cannot be written never costs a person their answer: the
// transcript is sent as it is.
func TestASummaryThatFailsLeavesTheTranscriptWhole(t *testing.T) {
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{"scribe": {say("one"), say("two"), say("three"), nil, say("four")}},
		errs: map[string][]error{"scribe": {nil, nil, nil, errors.New("no")}},
	}
	p, id := longSession(t, c)
	if r := await(t, p, says(t, p, id, "what is left?"), runs.Completed); r.Answer != "four" {
		t.Fatalf("answered %q", r.Answer)
	}
	sent := c.requests("scribe")
	holds(t, "the turn", sent[len(sent)-1], []string{"alpha", "bravo", "charlie", "what is left?"}, []string{"Summary of the earlier part"})
}

// A turn that was sent a summary, and then waits on a person, goes on with
// the same history once it is answered.
func TestAParkedRunGoesOnWithItsSummary(t *testing.T) {
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{"scribe": {
			say("one"), say("two"), say("three"), say("SUMMARY of the start"),
			agenttest.ToolCallResponse("ask", "ask_person", map[string]any{"question": "Which date?"}), say("Friday it is."),
		}},
		tools: map[string][]string{"scribe": {"ask_person"}},
	}
	p, id := longSession(t, c)
	run := await(t, p, says(t, p, id, "pick a date"), runs.Parked)
	if _, err := p.AnswerQuestion(t.Context(), admin, run.ID, run.Question.ID, platform.QuestionAnswer{Action: platform.ActReply, Text: "Friday"}); err != nil {
		t.Fatal(err)
	}
	if r := await(t, p, run.ID, runs.Completed); r.Answer != "Friday it is." {
		t.Fatalf("answered %q", r.Answer)
	}
	sent := c.requests("scribe")
	if len(sent) != 6 {
		t.Fatalf("%d model calls, want 6", len(sent))
	}
	holds(t, "the continued turn", sent[5], []string{"SUMMARY of the start", "charlie", "pick a date"}, []string{"alpha", "bravo"})
}
