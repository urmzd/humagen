package platform_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	turnrt "github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/settings"
)

// A Runtime in the configuration runs every turn in place of the native one,
// and is handed the pinned definition of the agent the run names.
func TestAConfiguredRuntimeRunsTheTurn(t *testing.T) {
	var turns atomic.Int32
	var pinned atomic.Value
	rt := turnrt.Func(func(ctx context.Context, def turnrt.Pinned, in turnrt.Input, emit func(context.Context, event.Body) error) (turnrt.Result, error) {
		turns.Add(1)
		pinned.Store(def)
		if err := emit(ctx, event.Text{Text: "from my runtime"}); err != nil {
			return turnrt.Result{}, err
		}
		return turnrt.Result{Text: "from my runtime"}, nil
	})
	p := startWith(t, platform.Config{Limits: call.Limits{}, Runtime: rt})

	r, err := p.Invoke(t.Context(), tag("run-rt", "helper"))
	if err != nil {
		t.Fatal(err)
	}
	got := await(t, p, r.ID, runs.Completed)
	if got.Answer != "from my runtime" {
		t.Fatalf("answer %q, want the configured runtime's", got.Answer)
	}
	if turns.Load() == 0 {
		t.Fatal("the configured runtime was never asked")
	}
	if def, _ := pinned.Load().(turnrt.Pinned); def.Name != "helper" || def.Version == "" {
		t.Fatalf("pinned %+v, want helper at a version", def)
	}
}

// A configured runtime is handed the run's history budget: the
// compaction_tokens its context was pinned with, through the sandbox.
func TestAConfiguredRuntimeIsHandedTheRunsCompactionBudget(t *testing.T) {
	var budget atomic.Value
	rt := turnrt.Func(func(ctx context.Context, def turnrt.Pinned, in turnrt.Input, emit func(context.Context, event.Body) error) (turnrt.Result, error) {
		budget.Store(in.Compaction)
		return turnrt.Result{Text: "ok"}, emit(ctx, event.Text{Text: "ok"})
	})
	p := startWith(t, platform.Config{Limits: call.Limits{}, Runtime: rt})
	if err := p.SetRunSettings(tenant, settings.Layer{Preferences: settings.Preferences{CompactionTokens: 50_000}}, nil); err != nil {
		t.Fatal(err)
	}

	r, err := p.Invoke(t.Context(), tag("run-rt-compact", "helper"))
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	got, _ := budget.Load().(*turnrt.Compaction)
	if got == nil || got.MaxInputTokens != 50_000 {
		t.Fatalf("compaction %+v, want the run's 50000 tokens", got)
	}
}

type scopeObservingModel struct {
	*agenttest.ScriptedProvider
	scope    func(context.Context) egressscope.Scope
	observed chan egressscope.Scope
}

func (m *scopeObservingModel) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	m.observed <- m.scope(ctx)
	return m.ScriptedProvider.Stream(ctx, req)
}

func TestTurnGuardScopeComesFromStoredPlacement(t *testing.T) {
	model := &scopeObservingModel{ScriptedProvider: &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{agenttest.TextResponse("ok")}}, observed: make(chan egressscope.Scope, 1)}
	p := startWith(t, platform.Config{AgentOptions: []native.Option{native.WithProvider("openai", func(native.Spec) (sdktypes.Provider, error) { return model, nil })}})
	model.scope = p.ModelEgressScope
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: "ada"}, platform.ProjectInput{Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{Name: "weather", Provider: "openai", Model: "gpt-4o-mini", SystemPrompt: "Describe clouds."}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "guard-project", Agent: "weather", Project: "Launch", Text: "Clouds."})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	if got := <-model.observed; got != (egressscope.Scope{Tenant: tenant, Project: "Launch"}) {
		t.Fatal("native provider received wrong guard scope", got)
	}
}
