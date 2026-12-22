package platform

import (
	"slices"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
)

// The code agent writes only in a run that is not a review: a review, one it
// was called into, one that became a review, and a run nothing can be read
// of are held to reading. A workspace's own agent keeps what it was granted.
func TestTheCodeAgentOnlyReadsInAReview(t *testing.T) {
	p, _, _, _ := reviewFixture(t)
	const pull = "github://acme/site/pull/7"
	tagged := func(id, agent, shape string) event.Envelope {
		tag := wire.NewEvent(wire.Raise{ID: id, Tenant: "t", Agent: agent, Origin: "github", Channel: pull, Text: "look", Actor: event.Actor{ID: "octocat"}})
		wire.SetShape(&tag, shape)
		return tag
	}
	review, reply := shapeRecord(t, p, tagged("review-1", BuiltinCoder, wire.ShapeReview)), shapeRecord(t, p, tagged("reply-1", BuiltinCoder, wire.ShapeReply))
	became := shapeRun(t, p, "became", pull)
	if _, err := startReview(t, p, became, new(int)); err != nil {
		t.Fatal(err)
	}
	called := func(parent event.Envelope, id string) string {
		child, err := call.New(parent, call.Request{Key: id, Agent: BuiltinCoder, Text: "look", Mode: call.Subagent, CallID: id}, call.State{}, call.Limits{MaxDepth: 3, MaxFanOut: 3}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return shapeRecord(t, p, child).ID
	}
	own := wire.AgentSpec{Name: BuiltinCoder, Provider: "offline", Model: "offline", SystemPrompt: "Our own.", Tools: []string{ToolFileRead}}
	writes := coderWrites()
	offered := func(run string) []string {
		req := runtime.Request{Tenant: "t", RunID: run}
		req.Definition.Spec = turn.Spec{Name: BuiltinCoder, Tools: append([]string{ToolFileRead, ToolSubmitReview}, writes...)}
		got := p.withReviewReads(req).Definition.Spec.Tools
		if len(req.Definition.Spec.Tools) != len(writes)+2 {
			t.Fatal("the pinned definition was changed")
		}
		return got
	}
	// Until the workspace has the platform's agent there is no package to
	// read, and the run is held by its name.
	for name, tc := range map[string]struct {
		run  string
		only bool
	}{
		"a review":                            {review.ID, true},
		"a reply":                             {reply.ID, false},
		"called from a review":                {called(tagged("review-1", BuiltinCoder, wire.ShapeReview), "c1"), true},
		"called from a reply":                 {called(tagged("reply-1", BuiltinCoder, wire.ShapeReply), "c2"), false},
		"called from a reply become a review": {called(became.Tag(), "c3"), true},
		"no record of the run":                {"nowhere", true},
	} {
		got := offered(tc.run)
		if !slices.Contains(got, ToolFileRead) || !slices.Contains(got, ToolSubmitReview) {
			t.Errorf("%s: lost a tool that only reads: %v", name, got)
		}
		if has := slices.ContainsFunc(got, func(s string) bool { return slices.Contains(writes, s) }); has == tc.only {
			t.Errorf("%s: offered %v", name, got)
		}
	}
	if _, err := p.Agents.Create(t.Context(), "t", own, "ada"); err != nil {
		t.Fatal(err)
	}
	if got := offered(review.ID); !slices.Contains(got, ToolShell) {
		t.Errorf("a workspace's own agent lost its shell in a review: %v", got)
	}
}
