package platform

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/spec"
)

func TestInstallingLeavesOutAgentsNoModelCanRun(t *testing.T) {
	ctx, who := t.Context(), admin("acme")
	p, _ := configured(t, Config{PreinstallBuiltins: true, ShipBuiltins: true})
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
		if a.Name == BuiltinApprover {
			if !strings.Contains(a.ModelIssue, "structured output") || a.Provider != "" || a.Model != "" {
				t.Fatalf("blocked agent %+v", a)
			}
		} else if a.Provider != "chat" || len(a.Fallbacks) != 0 || a.ModelIssue != "" {
			t.Fatalf("unexpected chain %+v", a)
		}
	}
	// The agents a configured model can run are installed; the others wait,
	// saying why.
	out, err := p.InstallPackage(ctx, who, BuiltinPackage)
	if err != nil || len(out.Added) != len(packages[0].Agents)-1 || !out.Package.Installed {
		t.Fatalf("install: %+v, %v", out, err)
	}
	if _, err = p.Catalog().Get(ctx, who.Tenant, BuiltinApprover, 0); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("@%s was installed with no model to run it: %v", BuiltinApprover, err)
	}
	// The first compatible model for structured output lies beyond the fallback limit.
	for _, name := range []string{"second", "third", "fourth", "fifth"} {
		set(name, "gpt-4-turbo")
	}
	set("schema", "gpt-4.1")
	installForTest(t, p, who.Tenant, BuiltinPackage)
	for _, name := range []string{BuiltinApprover, BuiltinWriter} {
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
	if _, err = p.ResetAgent(ctx, who, BuiltinApprover, 0); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("reset: %v", err)
	}
	if _, err = p.RemovePackage(ctx, who, BuiltinPackage, false); err != nil {
		t.Fatal(err)
	}
}

// structuredSpec is an agent that answers in a schema, on the models of chain
// in order.
func structuredSpec(chain []wire.ModelRef) wire.AgentSpec {
	return wire.AgentSpec{
		Name: "judge", Provider: chain[0].Provider, Model: chain[0].Model, Fallbacks: slices.Clone(chain[1:]),
		SystemPrompt: "Judge it.", Output: &wire.Output{Schema: json.RawMessage(`{"type":"object","properties":{"verdict":{"type":"string"}},"required":["verdict"]}`)},
	}
}

func TestPinnedModelRequirements(t *testing.T) {
	ctx, who := t.Context(), admin("acme")
	p, _ := configured(t, Config{PreinstallBuiltins: true, ShipBuiltins: true})
	if _, err := p.SetModelProvider(ctx, who, "team", ModelProviderInput{Kind: KindOpenAI, Key: "test"}); err != nil {
		t.Fatal(err)
	}
	s := structuredSpec([]wire.ModelRef{{Provider: "team", Model: "gpt-4-turbo"}, {Provider: "team", Model: "gpt-4.1"}, {Provider: "team", Model: "text-embedding-3"}})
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

func TestPrivateModelCapabilitiesStayWithProviderAndWorkspace(t *testing.T) {
	ctx := t.Context()
	p, _ := configured(t, Config{PreinstallBuiltins: true, ShipBuiltins: true})
	in := ModelProviderInput{Kind: KindOpenAI, BaseURL: "http://localhost:8000/v1", Model: "private"}
	set := func(tenant, name string, in ModelProviderInput) {
		t.Helper()
		if _, err := p.SetModelProvider(ctx, admin(tenant), name, in); err != nil {
			t.Fatal(err)
		}
	}
	set("acme", "first", in)
	set("globex", "second", in)
	in.ModelCapabilities = spec.ModelCapabilities{"private": {"streaming", "tools", "structured_output"}}
	set("acme", "second", in)
	s := structuredSpec([]wire.ModelRef{{Provider: "first", Model: "private"}, {Provider: "second", Model: "private"}})
	def, err := wire.EvaluationDefinition(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.resolveModel(runtime.Request{Tenant: "acme", Definition: def})
	if err != nil || got.Definition.Spec.Provider != workspaceRef("acme", "second") || len(got.Definition.Spec.Fallbacks) > 0 {
		t.Fatalf("selected %s: %v", got.Definition.Spec.Provider, err)
	}
	if _, err = p.resolveModel(runtime.Request{Tenant: "globex", Definition: def}); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("undeclared model: %v", err)
	}
	if _, err = p.InstallPackage(ctx, admin("globex"), BuiltinPackage); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("cross-workspace declaration: %v", err)
	}
	installForTest(t, p, "acme", BuiltinPackage)
	in.Model = "gpt-4-turbo"
	in.ModelCapabilities = spec.ModelCapabilities{in.Model: {"streaming", "tools", "structured_output"}}
	set("acme", "second", in)
	s.Provider, s.Model, s.Fallbacks = "second", in.Model, nil
	if err = p.checkChosenModels("acme", s); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("declaration expanded known model: %v", err)
	}
}
