package platform

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/wire"
)

func TestStoreChecksRequirementsBeforeInstallingAnyAgent(t *testing.T) {
	ctx, who := t.Context(), admin("acme")
	p, _ := configured(t, Config{ShipBuiltins: true})
	set := func(name, model string) {
		t.Helper()
		if _, err := p.SetModelProvider(ctx, who, name, ModelProviderInput{Kind: KindOpenAI, Model: model, Key: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	set("chat", "gpt-4-turbo")
	set("vectors", "text-embedding-3-small")
	packages, err := p.StorePackages(ctx, who.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range packages[0].Agents {
		if a.Name == BuiltinSkillRunner {
			if !strings.Contains(a.ModelIssue, "structured output") || a.Provider != "" || a.Model != "" {
				t.Fatalf("blocked agent %+v", a)
			}
		} else if a.Provider != "chat" || len(a.Fallbacks) != 0 || a.ModelIssue != "" {
			t.Fatalf("unexpected chain %+v", a)
		}
	}
	if _, err = p.InstallPackage(ctx, who, "core"); !errors.Is(err, ErrStoreConflict) || !strings.Contains(err.Error(), BuiltinSkillRunner) || !strings.Contains(err.Error(), "structured output") {
		t.Fatalf("install: %v", err)
	}
	if _, err = p.Catalog().Get(ctx, who.Tenant, BuiltinWriter, 0); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("partial install: %v", err)
	}
	// The first compatible model for structured output lies beyond the fallback limit.
	for _, name := range []string{"second", "third", "fourth", "fifth"} {
		set(name, "gpt-4-turbo")
	}
	set("schema", "gpt-4.1")
	installForTest(t, p, who.Tenant, "core")
	for _, name := range []string{BuiltinSkillRunner, BuiltinApprover, BuiltinWriter} {
		r, err := p.Catalog().Get(ctx, who.Tenant, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if name == BuiltinWriter {
			if r.Spec.Provider != "chat" || len(r.Spec.Fallbacks) != wire.MaxFallbacks {
				t.Fatalf("writer chain %+v", r.Spec.Fallbacks)
			}
		} else if r.Spec.Provider != "schema" || len(r.Spec.Fallbacks) > 0 {
			t.Fatalf("%s runs on %s then %v", name, r.Spec.Provider, r.Spec.Fallbacks)
		}
	}
	if _, err = p.SetModelProviderEnabled(ctx, who, "schema", false); err != nil {
		t.Fatal(err)
	}
	if _, err = p.ResetAgent(ctx, who, BuiltinSkillRunner, 0); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("reset: %v", err)
	}
	if _, err = p.RemovePackage(ctx, who, "core", false); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedModelRequirements(t *testing.T) {
	ctx, who := t.Context(), admin("acme")
	p, _ := configured(t, Config{ShipBuiltins: true})
	if _, err := p.SetModelProvider(ctx, who, "team", ModelProviderInput{Kind: KindOpenAI, Key: "test"}); err != nil {
		t.Fatal(err)
	}
	s := skillRunnerSpec([]wire.ModelRef{{Provider: "team", Model: "gpt-4-turbo"}, {Provider: "team", Model: "gpt-4.1"}, {Provider: "team", Model: "text-embedding-3"}})
	if err := p.checkChosenModels(who.Tenant, s); err != nil {
		t.Fatalf("valid fallback: %v", err)
	}
	def, err := wire.EvaluationDefinition(s)
	if err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{Tenant: who.Tenant, Definition: def}
	got, err := p.resolveModel(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Definition.Spec.Model != "gpt-4.1" || len(got.Definition.Spec.Fallbacks) != 0 || len(req.Definition.Spec.Fallbacks) != 2 {
		t.Fatalf("resolved %+v", got.Definition.Spec)
	}
	s.Fallbacks = nil
	if err := p.checkChosenModels(who.Tenant, s); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("incompatible save: %v", err)
	}
	req.Definition.Spec.Fallbacks = nil
	if _, err = p.resolveModel(req); !errors.Is(err, ErrModelProvider) || !strings.Contains(err.Error(), "structured output") {
		t.Fatalf("explicit pin: %v", err)
	}
}
