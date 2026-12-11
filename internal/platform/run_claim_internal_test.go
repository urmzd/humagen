package platform

import (
	"context"
	"errors"
	"slices"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/personctx"
	"github.com/urmzd/humagen/pkg/runctx"
	runsettings "github.com/urmzd/humagen/pkg/settings"
)

// expansions records the context each tool group was expanded under.
type expansions struct{ ctxs []context.Context }

func (e *expansions) Expand(ctx context.Context, _, _ string) ([]sdktypes.Tool, bool, error) {
	e.ctxs = append(e.ctxs, ctx)
	return nil, false, nil
}

type noTools struct{}

func (noTools) Lookup(string) (sdktypes.Tool, error) { return nil, native.ErrNoSuchTool }

// A run's tool groups are expanded under the run's claim on its instance,
// though the context the turn was bound with was taken before the claim: a
// stdio server a group starts then runs in the run's instance, with the
// run's egress, and not in an instance of the provider's own with none. Once
// the run releases its instance, the claim is no longer handed out.
func TestARunsToolGroupsAreExpandedUnderItsClaim(t *testing.T) {
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	p, err := New(Config{Workspace: t.TempDir(), Sandbox: isolation.Sandbox{Leaser: leaser, Name: "test"}, SandboxContained: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	allow := []string{"api.github.com"}
	req := requestWith(t, runctx.New("ada", runsettings.Resolve(runsettings.Layer{Ceilings: runsettings.Ceilings{Egress: allow}}), personctx.Context{}))
	req.Tenant, req.RunID = "t", runtime.RunID("t", "tag-1")
	p.admitting.Store(req.RunID, admitted{tenant: "t", actor: event.Actor{ID: "ada", User: "ada"}})
	done := p.bindOperationContext(t.Context(), req)
	defer done()

	run := p.runInstances(t.Context(), req)
	if !run.Isolated() {
		t.Fatal("the run's claim is not isolated")
	}
	src := &expansions{}
	cat := &operationsCatalog{p: p, req: req, inner: noTools{}, groups: src}
	if _, err := cat.ToolGroup("mcp:github"); !errors.Is(err, native.ErrNoSuchToolGroup) {
		t.Fatalf("ToolGroup = %v", err)
	}
	if len(src.ctxs) != 1 {
		t.Fatalf("%d expansions, want 1", len(src.ctxs))
	}
	got, ok := isolation.RunFrom(src.ctxs[0])
	if !ok || got != run {
		t.Fatal("the group was expanded without the run's claim")
	}
	if egress := got.Request().Egress; !slices.Equal(egress, allow) {
		t.Fatalf("the claim's egress = %q, want %q", egress, allow)
	}
	if a, _ := event.ActorFrom(src.ctxs[0]); a.ID != "ada" {
		t.Fatalf("actor = %+v", a)
	}

	if err := run.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, _ = cat.ToolGroup("mcp:github")
	if _, ok := isolation.RunFrom(src.ctxs[1]); ok {
		t.Fatal("a released claim was handed to a later expansion")
	}
}
