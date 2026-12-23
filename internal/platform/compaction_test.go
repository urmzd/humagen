package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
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

// shortSession is a platform whose one agent has a session of one long message, far
// under any budget: nothing is compacted unless a person asks.
func shortSession(t *testing.T, c *cast, compaction int) (*platform.Platform, string) {
	t.Helper()
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 10}})
	if compaction > 0 {
		if err := p.SetRunSettings(tenant, settings.Layer{Preferences: settings.Preferences{CompactionTokens: compaction}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "scribe", Text: longText("alpha")})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	return p, v.ID
}

func compactionOf(t *testing.T, p *platform.Platform, id string) platform.SessionCompaction {
	t.Helper()
	u, err := p.SessionUsage(t.Context(), admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if u.Compaction == nil {
		t.Fatal("the session cannot be asked to compact")
	}
	return *u.Compaction
}

// awaitCompacted is a completed run once its compaction is on its record,
// which can be just after the run is seen to have ended.
func awaitCompacted(t *testing.T, p *platform.Platform, id string) runs.Run {
	t.Helper()
	run := await(t, p, id, runs.Completed)
	within(t, "the run's compaction was recorded", func() bool {
		got, err := p.Runs.Get(tenant, id)
		run = got
		return err == nil && len(run.Compactions) > 0
	})
	return run
}

// A person compacts a session nobody is working in: the next message is
// answered from a summary, whatever the budget, the run says who asked, and
// the message after that is not compacted again.
func TestAPersonCompactsASession(t *testing.T) {
	for name, budget := range map[string]int{"far under its budget": 900_000, "with no budget known": 0} {
		t.Run(name, func(t *testing.T) {
			c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"scribe": {
				say("one"), say("two"), say("three"), say("SUMMARY of the start"), say("four"), say("five"),
			}}}
			p, id := shortSession(t, c, budget)
			if got := compactionOf(t, p, id).Status; got != platform.CompactShort {
				t.Fatalf("a session of one message is %q", got)
			}
			if _, err := p.CompactSession(t.Context(), admin, id); !errors.Is(err, platform.ErrCompact) {
				t.Fatalf("a short session was compacted: %v", err)
			}
			await(t, p, says(t, p, id, longText("bravo")), runs.Completed)
			await(t, p, says(t, p, id, longText("charlie")), runs.Completed)
			if got := compactionOf(t, p, id).Status; got != platform.CompactReady {
				t.Fatalf("a session of three long messages is %q", got)
			}

			first, err := p.CompactSession(t.Context(), admin, id)
			if err != nil {
				t.Fatal(err)
			}
			again, err := p.CompactSession(t.Context(), admin, id)
			if err != nil || again != first || first.Status != platform.CompactNext || first.By == "" || first.At.IsZero() {
				t.Fatalf("asked = %+v, again %+v (%v)", first, again, err)
			}
			if got := compactionOf(t, p, id); got != first {
				t.Fatalf("the session says %+v, want %+v", got, first)
			}

			run := awaitCompacted(t, p, says(t, p, id, "what is left?"))
			if run.Answer != "four" || len(run.Compactions) != 1 {
				t.Fatalf("answered %q, compactions %+v", run.Answer, run.Compactions)
			}
			if got := run.Compactions[0]; got.Trigger != "requested" || got.By != first.By || got.TokensAfter >= got.TokensBefore || got.At.IsZero() {
				t.Errorf("the run says %+v", got)
			}
			sent := c.requests("scribe")
			holds(t, "the turn", sent[len(sent)-1], []string{"SUMMARY of the start", "charlie", "what is left?"}, []string{"alpha", "bravo"})
			if got := compactionOf(t, p, id).Status; got != platform.CompactShort && got != platform.CompactReady {
				t.Errorf("once done the session is %q", got)
			}
			last := await(t, p, says(t, p, id, "and then?"), runs.Completed)
			if last.Answer != "five" || len(last.Compactions) != 0 || last.Usage.Total.ModelCalls != 1 {
				t.Errorf("the next answer is %q with %+v", last.Answer, last.Compactions)
			}
		})
	}
}

// A request stands while its summary cannot be written, and the message
// after that carries it out.
func TestARequestToCompactOutlivesAFailedSummary(t *testing.T) {
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{"scribe": {say("one"), say("two"), say("more"), nil, say("three"), say("SUMMARY of the start"), say("four")}},
		errs: map[string][]error{"scribe": {nil, nil, nil, errors.New("no")}},
	}
	p, id := shortSession(t, c, 0)
	await(t, p, says(t, p, id, longText("bravo")), runs.Completed)
	await(t, p, says(t, p, id, longText("charlie")), runs.Completed)
	if _, err := p.CompactSession(t.Context(), admin, id); err != nil {
		t.Fatal(err)
	}
	if r := await(t, p, says(t, p, id, "what is left?"), runs.Completed); r.Answer != "three" || len(r.Compactions) != 0 {
		t.Fatalf("answered %q with %+v", r.Answer, r.Compactions)
	}
	if got := compactionOf(t, p, id).Status; got != platform.CompactNext {
		t.Fatalf("the request is %q", got)
	}
	if r := awaitCompacted(t, p, says(t, p, id, "and now?")); r.Answer != "four" || len(r.Compactions) != 1 {
		t.Fatalf("answered %q with %+v", r.Answer, r.Compactions)
	}
}

func brief(id, agent, text string) []sdktypes.Delta {
	return agenttest.ToolCallResponse(id, platform.ToolAgent, map[string]any{"agent": agent, "title": "Ask " + agent, "brief": text})
}

// A session at work is compacted by the turn that is working, before its
// next model call, and nothing is left for the next message to do.
func TestAWorkingSessionIsCompactedByItsTurn(t *testing.T) {
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{
			"scribe": {
				say("one"), say("two"), say("three"),
				brief("q1", "quick", longText("delta")), brief("q2", "quick", longText("echo")), brief("q3", "quick", longText("foxtrot")),
				brief("q4", "quick", longText("golf")), brief("q5", "quick", longText("hotel")), brief("s1", "slow", "take your time"),
				say("SUMMARY of the steps"), say("done"), say("next"),
			},
			"quick": {say("ok"), say("ok"), say("ok"), say("ok"), say("ok")},
			"slow":  {say("ready")},
		},
		spawn: map[string][]string{"scribe": {"quick", "slow"}},
		gates: map[string]chan struct{}{"slow": make(chan struct{})},
	}
	p, id := shortSession(t, c, 0)
	await(t, p, says(t, p, id, longText("bravo")), runs.Completed)
	await(t, p, says(t, p, id, longText("charlie")), runs.Completed)
	run := says(t, p, id, "work on it")
	within(t, "the slow agent was called", func() bool { return len(c.requests("slow")) == 1 })

	got, err := p.CompactSession(t.Context(), admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != platform.CompactWorking {
		t.Fatalf("asked = %+v", got)
	}
	c.release("slow")
	r := awaitCompacted(t, p, run)
	if r.Answer != "done" || len(r.Compactions) != 1 || r.Compactions[0].Trigger != "requested" || r.Compactions[0].By != got.By {
		t.Fatalf("answered %q with %+v", r.Answer, r.Compactions)
	}
	within(t, "the request was settled", func() bool { return compactionOf(t, p, id).By == "" })
	if last := await(t, p, says(t, p, id, "and then?"), runs.Completed); last.Answer != "next" || len(last.Compactions) != 0 {
		t.Fatalf("answered %q with %+v", last.Answer, last.Compactions)
	}
}

// A session handed to another agent sends that agent the room, already
// shortened, so between turns there is nothing to compact and nothing is
// offered. A turn that has filled its context can still be asked, and once
// it has compacted no request is left behind.
func TestAHandedOffSessionIsCompactedOnlyWhileItWorks(t *testing.T) {
	full := func(deltas []sdktypes.Delta) []sdktypes.Delta { return spends(deltas, 20_000, 10) }
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{
			"scribe": {say("one")},
			"editor": {
				say("two"), say("three"),
				full(brief("q1", "quick", longText("delta"))), full(brief("q2", "quick", longText("echo"))), full(brief("q3", "quick", longText("foxtrot"))),
				full(brief("q4", "quick", longText("golf"))), full(brief("q5", "quick", longText("hotel"))), full(brief("s1", "slow", "take your time")),
				say("SUMMARY of the steps"), say("done"), say("next"),
			},
			"quick": {say("ok"), say("ok"), say("ok"), say("ok"), say("ok")},
			"slow":  {say("ready")},
		},
		spawn: map[string][]string{"editor": {"quick", "slow"}},
		gates: map[string]chan struct{}{"slow": make(chan struct{})},
	}
	p, id := shortSession(t, c, 0)
	if _, err := p.HandOff(t.Context(), admin, id, "editor"); err != nil {
		t.Fatal(err)
	}
	await(t, p, says(t, p, id, longText("bravo")), runs.Completed)
	await(t, p, says(t, p, id, longText("charlie")), runs.Completed)
	if got := compactionOf(t, p, id).Status; got != platform.CompactShort {
		t.Fatalf("between turns the session is %q", got)
	}
	if _, err := p.CompactSession(t.Context(), admin, id); !errors.Is(err, platform.ErrCompact) {
		t.Fatalf("a session with nothing to compact was asked: %v", err)
	}

	run := says(t, p, id, "work on it")
	within(t, "the slow agent was called", func() bool { return len(c.requests("slow")) == 1 })
	within(t, "the turn's context is known", func() bool { return compactionOf(t, p, id).Status == platform.CompactReady })
	got, err := p.CompactSession(t.Context(), admin, id)
	if err != nil || got.Status != platform.CompactWorking {
		t.Fatalf("asked = %+v (%v)", got, err)
	}
	c.release("slow")
	r := awaitCompacted(t, p, run)
	if r.Answer != "done" || len(r.Compactions) != 1 || r.Compactions[0].By != got.By {
		t.Fatalf("answered %q with %+v", r.Answer, r.Compactions)
	}
	within(t, "the request was settled", func() bool {
		now := compactionOf(t, p, id)
		return now.Status == platform.CompactShort && now.By == ""
	})
	if last := await(t, p, says(t, p, id, "and then?"), runs.Completed); last.Answer != "next" || len(last.Compactions) != 0 {
		t.Fatalf("answered %q with %+v", last.Answer, last.Compactions)
	}
}
