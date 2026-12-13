package platform

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/webtools"
)

// The entry agent answers a question about the public web itself: it holds
// web_search and web_fetch, cites what it read, and is told to keep private
// content out of a query or an address. Both are tools that always leave the
// platform (leavesAlways), so the person holds them once the run has their
// private context (TestAWebCallWaitsForThePersonAfterTheirOwnNotes).
func TestTheEntryAgentSearchesTheWebItself(t *testing.T) {
	spec := (&Platform{}).entrySpec(wire.AgentSpec{})
	for _, tool := range WebTools() {
		if !slices.Contains(spec.Tools, tool) {
			t.Fatalf("the entry agent lacks %s: %v", tool, spec.Tools)
		}
		if !slices.Contains(leavesAlways, tool) {
			t.Fatalf("%s is not held after private context", tool)
		}
	}
	for _, want := range []string{
		"cite each claim with the address you read",
		"Never put private conversation, file or plugin content in a search query or an address.",
		"call a listed agent made for it, such as a researcher or the analyst",
	} {
		if !strings.Contains(spec.SystemPrompt, want) {
			t.Fatalf("the entry prompt does not say %q", want)
		}
	}
	if strings.Contains(spec.SystemPrompt, "delegate to a specialist with web access") {
		t.Fatal("the entry prompt still sends web questions away")
	}
}

// A run given the person's own notes or skill (a ContextFlags mark from
// admission) holds a web call for that person, who sees its arguments, so a
// page cannot have the entry agent send the notes on. A tool that leaves
// the run but stays in the workspace is not held for the mark alone.
func TestAWebCallWaitsForThePersonAfterTheirOwnNotes(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	tag := wire.NewEvent(wire.Raise{ID: "notes-turn", Tenant: "t", Agent: BuiltinEntry, Origin: runs.OriginAPI, Text: "hi", Actor: event.Actor{ID: "ana", User: "ana"}, At: time.Now()})
	id := runtime.RunID(tag.Tenant, tag.ID)
	if err := p.Runs.Record(id, tag, 1); err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{Tenant: "t", RunID: id, Definition: native.Revision{Spec: native.Spec{Name: BuiltinEntry}}}
	type approver interface {
		Approval(sdktypes.ToolCallPart) (native.ApprovalRequest, bool)
	}
	held := func(name string, tool sdktypes.Tool, category operations.Category) (native.ApprovalRequest, bool) {
		t.Helper()
		return p.operationTool(req, tool, SystemTool{Name: name, Category: category}).(approver).Approval(sdktypes.ToolCallPart{Name: name})
	}
	fetch := p.webFetchTool(req)
	if _, needed := held(ToolWebFetch, fetch, operations.ReadContext); needed {
		t.Fatal("a web call is held in a run with no private context")
	}
	if err := p.ContextFlags.Mark("t", id); err != nil {
		t.Fatal(err)
	}
	q, needed := held(ToolWebFetch, fetch, operations.ReadContext)
	if !needed || !slices.Equal(q.Approvers, []string{"ana"}) {
		t.Fatalf("after ana's own notes a web call is held = %v for %v, want held for ana", needed, q.Approvers)
	}
	probe := func(name string) sdktypes.Tool {
		return &sdktypes.ToolFunc{Def: sdktypes.ToolDef{Name: name}, Fn: func(context.Context, map[string]any) (string, error) { return "", nil }}
	}
	if _, needed := held("publish_probe", probe("publish_probe"), operations.PublishArtifacts); needed {
		t.Fatal("a tool that stays in the workspace is held for the notes mark alone")
	}
	// The shell's network is the egress allowlist's to bound: holding it on
	// the mark would ask for every command of a coding turn.
	if _, needed := held(ToolShell, probe(ToolShell), operations.WriteFiles); needed {
		t.Fatal("the shell is held for the notes mark alone")
	}
}

// Where chat goes through the model data guard, which refuses a request
// over 64 KiB, web_fetch returns a shorter page and says so, so one read does
// not fail the entry agent's next request.
func TestWebFetchReturnsLessWhenChatIsGuarded(t *testing.T) {
	open := &Platform{}
	guarded := &Platform{cfg: Config{ProtectedChat: &ProtectedChat{}}}
	if open.webTextLimit() != webtools.MaxText || guarded.webTextLimit() != guardedWebText {
		t.Fatalf("limits: open %d, guarded %d", open.webTextLimit(), guarded.webTextLimit())
	}
	if d := guarded.webFetchTool(runtime.Request{}).Definition().Description; !strings.Contains(d, "up to about 8000 characters, and about 20000 in all") {
		t.Fatalf("the guarded tool does not say its limits: %s", d)
	}
	long := webtools.Page{Text: strings.Repeat("é", guardedWebText)}
	clipped := clipPage(long, guardedWebText)
	if len(clipped.Text) > guardedWebText || !clipped.Truncated || !utf8.ValidString(clipped.Text) {
		t.Fatalf("clipped to %d bytes, truncated %v, valid %v", len(clipped.Text), clipped.Truncated, utf8.ValidString(clipped.Text))
	}
	if short := clipPage(webtools.Page{Text: "short"}, guardedWebText); short.Truncated || short.Text != "short" {
		t.Fatalf("a short page changed: %+v", short)
	}
}

// A guarded turn's pages fit the room left in its requests, counted as they
// appear there: a page of newlines and quotes, which encoding grows, is cut
// further, and once the room is gone a read says so instead of failing the
// next request.
func TestAGuardedPageFitsTheRoomLeftInTheTurn(t *testing.T) {
	code := webtools.Page{URL: "https://example.com/x", Text: strings.Repeat("if a < b && \"q\" {\n", 600)}
	code = clipPage(code, guardedWebText)
	result, cost, ok := fitPage(code, guardedWebBudget)
	if !ok || cost > guardedWebBudget || cost != requestBytes(result) {
		t.Fatalf("a code page: ok %v, cost %d of %d", ok, cost, guardedWebBudget)
	}
	if strings.Contains(result, `\u0026`) || strings.Contains(result, `\u003c`) {
		t.Fatal("& and < are escaped, which takes six bytes each")
	}
	small, smallCost, ok := fitPage(code, 4_000)
	if !ok || smallCost > 4_000 || !strings.Contains(small, `"truncated":true`) {
		t.Fatalf("a page cut to the room left: ok %v, cost %d", ok, smallCost)
	}
	if _, _, ok := fitPage(code, minWebPage-1); ok {
		t.Fatal("a page was returned with no room left")
	}
}
