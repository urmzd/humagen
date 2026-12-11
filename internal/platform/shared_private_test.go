package platform_test

import (
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/mcpfake"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/credentials"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/toolprovider"
)

// privateFound is what ana's issue search found, and her answer says.
const privateFound = "PRIV-7, a payroll export bug"

// sharedPrivateWorld is a platform with two tool providers: issues, which
// takes each person's own credential, and wiki, shared by the workspace.
func sharedPrivateWorld(t *testing.T, c *cast) (p *platform.Platform, issues, wiki *mcpfake.Server) {
	t.Helper()
	issues, wiki = mcpfake.New(t), mcpfake.New(t)
	cfg := platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 2}}
	cfg.Ext.ToolProviders = []platform.ToolProviderSeed{
		{Provider: toolprovider.Provider{Tenant: tenant, Name: "issues", Transport: toolprovider.TransportHTTP, Endpoint: issues.URL, CredentialScope: toolprovider.ScopePerson}, Accept: issues.Tools(t)},
		{Provider: toolprovider.Provider{Tenant: tenant, Name: "wiki", Transport: toolprovider.TransportHTTP, Endpoint: wiki.URL}, Accept: wiki.Tools(t)},
	}
	cfg.Ext.Resolver = credref.Resolver{LookupEnv: func(name string) (string, bool) {
		v, ok := environment[name]
		return v, ok
	}}.MCP()
	cfg.CredentialRefs = map[string][]string{tenant: {"env:HUMAGEN_PERSON_{subject}_"}}
	p = stage(t, c, cfg)
	t.Cleanup(func() { _ = p.Close() })
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	seePeople(t, p, ana, ben)
	if _, err := p.ConnectTool(t.Context(), ana, "issues", credentials.Input{Ref: "env:HUMAGEN_PERSON_ANA_ISSUES"}); err != nil {
		t.Fatal(err)
	}
	return p, issues, wiki
}

// In a shared thread, ana's turn searched the tracker with her own
// credential and answered with what it found. Ben then asks an agent that
// holds only the shared wiki to carry on. Ben's turn is not sent ana's
// answer, only a note that it used her account, so nothing of it can reach
// the wiki through his request.
func TestAnAnswerThatUsedAPersonsAccountIsNotSentToAnotherPersonsTurn(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"worker": {agenttest.ToolCallResponse("s1", "issues__search", map[string]any{"q": "open bugs"}), say("The tracker holds " + privateFound + ".")},
			"wiki":   {agenttest.ToolCallResponse("w1", "wiki__search", map[string]any{"q": "carry on"}), say("Done.")},
		},
		tools: map[string][]string{"worker": {"mcp:issues"}, "wiki": {"mcp:wiki"}},
	}
	p, issues, _ := sharedPrivateWorld(t, c)

	first := startThread(t, p, ana, platform.ThreadInput{Text: "@worker any open bugs?", Default: "worker"})
	run := await(t, p, first.Runs[0].ID, runs.Completed)
	if !run.UsesPrivateContext() || len(issues.Calls()) != 1 || !strings.Contains(run.Answer, privateFound) {
		t.Fatalf("ana's turn: private=%v, %d tracker calls, answer %q", run.UsesPrivateContext(), len(issues.Calls()), run.Answer)
	}
	second := post(t, p, ben, first.Thread.ID, platform.MessageInput{Text: "@wiki carry on from there"})
	if len(second.Runs) != 1 {
		t.Fatalf("ben's message started %d runs", len(second.Runs))
	}
	await(t, p, second.Runs[0].ID, runs.Completed)
	sent := strings.Join(c.requests("wiki"), "\n")
	if strings.Contains(sent, "PRIV-7") {
		t.Fatalf("ben's turn was sent ana's answer:\n%s", sent)
	}
	if !strings.Contains(sent, "any open bugs?") || !strings.Contains(sent, "own account") {
		t.Fatalf("ben's turn was not sent the room with a note in place of ana's answer:\n%s", sent)
	}

	// Ana carrying on herself is sent her own answer.
	third := post(t, p, ana, first.Thread.ID, platform.MessageInput{Text: "@wiki and file it"})
	await(t, p, third.Runs[0].ID, runs.Completed)
	if sent := c.requests("wiki"); !strings.Contains(sent[len(sent)-1], "PRIV-7") {
		t.Fatalf("ana's own later turn was not sent her answer:\n%s", sent[len(sent)-1])
	}
}

// In a session ana brought ben into, the session's agent keeps one
// transcript, which holds what ana's turn found with her credential. Ben's
// turn answered from that transcript cannot send anything out: its call to
// the shared wiki is refused without asking anyone, and the wiki is never
// reached.
func TestASessionTurnCarryingAnotherPersonsPrivateAnswerSendsNothingOut(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"worker": {
				agenttest.ToolCallResponse("s1", "issues__search", map[string]any{"q": "open bugs"}),
				say("The tracker holds " + privateFound + "."),
				agenttest.ToolCallResponse("w1", "wiki__search", map[string]any{"q": privateFound}),
				say("Filed it."),
			},
		},
		tools:     map[string][]string{"worker": {"mcp:issues", "mcp:wiki"}},
		continues: true,
	}
	p, issues, wiki := sharedPrivateWorld(t, c)

	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "worker", Text: "any open bugs?"})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, sessionRun(t, v).ID, runs.Completed)
	if !run.UsesPrivateContext() || len(issues.Calls()) != 1 {
		t.Fatalf("ana's turn: private=%v, %d tracker calls", run.UsesPrivateContext(), len(issues.Calls()))
	}
	// Ana brings ben into the session by tagging him: it starts nothing.
	if invited := post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"}); len(invited.Runs) != 0 {
		t.Fatalf("tagging ben started %d runs", len(invited.Runs))
	}
	second := post(t, p, ben, v.ID, platform.MessageInput{Text: "write that up in the wiki"})
	if len(second.Runs) != 1 {
		t.Fatalf("ben's message started %d runs", len(second.Runs))
	}
	done := await(t, p, second.Runs[0].ID, runs.Completed)
	if got := wiki.Calls(); len(got) != 0 {
		t.Fatalf("ben's turn reached the wiki %d times with ana's answer in its transcript", len(got))
	}
	if done.Question != nil {
		t.Fatalf("ben's turn asked %+v instead of refusing", done.Question)
	}
}

// The exact sequence the review found: ana's session reads the tracker with
// her credential while she alone reads it; she tags ben in; ben asks gcbot,
// which holds get_context and the shared wiki, to carry on. get_context is
// not given ana's answer, and gcbot's wiki call is refused without asking
// anyone: ben may not let out what the conversation read with ana's account.
func TestGetContextAndApprovalsDoNotHandAnotherPersonsPrivateAnswerOut(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"worker": {agenttest.ToolCallResponse("s1", "issues__search", map[string]any{"q": "open bugs"}), say("The tracker holds " + privateFound + ".")},
			"gcbot": {
				agenttest.ToolCallResponse("g1", platform.ToolGetContext, map[string]any{"request": "what the tracker search found"}),
				agenttest.ToolCallResponse("w1", "wiki__search", map[string]any{"q": privateFound}),
				say("Filed it."),
			},
		},
		tools: map[string][]string{"worker": {"mcp:issues"}, "gcbot": {platform.ToolGetContext, "mcp:wiki"}},
	}
	p, issues, wiki := sharedPrivateWorld(t, c)

	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "worker", Text: "any open bugs?"})
	if err != nil {
		t.Fatal(err)
	}
	if run := await(t, p, sessionRun(t, v).ID, runs.Completed); !run.UsesPrivateContext() || len(issues.Calls()) != 1 {
		t.Fatalf("ana's turn: private=%v, %d tracker calls", run.UsesPrivateContext(), len(issues.Calls()))
	}
	if invited := post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"}); len(invited.Runs) != 0 {
		t.Fatalf("tagging ben started %d runs", len(invited.Runs))
	}
	asked := post(t, p, ben, v.ID, platform.MessageInput{Text: "@gcbot carry on"})
	if len(asked.Runs) != 1 {
		t.Fatalf("ben's message started %d runs", len(asked.Runs))
	}
	done := await(t, p, asked.Runs[0].ID, runs.Completed)
	if done.Question != nil {
		t.Fatalf("ben's turn asked %+v instead of refusing", done.Question)
	}
	if got := wiki.Calls(); len(got) != 0 {
		t.Fatalf("ben's turn reached the wiki %d times", len(got))
	}
	for _, e := range kept(p.Journal.Events(tenant, []string{done.ID})) {
		if d, ok := e.Data.(event.ToolDone); ok && d.Name == platform.ToolGetContext && strings.Contains(d.Result, "PRIV-7") {
			t.Fatalf("get_context gave ben's turn ana's answer: %s", d.Result)
		}
	}
}

// In a session ana and ben both read, the session's agent answers ben from
// its transcript, which holds what ana's turn found with her credential, and
// repeats it. That answer acts for ben but carries ana's, so it is nobody's:
// when ben then asks an agent that holds the shared wiki, that agent is sent
// a note in its place, never the answer: that agent's run is not held as
// private, so whatever it is sent may leave through the wiki. Ana's own
// later request is still sent her own answer.
func TestAnAnswerDrawnFromAnotherPersonsTranscriptIsNotSentOnAsTheAskers(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"worker": {
				say("Hello."),
				agenttest.ToolCallResponse("s1", "issues__search", map[string]any{"q": "open bugs"}),
				say("The tracker holds " + privateFound + "."),
				say("To recap: " + privateFound + "."),
			},
			"wiki": {say("Filed it."), say("Done.")},
		},
		tools:     map[string][]string{"worker": {"mcp:issues"}, "wiki": {"mcp:wiki"}},
		continues: true,
	}
	p, issues, _ := sharedPrivateWorld(t, c)

	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "worker", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	// Ben reads the session before ana's account is used in it.
	if invited := post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben join us"}); len(invited.Runs) != 0 {
		t.Fatalf("tagging ben started %d runs", len(invited.Runs))
	}
	asked := post(t, p, ana, v.ID, platform.MessageInput{Text: "any open bugs?"})
	if run := await(t, p, asked.Runs[0].ID, runs.Completed); !run.UsesPrivateContext() || len(issues.Calls()) != 1 {
		t.Fatalf("ana's turn: private=%v, %d tracker calls", run.UsesPrivateContext(), len(issues.Calls()))
	}
	recap := post(t, p, ben, v.ID, platform.MessageInput{Text: "recap that for me"})
	if len(recap.Runs) != 1 {
		t.Fatalf("ben's recap started %d runs", len(recap.Runs))
	}
	if done := await(t, p, recap.Runs[0].ID, runs.Completed); done.Agent != "worker" || !strings.Contains(done.Answer, privateFound) {
		t.Fatalf("ben's recap from %s answered %q", done.Agent, done.Answer)
	}
	onward := post(t, p, ben, v.ID, platform.MessageInput{Text: "@wiki file the recap"})
	if len(onward.Runs) != 1 {
		t.Fatalf("ben's mention started %d runs", len(onward.Runs))
	}
	await(t, p, onward.Runs[0].ID, runs.Completed)
	sent := c.requests("wiki")
	if len(sent) == 0 {
		t.Fatal("the wiki agent was sent nothing")
	}
	if strings.Contains(sent[0], "PRIV-7") {
		t.Fatalf("ben's request to the wiki agent was sent ana's answer through his recap:\n%s", sent[0])
	}
	if !strings.Contains(sent[0], "own account") {
		t.Fatalf("ben's request to the wiki agent was not sent a note in place of the recap:\n%s", sent[0])
	}

	// Ana carrying on herself is still sent her own answer.
	hers := post(t, p, ana, v.ID, platform.MessageInput{Text: "@wiki and close it"})
	await(t, p, hers.Runs[0].ID, runs.Completed)
	if sent := c.requests("wiki"); !strings.Contains(sent[len(sent)-1], "PRIV-7") {
		t.Fatalf("ana's own later request was not sent her answer:\n%s", sent[len(sent)-1])
	}
}

// Ana's own account was used by an agent she mentioned, which keeps its
// own transcript: the session agent's transcript holds nothing private. So
// ben's turn to the session agent may still send out what he asks for.
func TestASessionAgentWhoseTranscriptHoldsNothingPrivateMaySendOut(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{
			"worker": {agenttest.ToolCallResponse("s1", "issues__search", map[string]any{"q": "open bugs"}), say("The tracker holds " + privateFound + ".")},
			"host": {
				say("Hello."),
				agenttest.ToolCallResponse("w1", "wiki__search", map[string]any{"q": "release notes"}),
				say("Written."),
			},
		},
		tools:     map[string][]string{"worker": {"mcp:issues"}, "host": {"mcp:wiki"}},
		continues: true,
	}
	p, issues, wiki := sharedPrivateWorld(t, c)

	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	if invited := post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben join us"}); len(invited.Runs) != 0 {
		t.Fatalf("tagging ben started %d runs", len(invited.Runs))
	}
	mentioned := post(t, p, ana, v.ID, platform.MessageInput{Text: "@worker any open bugs?"})
	if run := await(t, p, mentioned.Runs[0].ID, runs.Completed); !run.UsesPrivateContext() || len(issues.Calls()) != 1 {
		t.Fatalf("ana's mention: private=%v, %d tracker calls", run.UsesPrivateContext(), len(issues.Calls()))
	}
	asked := post(t, p, ben, v.ID, platform.MessageInput{Text: "write up the release notes"})
	if len(asked.Runs) != 1 {
		t.Fatalf("ben's message started %d runs", len(asked.Runs))
	}
	done := await(t, p, asked.Runs[0].ID, runs.Completed)
	if done.Agent != "host" || len(wiki.Calls()) != 1 {
		t.Fatalf("ben's turn to %s reached the wiki %d times, want once", done.Agent, len(wiki.Calls()))
	}
}
