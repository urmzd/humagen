package platform

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"sync"

	anthropicoption "github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/vertex"
	openaioption "github.com/openai/openai-go/v3/option"
	"github.com/urmzd/humagen-sdk/agent/provider/anthropic"
	"github.com/urmzd/humagen-sdk/agent/provider/catalog"
	"github.com/urmzd/humagen-sdk/agent/provider/google"
	"github.com/urmzd/humagen-sdk/agent/provider/openai"
	"github.com/urmzd/humagen-sdk/agent/provider/retry"
	"github.com/urmzd/humagen-sdk/agent/provider/workload"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// The model kinds are built on the Humagen SDK's adapters, as the SDK's
// built-in providers are, so a workspace model named like a built-in behaves
// like it: Anthropic sends prompt cache breakpoints (the short lifetime the
// SDK uses by default) and Google reaches Gemini or Vertex AI. A local server
// that speaks the OpenAI API is openai, and so is groq, whose block arrives
// with Groq's base URL and key filled in (spec.ModelDefaults). When the SDK
// exposes its provider construction (an Endpoint with a key function), this
// file becomes a call to it.

// modelProvider builds a built-in model kind. The key is read when an agent
// is built, which is every turn, and is held only by the adapter that turn
// uses.
func modelProvider(kind, name string, b spec.ModelBlock, keys credref.Resolver) native.ProviderFunc {
	return (*ModelFactories)(nil).modelProvider(kind, name, b, keys)
}

// modelProvider is the package's modelProvider with each failed call
// reported by w.
func (w *ModelFactories) modelProvider(kind, name string, b spec.ModelBlock, keys credref.Resolver) native.ProviderFunc {
	return w.DeclaredModel(kind, name, b, keys)(nil)
}

// DeclaredModel builds a declared model block's provider for a turn that
// sends tools as native tools, none for a nil list. The block's workload
// identity is built once, so the provider with and without native tools
// shares one access token. Each failed call is reported by w.
func (w *ModelFactories) DeclaredModel(kind, name string, b spec.ModelBlock, keys credref.Resolver) func(tools []sdktypes.ServerTool) native.ProviderFunc {
	// Built once it can be, and then shared: a cloud's credentials may not be
	// readable yet when the server starts.
	var (
		mu    sync.Mutex
		ready *modelSignIn
	)
	signIn := func() (*modelSignIn, error) {
		mu.Lock()
		defer mu.Unlock()
		if ready != nil {
			return ready, nil
		}
		in, err := newModelSignIn(context.Background(), kind, b, b.Key.Set())
		if err != nil {
			return nil, err
		}
		w.guardExchange(kind, in)
		ready = in
		return in, nil
	}
	return func(tools []sdktypes.ServerTool) native.ProviderFunc {
		return func(s native.Spec) (sdktypes.Provider, error) {
			if err := w.checkGuard(); err != nil {
				return nil, err
			}
			in, err := signIn()
			if err != nil {
				return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
			}
			return modelProviderKey(kind, name, b, refKey(b, keys), in, w, tools)(s)
		}
	}
}

// nativeModel is a declared model block as its native tools need it: what
// it allows, and build, which makes the provider with tools sent as native
// tools.
func DeclaredNativeModel(b spec.ModelBlock, build func(tools []sdktypes.ServerTool) native.ProviderFunc) NativeModel {
	return NativeModel{Allowed: slices.Clone(b.NativeTools), Build: build}
}

// workloadIdentity is the SDK identity a model block's workload_identity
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
func refKey(b spec.ModelBlock, keys credref.Resolver) KeyFunc {
	return func(ctx context.Context) (string, error) {
		if !b.Key.Set() {
			return "", nil
		}
		return keys.Resolve(ctx, b.Key.Ref)
	}
}

// checkGuard refuses to build any model where a data guard is required and
// not configured, before a key or a cloud's credentials are read.
func (w *ModelFactories) checkGuard() error {
	if w != nil && w.protection != nil && (!w.protection.guard.Configured() || w.protection.scope == nil) {
		return errors.New("model: data guard is not configured")
	}
	return nil
}

// WorkspaceModel builds a provider a workspace's administrators set up
// (ModelKinds.Build), with its key read by the platform and each
// failed call reported by w.
func (w *ModelFactories) WorkspaceModel(kind, name string, b spec.ModelBlock, key KeyFunc) native.ProviderFunc {
	return w.WorkspaceNativeModel(kind, name, b, key, nil)
}

// WorkspaceNativeModel is WorkspaceModel with tools sent as native tools
// (ModelKinds.BuildNative).
func (w *ModelFactories) WorkspaceNativeModel(kind, name string, b spec.ModelBlock, key KeyFunc, tools []sdktypes.ServerTool) native.ProviderFunc {
	b = spec.ModelDefaults(kind, b)
	return func(s native.Spec) (sdktypes.Provider, error) {
		if err := w.checkGuard(); err != nil {
			return nil, err
		}
		k, err := key(context.Background())
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
		}
		in, err := w.signIn(kind, b, k != "")
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
		}
		return modelProviderKey(kind, name, b, func(context.Context) (string, error) { return k, nil }, in, w, tools)(s)
	}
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
	if effort != "" && caps.Supports(sdktypes.CapReasoningEffort) && slices.Contains(caps.ReasoningEfforts, effort) {
		opts = append(opts, anthropic.WithReasoningEffort(effort))
	}
	if caps.Supports(sdktypes.CapPromptCacheMarkers) {
		opts = append(opts, anthropic.WithPromptCachePolicy(anthropic.DefaultPromptCachePolicy(native.PromptCacheShort)))
	}
	if len(opts) > n {
		return anthropic.New(cfg, opts...)
	}
	return a, nil
}

// openaiAdapter shares the OpenAI wire format and Responses selection across
// compatible providers. Provider credentials stay bound to their own endpoint.
func openaiAdapter(kind string, cfg openai.Config, b spec.ModelBlock, effort string, client *http.Client) (sdktypes.Provider, error) {
	var opts []openai.Option
	vendor := sdktypes.ProviderName(KindOpenAI)
	if kind == KindFireworks {
		vendor = KindFireworks
		switch {
		case cfg.Identity == nil && cfg.APIKey == "":
			return nil, errors.New("fireworks requires an API key or workload identity")
		case cfg.Identity != nil && cfg.APIKey != "":
			return nil, errors.New("fireworks cannot combine a key with workload identity")
		case cfg.Identity != nil:
			// Fireworks exchanges the assertion itself. The OpenAI SDK
			// would send it to auth.openai.com.
			client = fireworksClient(cfg.Identity, client)
			cfg.Identity = nil
		}
		cfg.Model, opts = fireworksModel(cfg.Model, effort)
	} else {
		opts = append(opts, openai.WithBaseURL(cmp.Or(b.BaseURL, native.DefaultOpenAIBaseURL)))
	}
	if client != nil {
		opts = append(opts, openai.WithRequestOptions(openaioption.WithHTTPClient(client)))
	}
	// Sent as max_completion_tokens, or max_output_tokens to the Responses
	// API.
	if n, set := outputCap(b, outputLimit(vendor, string(cfg.Model))); set {
		opts = append(opts, openai.WithMaxTokens(int64(n)))
	}
	a, err := openai.New(cfg, opts...)
	if err != nil {
		return nil, err
	}
	if a.Capabilities().ChatCompletionsTools == sdktypes.ChatToolsResponsesOnly {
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
func outputLimit(kind sdktypes.ProviderName, model string) int {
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
	return b.BaseURL == "" && b.Vertex == nil && b.Bedrock == nil && envBaseURL == ""
}

// modelProviderKey is modelProvider with its key read by key, when a turn
// builds the provider. in is how the block signs in without a key. w reports
// each call that fails after its retries; nil reports none. tools are sent as the provider's own server
// tools: Anthropic's and Google's adapters send them, and the OpenAI adapter
// refuses any, as the platform never asks it for one.
func modelProviderKey(kind, name string, b spec.ModelBlock, keyOf KeyFunc, in *modelSignIn, w *ModelFactories, tools []sdktypes.ServerTool) native.ProviderFunc {
	return func(s native.Spec) (sdktypes.Provider, error) {
		if s.Model == "" {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider with no model", native.ErrInvalid, s.Name, name)
		}
		if err := w.checkGuard(); err != nil {
			return nil, err
		}
		key, err := keyOf(context.Background())
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q asks for the %s provider: %v", native.ErrInvalid, s.Name, name, err)
		}
		// Bedrock's requests are signed last, under the guard's client.
		wire := http.DefaultTransport
		if b.Bedrock != nil {
			wire = bedrockTransport{region: b.Bedrock.Region, key: key, creds: in.aws, next: http.DefaultTransport}
		}
		id := in.identity
		var guarded *http.Client
		if w != nil && w.protection != nil {
			if len(tools) != 0 {
				return nil, errors.New("model: hosted tools lack a guarded destination")
			}
			var exchange *dataguard.WorkloadExchange
			if id != nil {
				exchange, _ = id.Source.(*dataguard.WorkloadExchange)
			}
			var console func(string) dataguard.ConsolePolicy
			if set := w.protection.console; set != nil {
				block := b
				console = func(tenant string) dataguard.ConsolePolicy { return set(tenant, name, block, in.workspace) }
			}
			guarded = w.protection.guard.ConsoleChatHTTPClientOver(wire, w.protection.scope, exchange, console)
		}
		client := guarded
		if client == nil && (b.Bedrock != nil || (b.Vertex != nil && kind == KindAnthropic)) {
			client = noRedirect(wire)
		}
		var p sdktypes.Provider
		switch kind {
		case "anthropic":
			var more []anthropic.Option
			if client != nil {
				more = append(more, anthropic.WithRequestOptions(anthropicoption.WithHTTPClient(client)))
			}
			model := s.Model
			switch {
			case b.BaseURL != "" && in.workspace:
				more = append(more, anthropic.WithRequestOptions(anthropicoption.WithoutEnvironmentDefaults()))
			case b.Bedrock != nil:
				var onWire string
				onWire, model = bedrockModel(s.Model)
				key = ""
				more = append(more, anthropic.WithBaseURL(b.Bedrock.BaseURL(kind)), anthropic.WithRequestOptions(
					anthropicoption.WithoutEnvironmentDefaults(), anthropicoption.WithJSONSet("model", onWire)))
			case b.Vertex != nil:
				more = append(more, anthropic.WithRequestOptions(
					vertex.WithCredentials(context.Background(), b.Vertex.Location, b.Vertex.Project, oauthCredentials(in.google))))
			}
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
			a, err = anthropicAdapter(anthropic.Config{APIKey: key, Identity: id, Model: sdktypes.ModelID(model)}, b, s.Effort, env, more...)
			p = a
		case "google":
			var opts []google.Option
			if b.BaseURL != "" {
				client, err = googleEndpoint(b.BaseURL, key != "", client)
				if err != nil {
					return nil, fmt.Errorf("%w: agent %q: %w", native.ErrInvalid, s.Name, err)
				}
				// The SDK reads GOOGLE_API_KEY when it is given none.
				key = cmp.Or(key, "none")
			}
			if client != nil {
				opts = append(opts, google.WithHTTPClient(client))
			}
			if b.Vertex != nil {
				opts = append(opts, google.WithVertex(b.Vertex.Project, b.Vertex.Location), google.WithCredentials(in.google))
				key = ""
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
			p, err = google.New(context.Background(), google.Config{APIKey: key, Model: sdktypes.ModelID(s.Model)}, opts...)
		default:
			if len(tools) > 0 {
				return nil, fmt.Errorf("%w: agent %q: the %s provider cannot send native tools", native.ErrInvalid, s.Name, name)
			}
			cfg := openai.Config{APIKey: key, Identity: id, Model: sdktypes.ModelID(s.Model)}
			if b.Bedrock != nil {
				// The transport signs; the key is not the adapter's to send.
				cfg.APIKey, b.BaseURL = "", b.Bedrock.BaseURL(kind)
			}
			p, err = openaiAdapter(kind, cfg, b, s.Effort, client)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: agent %q: %w", native.ErrInvalid, s.Name, err)
		}
		var r sdktypes.Provider
		r, err = retry.New(p, retry.DefaultConfig())
		if err != nil {
			return nil, err
		}
		if guarded != nil {
			// What the guard cannot inspect, or what is over its limit,
			// is cut before it is sent, not refused after.
			r = dataguard.Fit(r, fitWatch{w.protection})
		}
		return w.wrap(name, r), nil
	}
}
