package app

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/urmzd/saige/agent/provider/anthropic"
	"github.com/urmzd/saige/agent/provider/catalog"
	"github.com/urmzd/saige/agent/provider/google"
	"github.com/urmzd/saige/agent/provider/openai"
	"github.com/urmzd/saige/agent/provider/retry"
	saigetypes "github.com/urmzd/saige/agent/types"

	"github.com/urmzd/saige/flow/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// The model kinds are built on saige's adapters, as fiber's built-in
// providers are, so a workspace model named like a built-in behaves like it:
// Anthropic sends prompt cache breakpoints (the short lifetime fiber uses by
// default) and Google reaches Gemini or Vertex AI. A local server such as
// Ollama serves the OpenAI API, so it is openai, and so is groq, whose block
// arrives with Groq's base URL and key filled in (spec.ModelDefaults). When fiber exposes its provider
// construction (an Endpoint with a key function), this file becomes a call
// to it.

// modelProvider builds a built-in model kind. The key is read when an agent
// is built, which is every turn, and is held only by the adapter that turn
// uses.
func modelProvider(kind, name string, b spec.ModelBlock, keys credref.Resolver) native.ProviderFunc {
	return modelProviderKey(kind, name, b, refKey(b, keys))
}

// refKey reads a declared model's key reference with keys; a model with no
// reference has no key.
func refKey(b spec.ModelBlock, keys credref.Resolver) platform.KeyFunc {
	return func(ctx context.Context) (string, error) {
		if !b.Key.Set() {
			return "", nil
		}
		return keys.Resolve(ctx, b.Key.Ref)
	}
}

// workspaceModel builds a provider a workspace's administrators set up
// (platform.ModelKinds.Build), with its key read by the platform.
func workspaceModel(kind, name string, b spec.ModelBlock, key platform.KeyFunc) native.ProviderFunc {
	return modelProviderKey(kind, name, spec.ModelDefaults(kind, b), key)
}

// anthropicAdapter builds the adapter an Anthropic model block asks for.
// effort is the agent's reasoning effort, empty for the model's default.
// envBaseURL is the address the SDK reads from ANTHROPIC_BASE_URL when the
// block names none. more is added last, for a test that points the adapter at
// its own server.
func anthropicAdapter(cfg anthropic.Config, b spec.ModelBlock, effort, envBaseURL string, more ...anthropic.Option) (*anthropic.Adapter, error) {
	var opts []anthropic.Option
	if b.BaseURL != "" {
		opts = append(opts, anthropic.WithBaseURL(b.BaseURL))
	}
	if eagerToolInput(b, envBaseURL) {
		opts = append(opts, anthropic.WithEagerToolInput())
	}
	opts = append(opts, more...)
	a, err := anthropic.New(cfg, opts...)
	if err != nil {
		return nil, err
	}
	// What the model allows decides the rest, so the adapter is built once
	// to read it and once more with what it adds.
	caps, n := a.Capabilities(), len(opts)
	// Anthropic takes an output cap on every request, and the adapter sends
	// 4096 tokens when it is given none: a document written in one tool call,
	// or the thinking before it, is cut off there and the run ends with
	// nothing. The cap is the block's max_output_tokens, or else the most the
	// model accepts, as it is for a provider that takes none. A budget is
	// settled after each call, so one call may pass it by up to this much
	// output. With neither, a model the catalog gives no limit for keeps the
	// adapter's 4096.
	limit := caps.MaxOutputTokens
	if n, set := outputCap(b, limit); set {
		limit = n
	}
	if limit > 0 {
		opts = append(opts, anthropic.WithMaxTokens(int64(limit)))
	}
	// The agent's effort is sent as output_config.effort with adaptive
	// thinking, to a model that lists it. The platform keeps an effort only
	// for such a model (resolveModel), and the adapter refuses every request
	// that carries one its model does not take, so any other runs at the
	// model's default here too.
	if effort != "" && caps.Supports(saigetypes.CapReasoningEffort) && slices.Contains(caps.ReasoningEfforts, effort) {
		opts = append(opts, anthropic.WithReasoningEffort(effort))
	}
	if caps.Supports(saigetypes.CapPromptCacheMarkers) {
		opts = append(opts, anthropic.WithPromptCachePolicy(anthropic.DefaultPromptCachePolicy(native.PromptCacheShort)))
	}
	if len(opts) > n {
		return anthropic.New(cfg, opts...)
	}
	return a, nil
}

// outputCap is the output cap a model block sets (max_output_tokens) for a
// model whose own limit is limit, which is zero for a model the catalog gives
// none. A block serves many models, and an adapter refuses a cap past its
// model's limit before any request is sent, so the cap is held to that limit.
// It reports false for a block that sets no cap.
func outputCap(b spec.ModelBlock, limit int) (int, bool) {
	if b.MaxOutputTokens == nil {
		return 0, false
	}
	n := *b.MaxOutputTokens
	if limit > 0 && n > limit {
		n = limit
	}
	return n, true
}

// outputLimit is the most output tokens the catalog says model takes behind
// a provider of kind, as the adapter of that kind reads it. Zero is a model
// it gives no limit for.
func outputLimit(kind saigetypes.ProviderName, model string) int {
	return catalog.MustLookup(kind, model).MaxOutputTokens
}

// eagerToolInput reports whether an Anthropic model is asked to send a tool's
// input as it writes it. Without it Anthropic holds each tool-input parameter
// back until it is whole, so a document written in one call arrives all at
// once and a person sees a step that says nothing until then. It is asked of
// Anthropic's own address only: a gateway may not know the field and refuse
// the request, whether the block names it (base_url) or the environment does
// (ANTHROPIC_BASE_URL, which the SDK reads when the block names none).
func eagerToolInput(b spec.ModelBlock, envBaseURL string) bool {
	return b.BaseURL == "" && envBaseURL == ""
}

// workspaceProbe checks a provider a workspace set up, spending no tokens
// (platform.ModelKinds.Probe).
func workspaceProbe(kind string, b spec.ModelBlock, key platform.KeyFunc) platform.Probe {
	return modelProbeKey(kind, spec.ModelDefaults(kind, b), key)
}

// modelProviderKey is modelProvider with its key read by key, when a turn
// builds the provider.
func modelProviderKey(kind, name string, b spec.ModelBlock, keyOf platform.KeyFunc) native.ProviderFunc {
	return func(s native.Spec) (saigetypes.Provider, error) {
		if s.Model == "" {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider with no model", native.ErrInvalid, s.Name, name)
		}
		key, err := keyOf(context.Background())
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
		}
		var p saigetypes.Provider
		switch kind {
		case "anthropic":
			var a *anthropic.Adapter
			a, err = anthropicAdapter(anthropic.Config{APIKey: key, Model: saigetypes.ModelID(s.Model)}, b, s.Effort, os.Getenv("ANTHROPIC_BASE_URL"))
			p = a
		case "google":
			var opts []google.Option
			if b.Vertex != nil {
				opts = append(opts, google.WithVertex(b.Vertex.Project, b.Vertex.Location))
			}
			// Sent as generationConfig.maxOutputTokens, which is 32 bits wide.
			if n, set := outputCap(b, outputLimit("google", s.Model)); set {
				opts = append(opts, google.WithGenerationConfig(google.GenerationConfig{
					MaxOutputTokens: int32(min(n, math.MaxInt32)), //nolint:gosec // G115: held to 32 bits here
				}))
			}
			p, err = google.New(context.Background(), google.Config{APIKey: key, Model: saigetypes.ModelID(s.Model)}, opts...)
		default:
			base := b.BaseURL
			if base == "" {
				base = native.DefaultOpenAIBaseURL
			}
			opts := []openai.Option{openai.WithBaseURL(base)}
			// Sent as max_completion_tokens. A server that speaks the OpenAI
			// API is read as openai, whichever vendor's models it hosts.
			if n, set := outputCap(b, outputLimit("openai", s.Model)); set {
				opts = append(opts, openai.WithMaxTokens(int64(n)))
			}
			p, err = openai.New(openai.Config{APIKey: key, Model: saigetypes.ModelID(s.Model)}, opts...)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q: %v", native.ErrInvalid, s.Name, err)
		}
		return retry.New(p, retry.DefaultConfig())
	}
}

// modelProbe checks a declared model for Health by listing the provider's
// models with its key: it proves the address answers and the key is
// accepted, and spends no tokens. Vertex has no check, since its
// credentials are the environment's, not a key.
func modelProbe(kind string, b spec.ModelBlock, keys credref.Resolver) platform.Probe {
	return modelProbeKey(kind, b, func(ctx context.Context) (string, error) {
		if !b.Key.Set() {
			return "", nil
		}
		v, err := keys.Resolve(ctx, b.Key.Ref)
		if err != nil || v == "" {
			return "", fmt.Errorf("key %s is not set", b.Key.Ref)
		}
		return v, nil
	})
}

// modelProbeKey is modelProbe with its key read by keyOf.
func modelProbeKey(kind string, b spec.ModelBlock, keyOf platform.KeyFunc) platform.Probe {
	if b.Vertex != nil {
		return nil
	}
	return func(ctx context.Context) error {
		key, err := keyOf(ctx)
		if err != nil {
			return err
		}
		var (
			url    string
			header = http.Header{}
		)
		switch kind {
		case "anthropic":
			url = strings.TrimSuffix(cmp.Or(b.BaseURL, "https://api.anthropic.com"), "/") + "/v1/models?limit=1"
			header.Set("x-api-key", key)
			header.Set("anthropic-version", "2023-06-01")
		case "google":
			url = "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1"
			header.Set("x-goog-api-key", key)
		default:
			url = strings.TrimSuffix(cmp.Or(b.BaseURL, native.DefaultOpenAIBaseURL), "/") + "/models"
			if key != "" {
				header.Set("Authorization", "Bearer "+key)
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		req.Header = header
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return fmt.Errorf("unreachable: %v", err)
		}
		_ = res.Body.Close()
		switch {
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			return fmt.Errorf("the key was refused (%d)", res.StatusCode)
		case res.StatusCode >= 400:
			return fmt.Errorf("answered %d", res.StatusCode)
		}
		return nil
	}
}

// declaredKinds is the kind of each model the spec's Platform documents
// declare, by name, so the console can show its logo. A kind that speaks the
// OpenAI API, such as groq, is openai.
func declaredKinds(cfg spec.Config) map[string]string {
	out := map[string]string{}
	for _, p := range cfg.Platforms {
		for _, m := range p.Spec.Models {
			switch m.Kind {
			case "anthropic", "google", "openai":
				out[m.Name] = m.Kind
			case "groq":
				out[m.Name] = "openai"
			}
		}
	}
	return out
}
