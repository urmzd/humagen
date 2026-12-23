package platform_test

import (
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/runs"
)

// A person can stop one called agent and leave its caller working. The caller
// reads who stopped it and what it had said, so that work is not lost, and
// stopping several in a row does not end the caller's turn as failed calls do.
func TestAStoppedAgentHandsWhatItHadSaidToItsCaller(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"lead":   {tagging("scout", "Look into the outage"), tagging("reader", "Read the notes"), say("Here is what they found.")},
			"scout":  {},
			"reader": {},
		},
		spawn: map[string][]string{"lead": {"scout", "reader"}},
		talks: map[string]talk{"scout": {text: "The cache was cold because"}, "reader": {text: "The notes blame the cache"}},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "stop-called", Agent: "lead", Text: "Why did it go down?"})
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"scout", "reader"} {
		child := called(t, p, first.ID, agent, runs.Running)
		within(t, agent+" is talking", func() bool { _, ok := c.talking.Load(agent); return ok })
		if _, err := p.StopRun(t.Context(), admin, child.ID); err != nil {
			t.Fatal(err)
		}
		await(t, p, child.ID, runs.Stopped)
	}
	lead := await(t, p, first.ID, runs.Completed)
	if lead.Answer != "Here is what they found." {
		t.Fatalf("lead = %q", lead.Answer)
	}
	sent := c.requests("lead")
	last := sent[len(sent)-1]
	for _, want := range []string{"scout was stopped: Stopped by ada", "The cache was cold because", "reader was stopped: Stopped by ada", "The notes blame the cache"} {
		if !strings.Contains(last, want) {
			t.Errorf("the caller's model did not read %q", want)
		}
	}
}

// Asked to, the caller has a stopped agent go on from where it was: the new
// run reads the first brief, what it had said, that it was stopped, and what
// to do now.
func TestAStoppedAgentGoesOnFromWhereItWas(t *testing.T) {
	const tag = "stop-followup"
	child := runtime.RunID(tenant, call.TagID(tag, "htu_"+runtime.RunID(tenant, tag)+"_1"))
	c := &cast{
		continues: true,
		says: map[string][][]sdktypes.Delta{
			"lead": {
				tagging("scout", "Look into the outage"),
				agenttest.ToolCallResponse("again", platform.ToolAgent, map[string]any{"agent": "scout", "title": "Finish", "brief": "Finish the outage", "followup": child}),
				say("Done."),
			},
			"scout": {say("unused"), say("It was the cache.")},
		},
		spawn: map[string][]string{"lead": {"scout"}},
		gates: map[string]chan struct{}{"scout": make(chan struct{})},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: tag, Agent: "lead", Text: "Why did it go down?"})
	if err != nil {
		t.Fatal(err)
	}
	called(t, p, first.ID, "scout", runs.Running)
	if _, err := p.StopRun(t.Context(), admin, child); err != nil {
		t.Fatal(err)
	}
	await(t, p, child, runs.Stopped)
	c.release("scout")
	await(t, p, first.ID, runs.Completed)
	sent := c.requests("scout")
	last := sent[len(sent)-1]
	for _, want := range []string{"Look into the outage", "You were stopped before you finished: Stopped by ada", "Finish the outage"} {
		if !strings.Contains(last, want) {
			t.Errorf("the agent that went on did not read %q: %s", want, last)
		}
	}
}

// Work that was handed over is not waited on. Its caller reads that a person
// stopped it, and what it had said, where it asks after the work and in its
// mailbox.
func TestACallerStillWorkingIsToldThatHandedOverWorkWasStopped(t *testing.T) {
	const tag = "stop-handed"
	child := runtime.RunID(tenant, call.TagID(tag, "htu_"+runtime.RunID(tenant, tag)+"_1"))
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"lead": {
				handing("launch", "worker", "Write the report"),
				coordinateStep("ask", map[string]any{"action": "wait", "target": child}),
				coordinateStep("mail", map[string]any{"action": "wait"}),
				say("Noted."),
			},
			"worker": {},
		},
		spawn: map[string][]string{"lead": {"worker"}},
		talks: map[string]talk{"worker": {text: "The report begins"}},
	}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: tag, Agent: "lead", Text: "Go"})
	if err != nil {
		t.Fatal(err)
	}
	called(t, p, first.ID, "worker", runs.Running)
	within(t, "the worker is talking", func() bool { _, ok := c.talking.Load("worker"); return ok })
	if _, err := p.StopRun(t.Context(), admin, child); err != nil {
		t.Fatal(err)
	}
	await(t, p, child, runs.Stopped)
	await(t, p, first.ID, runs.Completed)
	sent := c.requests("lead")
	last := sent[len(sent)-1]
	for _, want := range []string{`"cause":"Stopped by ada","`, `"partial":"The report begins"`, "worker was stopped: Stopped by ada", "What it had said by then: The report begins"} {
		if !strings.Contains(last, want) {
			t.Errorf("the caller did not read %q: %s", want, last)
		}
	}
}

// An agent a person mentioned beside others can be stopped alone. The one
// answer is written from what the others said and what it had said by then.
func TestAStoppedMentionedAgentGivesWhatItHadSaidToTheOneAnswer(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{say("## @ops\n\nStopped.\n\n## @analyst\n\nIt cost three dollars.")}, map[string][][]sdktypes.Delta{
		"ops":     {},
		"analyst": {say("It cost three dollars.")},
	})
	c.talks = map[string]talk{"ops": {text: "A migration was"}}
	p := stageEntry(t, c)
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "@ops @analyst why did the deploy fail and what did it cost?"})
	if err != nil {
		t.Fatal(err)
	}
	root := sessionRun(t, v)
	ops := called(t, p, root.ID, "ops", runs.Running)
	within(t, "ops is talking", func() bool { _, ok := c.talking.Load("ops"); return ok })
	if _, err := p.StopRun(t.Context(), admin, ops.ID); err != nil {
		t.Fatal(err)
	}
	await(t, p, ops.ID, runs.Stopped)
	await(t, p, root.ID, runs.Completed)
	sent := c.requests(platform.BuiltinEntry)
	for _, want := range []string{"<answer agent=\"ops\" stopped=\"true\">\n@ops was stopped: Stopped by ada. What it had said by then:\nA migration was\n</answer>", "<answer agent=\"analyst\">\nIt cost three dollars."} {
		if len(sent) != 1 || !strings.Contains(sent[0], want) {
			t.Errorf("the one answer was not told %q: %s", want, sent)
		}
	}
}

// A skill's run that a person stops hands back what it had written as its
// summary. It offers nobody a followup, since a skill's run cannot go on.
func TestAStoppedSkillHandsBackWhatItHadWritten(t *testing.T) {
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-1", "secure-review"), say("Merged the findings.")}},
		talks: map[string]talk{platform.BuiltinSkillRunner: {text: "The handler logs a token"}},
	}
	p := loading(t, c, map[string][]string{"lead": {"secure-review"}}, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "secure-review", "FOLLOW THE SECURE REVIEW CHECKLIST", nil)
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "stop-skill", Agent: "lead", Text: "Review the login change."})
	if err != nil {
		t.Fatal(err)
	}
	child := called(t, p, first.ID, platform.BuiltinSkillRunner, runs.Running)
	within(t, "the skill is writing", func() bool { _, ok := c.talking.Load(platform.BuiltinSkillRunner); return ok })
	if _, err := p.StopRun(t.Context(), admin, child.ID); err != nil {
		t.Fatal(err)
	}
	await(t, p, child.ID, runs.Stopped)
	await(t, p, first.ID, runs.Completed)
	sent := c.requests("lead")
	last := sent[len(sent)-1]
	for _, want := range []string{`"stopped":"` + platform.BuiltinSkillRunner + " was stopped: Stopped by ada", "The handler logs a token"} {
		if !strings.Contains(last, want) {
			t.Errorf("the caller did not read %q: %s", want, last)
		}
	}
	if strings.Contains(last, "with followup") {
		t.Errorf("a stopped skill offered a followup: %s", last)
	}
}
