package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/urmzd/saige/agent/provider/anthropic"
	saigetypes "github.com/urmzd/saige/agent/types"

	"github.com/urmzd/saige/flow/turn/native"

	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

func TestEveryModelKindBuildsWithItsKey(t *testing.T) {
	keys := credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}
	for _, kind := range []string{"anthropic", "openai", "google", "groq"} {
		b := spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}}
		p, err := modelProvider(kind, kind, b, keys)(native.Spec{Name: "a", Model: "m"})
		if err != nil || p == nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	// A local server such as Ollama serves the OpenAI API and needs no key.
	if p, err := modelProvider("openai", "local", spec.ModelBlock{BaseURL: "http://127.0.0.1:11434/v1"}, keys)(native.Spec{Name: "a", Model: "m"}); err != nil || p == nil {
		t.Errorf("a local openai server: %v", err)
	}
	if _, err := modelProvider("anthropic", "a", spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}}, credref.Resolver{LookupEnv: func(string) (string, bool) { return "", false }})(native.Spec{Name: "a", Model: "m"}); err == nil {
		t.Error("an unset key built a provider")
	}
}

// Anthropic takes an output cap on every request. A request carries the most
// its model accepts, not the adapter's 4096, which cut a document written in
// one tool call off and ended the run with nothing.
func TestAnAnthropicRequestCarriesTheModelsOutputLimit(t *testing.T) {
	const model = "claude-sonnet-5-5"
	known, err := anthropic.New(anthropic.Config{APIKey: "k", Model: model})
	if err != nil {
		t.Fatal(err)
	}
	limit := known.Capabilities().MaxOutputTokens
	if limit <= 4096 {
		t.Fatalf("the catalog gives %s an output limit of %d", model, limit)
	}
	sent := make(chan int, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		sent <- body.MaxTokens
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"stop"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()
	keys := credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}
	b := spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}, BaseURL: srv.URL}
	p, err := modelProvider("anthropic", "anthropic", b, keys)(native.Spec{Name: "a", Model: model})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Stream(t.Context(), saigetypes.Request{Messages: []saigetypes.Message{saigetypes.UserMsg(saigetypes.TextPart{Text: "hi"})}})
	if err == nil {
		for range out {
		}
	}
	select {
	case got := <-sent:
		if got != limit {
			t.Fatalf("max_tokens = %d, want the model's %d", got, limit)
		}
	default:
		t.Fatal("no request reached the provider")
	}
}

// toolsSent answers every request with a refusal and reports what the one
// tool of each request carried as eager_input_streaming.
func toolsSent(t *testing.T) (*httptest.Server, chan any) {
	t.Helper()
	seen := make(chan any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []map[string]any `json:"tools"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if len(body.Tools) == 1 {
			seen <- body.Tools[0]["eager_input_streaming"]
		}
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"stop"}}`, http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func askWithATool(t *testing.T, p saigetypes.Provider) {
	t.Helper()
	out, err := p.Stream(t.Context(), saigetypes.Request{
		Messages: []saigetypes.Message{saigetypes.UserMsg(saigetypes.TextPart{Text: "hi"})},
		Tools:    []saigetypes.ToolDef{{Name: "write", Parameters: saigetypes.ParameterSchema{Type: "object"}}},
	})
	if err == nil {
		for range out {
		}
	}
}

// A tool's input is asked for as it is written from Anthropic itself, and not
// from a gateway, which may not know the field: one the model block names, or
// one the environment names for the SDK.
func TestToolInputIsStreamedAsWrittenFromAnthropicAndNotFromAGateway(t *testing.T) {
	const model = "claude-sonnet-5-5"
	keys := credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}

	// Anthropic's own address: the request carries the field. The test's
	// server stands in for it without making the block a gateway.
	srv, seen := toolsSent(t)
	own, err := anthropicAdapter(anthropic.Config{APIKey: "k", Model: model}, spec.ModelBlock{}, "", "", anthropic.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	askWithATool(t, own)
	select {
	case got := <-seen:
		if got != true {
			t.Fatalf("Anthropic's own address was sent eager_input_streaming = %v, want true", got)
		}
	default:
		t.Fatal("no request with the tool was sent")
	}

	// A gateway the block names.
	srv, seen = toolsSent(t)
	p, err := modelProvider("anthropic", "anthropic", spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}, BaseURL: srv.URL}, keys)(native.Spec{Name: "a", Model: model})
	if err != nil {
		t.Fatal(err)
	}
	askWithATool(t, p)
	select {
	case got := <-seen:
		if got != nil {
			t.Fatalf("a gateway the block names was sent eager_input_streaming = %v", got)
		}
	default:
		t.Fatal("no request with the tool reached the gateway")
	}

	// A gateway the environment names, with no base_url on the block.
	srv, seen = toolsSent(t)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	p, err = modelProvider("anthropic", "anthropic", spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}}, keys)(native.Spec{Name: "a", Model: model})
	if err != nil {
		t.Fatal(err)
	}
	askWithATool(t, p)
	select {
	case got := <-seen:
		if got != nil {
			t.Fatalf("a gateway the environment names was sent eager_input_streaming = %v", got)
		}
	default:
		t.Fatal("no request with the tool reached the gateway the environment names")
	}
}

// bodiesSent answers every request with a refusal and reports each request's
// body.
func bodiesSent(t *testing.T) (*httptest.Server, chan map[string]any) {
	t.Helper()
	seen := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		seen <- body
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"stop"}}`, http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

// ask sends one message and reads the answer to its end.
func ask(t *testing.T, p saigetypes.Provider) {
	t.Helper()
	out, err := p.Stream(t.Context(), saigetypes.Request{Messages: []saigetypes.Message{saigetypes.UserMsg(saigetypes.TextPart{Text: "hi"})}})
	if err == nil {
		for range out {
		}
	}
}

// An agent's reasoning effort reaches Anthropic for a model that takes it, as
// output_config.effort with adaptive thinking and never a thinking budget,
// which the newest models refuse. A model that takes no effort, and an agent
// that sets none, are sent neither field.
func TestAnAgentsEffortReachesAnAnthropicRequest(t *testing.T) {
	keys := credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}
	for _, c := range []struct {
		model, effort, want string
	}{
		{"claude-sonnet-5-5", "high", "high"},
		{"claude-sonnet-5-5", "medium", "medium"},
		{"claude-opus-5-5", "high", "high"},
		{"claude-opus-5-5", "medium", "medium"},
		{"claude-sonnet-5-5", "", ""},
		{"claude-opus-5-5", "", ""},
		// Haiku 4.5 takes no effort: the run goes on at the model's default.
		{"claude-haiku-4-5", "high", ""},
		{"claude-haiku-4-5", "", ""},
		// An effort the model does not list is not sent either.
		{"claude-sonnet-5-5", "minimal", ""},
	} {
		t.Run(c.model+"/"+cmp.Or(c.effort, "none"), func(t *testing.T) {
			srv, seen := bodiesSent(t)
			b := spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}, BaseURL: srv.URL}
			p, err := modelProvider("anthropic", "anthropic", b, keys)(native.Spec{Name: "a", Model: c.model, Effort: c.effort})
			if err != nil {
				t.Fatal(err)
			}
			ask(t, p)
			var body map[string]any
			select {
			case body = <-seen:
			default:
				t.Fatal("no request reached the provider")
			}
			out, _ := body["output_config"].(map[string]any)
			thinking, _ := body["thinking"].(map[string]any)
			t.Logf("output_config = %v, thinking = %v, max_tokens = %v", body["output_config"], body["thinking"], body["max_tokens"])
			if got, _ := out["effort"].(string); got != c.want {
				t.Fatalf("output_config.effort = %q, want %q", got, c.want)
			}
			if _, budget := thinking["budget_tokens"]; budget {
				t.Fatalf("thinking carries a budget: %v", thinking)
			}
			if c.want != "" && thinking["type"] != "adaptive" {
				t.Fatalf("thinking = %v, want adaptive with an effort", thinking)
			}
			if c.want == "" && body["thinking"] != nil {
				t.Fatalf("thinking = %v with no effort sent", body["thinking"])
			}
		})
	}
}

// A model block's max_output_tokens is the output cap of every call its
// models take, on every built-in kind. A model whose own limit is lower is
// sent that limit, since the adapter refuses a cap past it. A block that sets
// none is as before: Anthropic is sent the model's limit, or the adapter's
// 4096 for a model the catalog gives none, and the other kinds are sent no
// cap.
func TestAModelBlocksOutputCapIsSentToEveryKind(t *testing.T) {
	keys := credref.Resolver{LookupEnv: func(string) (string, bool) { return "k", true }}
	tokens := func(n int) *int { return &n }
	// absent is a request that carries no cap.
	const absent = -1
	for _, c := range []struct {
		kind, model string
		set         *int
		field       []string
		want        int
	}{
		{"anthropic", "claude-sonnet-5-5", nil, []string{"max_tokens"}, 128000},
		{"anthropic", "claude-sonnet-5-5", tokens(32000), []string{"max_tokens"}, 32000},
		{"anthropic", "claude-sonnet-5-5", tokens(500000), []string{"max_tokens"}, 128000},
		{"anthropic", "claude-opus-5-5", tokens(1), []string{"max_tokens"}, 1},
		{"anthropic", "claude-haiku-4-5", tokens(100000), []string{"max_tokens"}, 64000},
		{"anthropic", "a-model-the-catalog-does-not-know", nil, []string{"max_tokens"}, 4096},
		{"anthropic", "a-model-the-catalog-does-not-know", tokens(9000), []string{"max_tokens"}, 9000},
		{"openai", "gpt-4o", nil, []string{"max_completion_tokens"}, absent},
		{"openai", "gpt-4o", tokens(2000), []string{"max_completion_tokens"}, 2000},
		{"openai", "gpt-4o", tokens(99999), []string{"max_completion_tokens"}, 16384},
		{"openai", "a-local-model", tokens(50000), []string{"max_completion_tokens"}, 50000},
		{"groq", "llama-3.3-70b-versatile", nil, []string{"max_completion_tokens"}, absent},
		{"groq", "llama-3.3-70b-versatile", tokens(2000), []string{"max_completion_tokens"}, 2000},
		{"google", "gemini-2.5-pro", nil, []string{"generationConfig", "maxOutputTokens"}, absent},
		{"google", "gemini-2.5-pro", tokens(2000), []string{"generationConfig", "maxOutputTokens"}, 2000},
		{"google", "gemini-2.5-pro", tokens(99999), []string{"generationConfig", "maxOutputTokens"}, 65536},
		{"google", "a-model-the-catalog-does-not-know", tokens(1 << 40), []string{"generationConfig", "maxOutputTokens"}, math.MaxInt32},
	} {
		name := c.kind + "/" + c.model + "/unset"
		if c.set != nil {
			name = fmt.Sprintf("%s/%s/%d", c.kind, c.model, *c.set)
		}
		t.Run(name, func(t *testing.T) {
			srv, seen := bodiesSent(t)
			b := spec.ModelBlock{Key: &spec.Ref{Ref: "env:K"}, BaseURL: srv.URL, MaxOutputTokens: c.set}
			if c.kind == "google" {
				// The google kind takes no base_url: the SDK reads its address
				// from the environment.
				b.BaseURL = ""
				t.Setenv("GOOGLE_GEMINI_BASE_URL", srv.URL)
			}
			p, err := modelProvider(c.kind, c.kind, spec.ModelDefaults(c.kind, b), keys)(native.Spec{Name: "a", Model: c.model})
			if err != nil {
				t.Fatal(err)
			}
			ask(t, p)
			var at any
			select {
			case body := <-seen:
				at = body
			default:
				t.Fatal("no request reached the provider")
			}
			for _, k := range c.field {
				m, _ := at.(map[string]any)
				at = m[k]
			}
			got := absent
			if n, ok := at.(float64); ok {
				got = int(n)
			} else if at != nil {
				t.Fatalf("%s = %v", strings.Join(c.field, "."), at)
			}
			if got != c.want {
				t.Fatalf("%s = %d, want %d (-1 is no cap sent)", strings.Join(c.field, "."), got, c.want)
			}
		})
	}
}
