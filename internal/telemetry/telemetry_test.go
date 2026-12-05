package telemetry

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/saige/agent/agenttest"
	"github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/turn"
	"github.com/urmzd/saige/orchestration/turn/native"
	"go.opentelemetry.io/otel/trace"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	oteltrace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestCollectorsReceiveIndependentRedactedTraces(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "Authorization=environment-supplied")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "secret=environment-resource")
	serverURL, serverData := traceCollector(t)
	agentURL, agentData := traceCollector(t)
	cfg := spec.Telemetry{
		Server: spec.TraceExport{Endpoint: serverURL + "/custom/traces", AllowInsecureLoopback: true},
		Agents: spec.AgentTraceExport{
			TraceExport: spec.TraceExport{Endpoint: agentURL, AllowInsecureLoopback: true},
			Tenants:     []string{"private-tenant"},
			Names:       []string{"private-agent"},
			RunEvents:   true,
			RunIDs:      true,
		},
	}
	pipelines, err := Open(t.Context(), cfg, credref.Default, true, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pipelines.Close(); err != nil {
			t.Error(err)
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /runs/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !trace.SpanFromContext(r.Context()).IsRecording() {
			t.Error("request lacks server span")
		}
		w.WriteHeader(http.StatusAccepted)
	})
	req := httptest.NewRequest(http.MethodGet, "/runs/private-path?private-query", nil)
	req.Header.Set("Authorization", "private-header")
	req.Header.Set("traceparent", "00-11111111111111111111111111111111-2222222222222222-00")
	resp := httptest.NewRecorder()
	pipelines.HTTP(mux).ServeHTTP(resp, req)
	if resp.Code != http.StatusAccepted {
		t.Fatalf("wrong status: %d", resp.Code)
	}

	tool := &agenttest.MockTool{
		Def: types.ToolDef{Name: "private_tool", Parameters: types.ParameterSchema{Type: "object"}},
		Err: errors.New("private error from tool"),
	}
	rt := pipelines.Agents.Wrap(&native.Runtime{Options: append(pipelines.Agents.NativeOptions(),
		native.WithTools(native.StaticTools(tool)),
		native.WithScript(
			agenttest.ToolCallResponse("call-a", "private_tool", map[string]any{"arg": "private argument"}),
			append(agenttest.TextResponse("private answer"), types.UsageDelta{
				PromptTokens: 23, CompletionTokens: 3, ResponseID: "private response ID",
			}),
		),
	)})
	def := turn.Pinned{
		Name: "private-agent", Version: "1",
		Spec: turn.Spec{Name: "private-agent", Provider: native.ProviderOffline, Model: "private-model", Tools: []string{"private_tool"}},
	}
	in := turn.Input{
		Tenant: "private-tenant",
		Trigger: event.Envelope{
			Run: "r1234567890abcdef1234567890abcdef", Type: event.TypeMessagePosted,
			Data: event.MessagePosted{Request: event.Request{Text: "private prompt"}},
		},
	}
	emit := func(context.Context, event.Body) error { return nil }
	result, err := rt.Turn(t.Context(), def, in, emit)
	if err != nil || result.Text != "private answer" || tool.CallCount() != 1 {
		t.Fatalf("traced turn changed execution: %#v (%v), calls %d", result, err, tool.CallCount())
	}
	other := in
	other.Tenant = "other-tenant"
	if _, err := rt.Turn(t.Context(), def, other, emit); err != nil {
		t.Fatal(err)
	}
	otherDef := def
	otherDef.Name, otherDef.Spec.Name = "other-agent", "other-agent"
	if _, err := rt.Turn(t.Context(), otherDef, in, emit); err != nil {
		t.Fatal(err)
	}
	if err := pipelines.server.ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := pipelines.agent.ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	server := readTrace(t, serverData)
	agent := readTrace(t, agentData)
	if server.path != "/custom/traces" || agent.path != "/v1/traces" {
		t.Fatalf("collector paths: %q and %q", server.path, agent.path)
	}
	for _, data := range []tracePayload{server, agent} {
		if data.authorization != "" {
			t.Fatal("inherited OTLP credentials reached the collector")
		}
		body := data.request.String()
		for _, forbidden := range []string{"environment-resource", "private-", "private_", "private ", "other-agent", "other-tenant", "exception.message"} {
			if strings.Contains(body, forbidden) {
				t.Errorf("exported forbidden data %q: %s", forbidden, body)
			}
		}
	}
	serverSpans := spans(server.request)
	if len(serverSpans) != 1 || serverSpans[0].Name != "GET /runs/{name}" || len(serverSpans[0].ParentSpanId) != 0 {
		t.Fatalf("server spans: %v", serverSpans)
	}
	agentSpans := spans(agent.request)
	var names []string
	var root *oteltrace.Span
	for _, span := range agentSpans {
		names = append(names, span.Name)
		if span.Name == "agent.turn" {
			root = span
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"agent.turn", "chat", "chat", "execute_tool", "invoke_agent"}) {
		t.Fatalf("agent spans: %v", names)
	}
	if root == nil || len(root.ParentSpanId) > 0 || bytes.Equal(root.TraceId, serverSpans[0].TraceId) {
		t.Fatal("agent trace does not have an independent root")
	}
	for _, span := range agentSpans {
		if !bytes.Equal(span.TraceId, root.TraceId) {
			t.Errorf("%s does not share the turn trace", span.Name)
		}
	}
	var inputTokens int64
	for _, span := range agentSpans {
		if span.Name == "chat" {
			for _, attr := range span.Attributes {
				if attr.Key == "gen_ai.usage.input_tokens" {
					inputTokens += attr.Value.GetIntValue()
				}
			}
		}
	}
	if inputTokens != 23 {
		t.Fatalf("exported input token count = %d, want 23", inputTokens)
	}
	body := agent.request.String()
	for _, expected := range []string{"humagen-agents", "humagen.run.id", in.Trigger.Run, event.TypeToolDone, "gen_ai.usage.input_tokens"} {
		if !strings.Contains(body, expected) {
			t.Errorf("agent export missing %s", expected)
		}
	}
}

func TestCollectorRedirectIsRefused(t *testing.T) {
	redirected := make(chan struct{}, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected <- struct{}{}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	seen := make(chan struct{}, 1)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- struct{}{}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	p, err := Open(t.Context(), spec.Telemetry{
		Server: spec.TraceExport{Endpoint: source.URL, AllowInsecureLoopback: true},
	}, credref.Default, true, false)
	if err != nil {
		t.Fatal(err)
	}
	p.HTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/test", nil))
	_ = p.Close()
	select {
	case <-seen:
	default:
		t.Fatal("no export was attempted")
	}
	select {
	case <-redirected:
		t.Fatal("telemetry followed the collector's redirect")
	default:
	}
}

func TestExportIsOptInAndObeysProcessRole(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://unconfigured.invalid")
	empty, err := Open(t.Context(), spec.Telemetry{}, credref.Default, true, true)
	if err != nil || empty.server != nil || empty.Agents != nil {
		t.Fatalf("environment enabled tracing: %v (%v)", empty, err)
	}
	cfg := spec.Telemetry{
		Server: spec.TraceExport{Endpoint: "https://localhost", BearerToken: &spec.Ref{Ref: "env:SERVER_COLLECTOR"}},
		Agents: spec.AgentTraceExport{TraceExport: spec.TraceExport{Endpoint: "https://localhost", BearerToken: &spec.Ref{Ref: "env:AGENT_COLLECTOR"}}},
	}
	keys := credref.Resolver{LookupEnv: func(name string) (string, bool) { return "secret-token", name == "SERVER_COLLECTOR" }}
	api, err := Open(t.Context(), cfg, keys, true, false)
	if err != nil || api.server == nil || api.Agents != nil {
		t.Fatalf("API resolved the wrong pipeline: %v (%v)", api, err)
	}
	if err := api.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), cfg, keys, false, true); err == nil || !strings.Contains(err.Error(), "telemetry.agents") {
		t.Fatalf("missing worker credential: %v", err)
	}
}

type tracePayload struct {
	path          string
	authorization string
	request       *collector.ExportTraceServiceRequest
}

func traceCollector(t *testing.T) (string, <-chan tracePayload) {
	t.Helper()
	received := make(chan tracePayload, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			http.Error(w, "gzip", http.StatusBadRequest)
			return
		}
		defer func() { _ = reader.Close() }()
		raw, err := io.ReadAll(reader)
		if err != nil {
			t.Error(err)
			http.Error(w, "read", http.StatusBadRequest)
			return
		}
		var req collector.ExportTraceServiceRequest
		if err := proto.Unmarshal(raw, &req); err != nil {
			t.Error(err)
			http.Error(w, "protobuf", http.StatusBadRequest)
			return
		}
		received <- tracePayload{path: r.URL.Path, authorization: r.Header.Get("Authorization"), request: &req}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, received
}

func readTrace(t *testing.T, ch <-chan tracePayload) tracePayload {
	t.Helper()
	var payload tracePayload
	select {
	case payload = <-ch:
	default:
		t.Fatal("no trace exported")
	}
	for {
		select {
		case next := <-ch:
			if next.path != payload.path || next.authorization != payload.authorization {
				t.Fatal("collector settings changed between exports")
			}
			payload.request.ResourceSpans = append(payload.request.ResourceSpans, next.request.ResourceSpans...)
		default:
			return payload
		}
	}
}

func spans(req *collector.ExportTraceServiceRequest) []*oteltrace.Span {
	var result []*oteltrace.Span
	for _, resource := range req.ResourceSpans {
		for _, scope := range resource.ScopeSpans {
			result = append(result, scope.Spans...)
		}
	}
	return result
}
