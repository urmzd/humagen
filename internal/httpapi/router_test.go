package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/join"
)

// The routing preview asks the router, which spends, only for a caller who
// may start runs (runs:write). Anyone else who may read agents is told what
// search found, and nothing is asked.
func TestTheRoutingPreviewAsksOnlyForSomeoneWhoMayStartRuns(t *testing.T) {
	var asked atomic.Int32
	f := newFixtureWith(t, platform.Config{Router: func(string) join.Asker {
		return join.AskerFunc(func(_ context.Context, c join.Candidate, _ string) (join.Decision, error) {
			asked.Add(1)
			return join.Decision{Agent: c.Name, Join: true, Reason: "Mine."}, nil
		})
	}})
	admin := f.machineAs(t, "svc-admin", "acme", everything...)
	want(t, f, admin, "POST", "/api/agents", `{"name":"ops","model":"offline","provider":"offline","system_prompt":"You run deployments."}`, http.StatusCreated)
	reader := f.machineAs(t, "rita", "acme", "humagen:agents:read", "humagen:projects:read")
	out := want(t, f, reader, "GET", "/api/join?q=why+did+the+deploy+fail", "", http.StatusOK)
	if asked.Load() != 0 {
		t.Fatalf("a reader's preview asked the router %d times", asked.Load())
	}
	for _, d := range out["decisions"].([]any) {
		if d.(map[string]any)["join"] == true {
			t.Fatalf("a reader's preview says an agent joins: %v", d)
		}
	}
	want(t, f, f.machineAs(t, "olga", "acme", operator...), "GET", "/api/join?q=why+did+the+deploy+fail", "", http.StatusOK)
	if asked.Load() == 0 {
		t.Fatal("an operator's preview did not ask the router")
	}
}

type silent struct{}

func (silent) Stream(context.Context, sdktypes.Request) (<-chan sdktypes.Delta, error) {
	return nil, errors.New("not asked in this test")
}

// The router has a route of its own, which takes clients:write. A
// workspace settings write never changes it, so an unrelated save cannot be
// refused for it or put back what another admin chose.
func TestTheRouterHasARouteOfItsOwn(t *testing.T) {
	f := newFixtureWith(t, platform.Config{Ext: platform.Extensions{Providers: map[string]native.ProviderFunc{
		"small": func(native.Spec) (sdktypes.Provider, error) { return silent{}, nil },
	}}})
	admin := f.machineAs(t, "svc-admin", "acme", everything...)
	editor := f.machineAs(t, "ed", "acme", "humagen:agents:read", "humagen:agents:write")
	want(t, f, editor, "PUT", "/api/settings/router", `{"enabled":true,"provider":"small","model":"tiny-1"}`, http.StatusForbidden)
	want(t, f, admin, "PUT", "/api/settings/router", `{"enabled":true,"provider":"nowhere","model":"tiny-1"}`, http.StatusBadRequest)
	got := want(t, f, admin, "PUT", "/api/settings/router", `{"enabled":true,"provider":"small","model":"tiny-1"}`, http.StatusOK)
	if got["enabled"] != true || got["provider"] != "small" || got["model"] != "tiny-1" {
		t.Fatalf("saved router = %v", got)
	}
	// An editor's save with a stale router keeps the saved one.
	saved := want(t, f, editor, "PUT", "/api/settings", `{"history":"recent","history_limit":9000,"title_agent":"","memory_agent":"","memory_auto_approve":false,"workspace_name":"","model_policies":[],"model_providers":[],"router":{"enabled":false,"provider":"","model":""}}`, http.StatusOK)
	if r := saved["router"].(map[string]any); r["enabled"] != true || r["model"] != "tiny-1" {
		t.Fatalf("a settings write changed the router to %v", r)
	}
}
