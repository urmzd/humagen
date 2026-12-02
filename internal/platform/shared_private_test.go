package platform_test

import (
	"strings"
	"testing"

	"github.com/urmzd/saige/agent/agenttest"
	saigetypes "github.com/urmzd/saige/agent/types"

	"github.com/urmzd/humagen/internal/mcpfake"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/toolprovider"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/credentials"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/runs"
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
		says: map[string][][]saigetypes.Delta{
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
		says: map[string][][]saigetypes.Delta{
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
