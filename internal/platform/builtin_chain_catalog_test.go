package platform

import (
	"testing"

	"github.com/urmzd/humagen-sdk/agent/provider/catalog"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
)

// Every model the built-in chain names is declared in the Humagen SDK's catalog, with
// a context window, an output cap and a rate card, and none is superseded.
func TestBuiltinChainModelsAreKnownAndPriced(t *testing.T) {
	want := []string{"anthropic/claude-sonnet-5-5", "openai/gpt-6.2-sol", "google/gemini-4-hydrogen"}
	if len(BuiltinChain) != len(want) {
		t.Fatalf("chain has %d models, want %d", len(BuiltinChain), len(want))
	}
	for i, ref := range BuiltinChain {
		if got := ref.Provider + "/" + ref.Model; got != want[i] {
			t.Fatalf("chain[%d] = %s, want %s", i, got, want[i])
		}
		caps, ok := catalog.Lookup(sdktypes.ProviderName(ref.Provider), ref.Model)
		if !ok || !caps.Known {
			t.Fatalf("%s/%s is not a declared model: %+v", ref.Provider, ref.Model, caps)
		}
		if caps.ContextWindow <= 0 || caps.MaxOutputTokens <= 0 {
			t.Errorf("%s/%s has no context window or output cap: %+v", ref.Provider, ref.Model, caps)
		}
		if caps.Pricing.InputPerMTok <= 0 || caps.Pricing.OutputPerMTok <= 0 {
			t.Errorf("%s/%s is unpriced: %+v", ref.Provider, ref.Model, caps.Pricing)
		}
		if ref.Provider == "google" {
			o, ok := catalog.LookupOffering("google-vertex", sdktypes.ProviderName(ref.Provider), ref.Model)
			if !ok || o.ID == "" {
				t.Errorf("%s/%s has no Vertex AI offering", ref.Provider, ref.Model)
			}
		}
		if next, ok := catalog.Successor(sdktypes.ProviderName(ref.Provider), ref.Model); ok {
			t.Errorf("%s/%s is superseded by %s", ref.Provider, ref.Model, next)
		}
	}
}
