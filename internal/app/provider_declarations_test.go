package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// Only a declared block that allows a native tool is offered to the platform
// as a native model: default deny.
func TestOnlyABlockThatAllowsANativeToolIsANativeModel(t *testing.T) {
	cfg := spec.Config{Platforms: []spec.Platform{{Metadata: spec.Metadata{Name: "default"}, Spec: spec.PlatformSpec{Models: []spec.Model{
		{Slot: spec.Slot{Kind: "google", Block: json.RawMessage(`{"key": {"ref": "env:K"}, "native_tools": ["web_search"]}`)}, ModelShared: spec.ModelShared{Name: "gemini"}},
		{Slot: spec.Slot{Kind: "anthropic", Block: json.RawMessage(`{"key": {"ref": "env:K"}}`)}, ModelShared: spec.ModelShared{Name: "claude"}},
	}}}}}
	ext, err := fileExtensions(t.Context(), Options{}, cfg, credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ext.Providers["gemini"] == nil || ext.Providers["claude"] == nil {
		t.Fatalf("providers = %v", ext.ProviderNames())
	}
	if _, ok := ext.Native["claude"]; ok {
		t.Fatal("a block that allows no native tool is a native model")
	}
	if n, ok := ext.Native["gemini"]; !ok || !slices.Equal(n.Allowed, []string{spec.NativeWebSearch}) {
		t.Fatalf("native = %+v", ext.Native)
	}
}

// Health reads a workload identity's token and nothing more: no key is
// resolved, even where the environment holds one, and no vendor is called.
func TestWorkloadIdentityIsCheckedByItsTokenNotAnAPIKey(t *testing.T) {
	keys := credref.Resolver{LookupEnv: func(name string) (string, bool) {
		t.Errorf("read %s from the environment", name)
		return "sk-operator", true
	}}
	for _, kind := range []string{"openai", "anthropic"} {
		// A vendor that is called fails the test.
		vendor := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			t.Errorf("%s: called %s", kind, r.URL.Path)
		}))
		defer vendor.Close()
		token := filepath.Join(t.TempDir(), "token")
		b := spec.ModelBlock{BaseURL: vendor.URL, WorkloadIdentity: &spec.WorkloadIdentity{Source: spec.WorkloadSourceFile, TokenFile: token}}
		probe := modelProbe(kind, b, keys)
		if probe == nil {
			t.Fatalf("%s: workload identity is not checked", kind)
		}
		if err := probe(t.Context()); err == nil {
			t.Errorf("%s: healthy with no identity token", kind)
		}
		if err := os.WriteFile(token, []byte("header.payload.signature"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := probe(t.Context()); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestDeclaredBuiltinModels(t *testing.T) {
	cfg := spec.Config{Platforms: []spec.Platform{{Spec: spec.PlatformSpec{Models: []spec.Model{
		{Slot: spec.Slot{Kind: "google"}, ModelShared: spec.ModelShared{Name: "gemini"}},
		{Slot: spec.Slot{Kind: "openai", Block: json.RawMessage(`{"base_url":"http://localhost:8000/v1"}`)}, ModelShared: spec.ModelShared{Name: "local"}},
		{Slot: spec.Slot{Kind: "groq"}, ModelShared: spec.ModelShared{Name: "groq", BuiltinModel: "custom", ModelCapabilities: spec.ModelCapabilities{"custom": {"streaming", "tools"}}}},
	}}}}}
	if features := declaredModelCapabilities(cfg)["groq"]["custom"]; !slices.Equal(features, []string{"streaming", "tools"}) {
		t.Fatalf("features %v", features)
	}
	got := declaredBuiltinModels(cfg)
	if model, ok := got["local"]; !ok || model != "" || got["groq"] != "custom" || len(got) != 2 {
		t.Fatalf("overrides %v", got)
	}
}
