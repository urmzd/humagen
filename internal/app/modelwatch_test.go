package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/urmzd/saige/agent/agenttest"
	"github.com/urmzd/saige/agent/provider/fallback"
	"github.com/urmzd/saige/agent/provider/workload/workloadtest"
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/turn/native"

	"log/slog"

	"github.com/urmzd/humagen/pkg/metrics"
	"github.com/urmzd/humagen/pkg/spec"
)

func newTestWatch() (*modelWatch, *bytes.Buffer) {
	var logged bytes.Buffer
	return &modelWatch{log: slog.New(slog.NewJSONHandler(&logged, nil)), metrics: metrics.New()}, &logged
}

// failures is humagen_model_call_failures_total by "provider/kind".
func failures(t *testing.T, w *modelWatch) map[string]float64 {
	t.Helper()
	families, err := w.metrics.Gatherer().Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, f := range families {
		if f.GetName() != "humagen_model_call_failures_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			out[labels["provider"]+"/"+labels["kind"]] += m.GetCounter().GetValue()
		}
	}
	return out
}

func streamText(t *testing.T, p saigetypes.Provider) (string, error) {
	t.Helper()
	ch, err := p.Stream(t.Context(), saigetypes.Request{Messages: saigetypes.ForModel([]saigetypes.Message{saigetypes.UserMsg(saigetypes.TextPart{Text: "hi"})})})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	var streamErr error
	for d := range ch {
		switch v := d.(type) {
		case saigetypes.PartEnd:
			if tp, ok := v.Part.(saigetypes.TextPart); ok {
				text.WriteString(tp.Text)
			}
		case saigetypes.ErrorDelta:
			streamErr = v.Error
		}
	}
	return text.String(), streamErr
}

// A turn that moves from one model to the next is logged at Warn and
// counted, with the provider, the model and the error's kind, and never the
// error's text.
func TestAFallbackToTheNextModelIsLoggedAndCounted(t *testing.T) {
	w, logged := newTestWatch()
	refused := &saigetypes.ProviderError{Provider: "anthropic", Model: "claude-x", Kind: saigetypes.ErrorKindAuth, Code: 401,
		Err: errors.New("Authentication failed for sk-ant-oat01-secret")}
	primary := &agenttest.ScriptedProvider{Errors: []error{refused}}
	outage := &agenttest.ScriptedProvider{Responses: [][]saigetypes.Delta{{saigetypes.ErrorDelta{Error: &saigetypes.ProviderError{Kind: saigetypes.ErrorKindUnavailable, Err: errors.New("overloaded")}}}}}
	last := &agenttest.ScriptedProvider{Responses: [][]saigetypes.Delta{agenttest.TextResponse("ok")}}
	chain, err := fallback.Of(w.wrap("claude", primary), w.wrap("mid", outage), w.wrap("gpt", last))
	if err != nil {
		t.Fatal(err)
	}
	text, err := streamText(t, chain)
	if err != nil || text != "ok" {
		t.Fatalf("text = %q, err = %v", text, err)
	}
	got := failures(t, w)
	if got["claude/auth"] != 1 || got["mid/unavailable"] != 1 || len(got) != 2 {
		t.Fatalf("failures = %v", got)
	}
	out := logged.String()
	if strings.Count(out, `"level":"WARN"`) != 2 || !strings.Contains(out, `"provider":"claude"`) || !strings.Contains(out, `"kind":"auth"`) ||
		!strings.Contains(out, `"provider":"mid"`) || !strings.Contains(out, `"kind":"unavailable"`) {
		t.Fatalf("log = %s", out)
	}
	if strings.Contains(out, "sk-ant") || strings.Contains(out, "Authentication failed") || strings.Contains(out, "overloaded") {
		t.Fatalf("the log carries an error's text: %s", out)
	}
}

// A call the caller stopped is not a failure.
func TestACanceledModelCallIsNotReported(t *testing.T) {
	w, logged := newTestWatch()
	p := w.wrap("claude", &agenttest.ScriptedProvider{Errors: []error{context.Canceled}})
	if _, err := streamText(t, p); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if logged.Len() != 0 || len(failures(t, w)) != 0 {
		t.Fatalf("a canceled call was reported: %s %v", logged.String(), failures(t, w))
	}
	if (*modelWatch)(nil).wrap("x", nil) != nil {
		t.Fatal("a nil watch changed its provider")
	}
}

// A workload identity model whose exchange is refused is reported as a
// declared model's failure, and neither token reaches the log.
func TestARefusedWorkloadIdentityExchangeIsReported(t *testing.T) {
	w, logged := newTestWatch()
	md := workloadtest.NewMetadata(t)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Error(rw, `{"type":"error","error":{"type":"authentication_error","message":"Authentication failed"}}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	wi := &spec.WorkloadIdentity{Source: spec.WorkloadSourceGCP, FederationRule: "fdrl_placeholder", Organization: "00000000-0000-0000-0000-000000000000"}
	id, err := workloadIdentity("anthropic", spec.ModelBlock{WorkloadIdentity: wi}, md.URL)
	if err != nil {
		t.Fatal(err)
	}
	b := spec.ModelBlock{BaseURL: srv.URL, WorkloadIdentity: wi}
	noKey := func(context.Context) (string, error) { return "", nil }
	p, err := modelProviderKey("anthropic", "claude", b, noKey, id, w, nil)(native.Spec{Name: "a", Model: "claude-sonnet-5-5"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := streamText(t, p); err == nil {
		t.Fatal("a refused exchange answered")
	}
	got := failures(t, w)
	total := 0.0
	for k, v := range got {
		if !strings.HasPrefix(k, "claude/") {
			t.Fatalf("failures = %v", got)
		}
		total += v
	}
	if total != 1 {
		t.Fatalf("failures = %v, want one", got)
	}
	out := logged.String()
	if !strings.Contains(out, `"model":"claude-sonnet-5-5"`) || strings.Contains(out, md.Tokens()[0]) || strings.Contains(out, "Authentication failed") {
		t.Fatalf("log = %s", out)
	}
	t.Logf("logged: %s", strings.TrimSpace(out))
}
