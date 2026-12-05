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
	"github.com/urmzd/saige/agent/provider/workload"
	saigetypes "github.com/urmzd/saige/agent/types"

	"github.com/urmzd/saige/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// The model kinds are built on saige's adapters, as orchestration's built-in
// providers are, so a workspace model named like a built-in behaves like it:
// Anthropic sends prompt cache breakpoints (the short lifetime orchestration uses by
// default) and Google reaches Gemini or Vertex AI. A local server such as
// Ollama serves the OpenAI API, so it is openai, and so is groq, whose block
// arrives with Groq's base URL and key filled in (spec.ModelDefaults). When orchestration exposes its provider
// construction (an Endpoint with a key function), this file becomes a call
// to it.

// modelProvider builds a built-in model kind. The key is read when an agent
// is built, which is every turn, and is held only by the adapter that turn
// uses.
func modelProvider(kind, name string, b spec.ModelBlock, keys credref.Resolver) native.ProviderFunc {
	return (*modelWatch)(nil).modelProvider(kind, name, b, keys)
}

// modelProvider is the package's modelProvider with each failed call
// reported by w.
func (w *modelWatch) modelProvider(kind, name string, b spec.ModelBlock, keys credref.Resolver) native.ProviderFunc {
	return w.declaredModel(kind, name, b, keys)(nil)
}

// declaredModel builds a declared model block's provider for a turn that
// sends tools as native tools, none for a nil list. The block's workload
// identity is built once, so the provider with and without native tools
// shares one access token. Each failed call is reported by w.
func (w *modelWatch) declaredModel(kind, name string, b spec.ModelBlock, keys credref.Resolver) func(tools []saigetypes.ServerTool) native.ProviderFunc {
	id, err := workloadIdentity(kind, b, "")
	return func(tools []saigetypes.ServerTool) native.ProviderFunc {
		if err != nil {
			return func(s native.Spec) (saigetypes.Provider, error) {
				return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
			}
		}
		return modelProviderKey(kind, name, b, refKey(b, keys), id, w, tools)
	}
}

// nativeModel is a declared model block as its native tools need it: what
// it allows, and build, which makes the provider with tools sent as native
// tools.
func nativeModel(b spec.ModelBlock, build func(tools []saigetypes.ServerTool) native.ProviderFunc) platform.NativeModel {
	return platform.NativeModel{Allowed: slices.Clone(b.NativeTools), Build: build}
}

// workloadIdentity is the saige identity a model block's workload_identity
// asks for, or nil for a block that has none. It is built once per declared
// model, so every turn's adapter shares one access token. metadataURL is the
// Google metadata server, empty for its own address; a test passes a fake.
func workloadIdentity(kind string, b spec.ModelBlock, metadataURL string) (*workload.Identity, error) {
	w := b.WorkloadIdentity
	if w == nil {
		return nil, nil
	}
	id := &workload.Identity{
		FederationRule:   w.FederationRule,
		Organization:     w.Organization,
		ServiceAccount:   w.ServiceAccount,
		Workspace:        w.Workspace,
		IdentityProvider: w.IdentityProvider,
	}
	switch w.Source {
	case spec.WorkloadSourceGCP:
		src, err := workload.NewGCP(workload.GCPConfig{Audience: w.AudienceFor(kind), MetadataURL: metadataURL})
		if err != nil {
			return nil, err
		}
		id.Source = src
	case spec.WorkloadSourceFile:
		id.Source = workload.File(w.TokenFile)
	default:
		return nil, fmt.Errorf("workload_identity: source is gcp or file")
	}
	return id, nil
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
// (platform.ModelKinds.Build), with its key read by the platform and each
// failed call reported by w.
func (w *modelWatch) workspaceModel(kind, name string, b spec.ModelBlock, key platform.KeyFunc) native.ProviderFunc {
	return modelProviderKey(kind, name, spec.ModelDefaults(kind, b), key, nil, w, nil)
}

// workspaceNativeModel is workspaceModel with tools sent as native tools
// (platform.ModelKinds.BuildNative).
func (w *modelWatch) workspaceNativeModel(kind, name string, b spec.ModelBlock, key platform.KeyFunc, tools []saigetypes.ServerTool) native.ProviderFunc {
	return modelProviderKey(kind, name, spec.ModelDefaults(kind, b), key, nil, w, tools)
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

// openaiAdapter builds the adapter an OpenAI model block asks for. A server
// that speaks the OpenAI API is read as openai, whichever vendor's models it
// hosts. A model the catalog says calls tools only through the Responses API,
// such as gpt-6.2-sol, is served there for every request: Chat Completions
// refuses its tools before the request is sent, and every built-in agent has
// tools. Any other model stays on Chat Completions. This is the choice saige's
// provider.Build makes, which Humagen cannot call: it takes no workload
// identity. Both adapters take the same Config and options, so the identity,
// address, environment headers and output cap reach either. more is added
// last, for a test that points the adapter at its own server.
func openaiAdapter(cfg openai.Config, b spec.ModelBlock, more ...openai.Option) (saigetypes.Provider, error) {
	opts := []openai.Option{openai.WithBaseURL(cmp.Or(b.BaseURL, native.DefaultOpenAIBaseURL))}
	// Sent as max_completion_tokens, or max_output_tokens to the Responses
	// API.
	if n, set := outputCap(b, outputLimit("openai", string(cfg.Model))); set {
		opts = append(opts, openai.WithMaxTokens(int64(n)))
	}
	opts = append(opts, more...)
	a, err := openai.New(cfg, opts...)
	if err != nil {
		return nil, err
	}
	if a.Capabilities().ChatCompletionsTools == saigetypes.ChatToolsResponsesOnly {
		return openai.NewResponses(cfg, opts...)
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
// builds the provider. id is the block's workload identity, nil for a key;
// a block that has one has no key. w reports each call that fails after its
// retries; nil reports none. tools are sent as the provider's own server
// tools: Anthropic's and Google's adapters send them, and the OpenAI adapter
// refuses any, as the platform never asks it for one.
func modelProviderKey(kind, name string, b spec.ModelBlock, keyOf platform.KeyFunc, id *workload.Identity, w *modelWatch, tools []saigetypes.ServerTool) native.ProviderFunc {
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
			var more []anthropic.Option
			if len(tools) > 0 {
				more = append(more, anthropic.WithServerTools(tools...))
			}
			// With a workload identity the SDK reads no address from the
			// environment, so ANTHROPIC_BASE_URL is not a gateway here.
			env := os.Getenv("ANTHROPIC_BASE_URL")
			if id != nil {
				env = ""
			}
			var a *anthropic.Adapter
			a, err = anthropicAdapter(anthropic.Config{APIKey: key, Identity: id, Model: saigetypes.ModelID(s.Model)}, b, s.Effort, env, more...)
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
			if len(tools) > 0 {
				opts = append(opts, google.WithServerTools(tools...))
			}
			p, err = google.New(context.Background(), google.Config{APIKey: key, Model: saigetypes.ModelID(s.Model)}, opts...)
		default:
			if len(tools) > 0 {
				return nil, fmt.Errorf("%w: agent %q: the %s provider cannot send native tools", native.ErrInvalid, s.Name, name)
			}
			p, err = openaiAdapter(openai.Config{APIKey: key, Identity: id, Model: saigetypes.ModelID(s.Model)}, b)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q: %w", native.ErrInvalid, s.Name, err)
		}
		r, err := retry.New(p, retry.DefaultConfig())
		if err != nil {
			return nil, err
		}
		return w.wrap(name, r), nil
	}
}

// modelProbe checks a declared model for Health by listing the provider's
// models with its key: it proves the address answers and the key is
// accepted, and spends no tokens. Vertex and workload identity have no
// check, since their credentials are the environment's, not a key.
func modelProbe(kind string, b spec.ModelBlock, keys credref.Resolver) platform.Probe {
	if b.WorkloadIdentity != nil {
		return nil
	}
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
