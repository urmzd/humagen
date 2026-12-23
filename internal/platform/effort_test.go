package platform

import (
	"context"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/spec"
)

// An agent's effort reaches its own primary model when that model takes it,
// and is dropped when the run moves to another model or the model takes no
// such effort, so the run answers at the model's default instead of failing.
func TestEffortReachesOnlyAPrimaryThatTakesIt(t *testing.T) {
	p, _ := configured(t, Config{})
	ctx := context.Background()
	for _, kind := range []string{KindAnthropic, KindOpenAI} {
		if _, err := p.SetModelProvider(ctx, admin("acme"), kind, ModelProviderInput{Kind: kind, Key: "sk", ModelCapabilities: spec.ModelCapabilities{"claude-sonnet-5-5": {"streaming"}}}); err != nil {
			t.Fatal(err)
		}
	}
	effortOf := func(spec native.Spec) string {
		t.Helper()
		req, err := p.resolveModel(runtime.Request{Tenant: "acme", Definition: native.Revision{Name: spec.Name, Version: "1.0.0", Spec: spec}})
		if err != nil {
			t.Fatal(err)
		}
		return req.Definition.Spec.Effort
	}
	sonnet := native.Spec{Name: "thinker", Provider: KindAnthropic, Model: "claude-sonnet-5-5", Effort: "high"}
	if got := effortOf(sonnet); got != "high" {
		t.Fatalf("on a model that takes it, effort = %q", got)
	}
	unknown := sonnet
	unknown.Provider, unknown.Model = KindOpenAI, "claude-sonnet-5-5"
	if got := effortOf(unknown); got != "" {
		t.Fatalf("on a model the catalog does not know, effort = %q", got)
	}
	// Google is not enabled, so the chain is cut to its fallback, which no
	// effort was set for: it runs at its default.
	moved := native.Spec{Name: "thinker", Provider: KindGoogle, Model: "gemini-3-flash-preview", Effort: "high", Fallbacks: []native.ModelRef{{Provider: KindAnthropic, Model: "claude-sonnet-5-5"}}}
	if got := effortOf(moved); got != "" {
		t.Fatalf("on a fallback with no effort of its own, effort = %q", got)
	}
}

// A turn runs with the effort its pinned revision carries.
func TestATurnTakesItsRevisionsEffort(t *testing.T) {
	p, _ := configured(t, Config{})
	ctx := context.Background()
	if _, err := p.SetModelProvider(ctx, admin("acme"), KindAnthropic, ModelProviderInput{Kind: KindAnthropic, Key: "sk"}); err != nil {
		t.Fatal(err)
	}
	rev, err := p.Agents.Create(ctx, "acme", wire.AgentSpec{Name: "thinker", Provider: KindAnthropic, Model: "claude-sonnet-5-5", SystemPrompt: "Think.", Effort: "medium"}, "ada")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := p.withEffort(runtime.Request{Tenant: "acme", Definition: native.Revision{Name: "thinker", Version: wire.VersionOf(rev.Rev), Spec: native.Spec{Name: "thinker", Provider: KindAnthropic, Model: "claude-sonnet-5-5"}}})
	if req.Definition.Spec.Effort != "medium" {
		t.Fatalf("effort = %q", req.Definition.Spec.Effort)
	}
}

// Each model in a chain runs at its own effort: a fallback's reaches the SDK
// when the model takes it and is dropped when it does not, and a chain cut
// to its fallback runs that fallback at the effort chosen for it.
func TestEachModelInAChainRunsAtItsOwnEffort(t *testing.T) {
	p, _ := configured(t, Config{})
	ctx := context.Background()
	for _, kind := range []string{KindAnthropic, KindOpenAI} {
		if _, err := p.SetModelProvider(ctx, admin("acme"), kind, ModelProviderInput{Kind: kind, Key: "sk", ModelCapabilities: spec.ModelCapabilities{"claude-sonnet-5-5": {"streaming"}}}); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(spec native.Spec) native.Spec {
		t.Helper()
		req, err := p.resolveModel(runtime.Request{Tenant: "acme", Definition: native.Revision{Name: spec.Name, Version: "1.0.0", Spec: spec}})
		if err != nil {
			t.Fatal(err)
		}
		return req.Definition.Spec
	}
	chain := native.Spec{Name: "thinker", Provider: KindAnthropic, Model: "claude-sonnet-5-5", Effort: "low", Fallbacks: []native.ModelRef{
		{Provider: KindAnthropic, Model: "claude-haiku-5-5", Effort: "high"},
		{Provider: KindOpenAI, Model: "claude-sonnet-5-5", Effort: "high"},
	}}
	got := resolve(chain)
	if got.Effort != "low" {
		t.Errorf("the primary runs at %q, want low", got.Effort)
	}
	if want := p.takesEffort("acme", KindAnthropic, "claude-haiku-5-5", "high"); (got.Fallbacks[0].Effort == "high") != want {
		t.Errorf("a fallback that takes high runs at %q (catalog takes it: %v)", got.Fallbacks[0].Effort, want)
	}
	if got.Fallbacks[1].Effort != "" {
		t.Errorf("a fallback the catalog does not know runs at %q, want its default", got.Fallbacks[1].Effort)
	}
	// Google is not enabled, so the chain is cut to its fallback, which runs
	// at the effort chosen for it.
	moved := native.Spec{Name: "thinker", Provider: KindGoogle, Model: "gemini-3-flash-preview", Effort: "low", Fallbacks: []native.ModelRef{{Provider: KindAnthropic, Model: "claude-sonnet-5-5", Effort: "high"}}}
	if got := resolve(moved); got.Effort != "high" {
		t.Errorf("a chain cut to its fallback runs it at %q, want high", got.Effort)
	}
}
