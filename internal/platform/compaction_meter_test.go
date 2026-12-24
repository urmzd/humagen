package platform_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	openaioption "github.com/openai/openai-go/v3/option"
	"github.com/urmzd/humagen-sdk/agent/provider/openai"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
)

type compactModel struct {
	mode, name string
	prices     sdktypes.Pricing
	provider   sdktypes.Provider
}

func compactProvider(t *testing.T) compactModel {
	t.Helper()
	if !*compactLive {
		return compactModel{"fixture", "scripted", card, compactStream(fixtureStream)}
	}
	if os.Getenv("HUMAGEN_COMPACT_APPROVAL") != "paid-inference-approved" || *compactReport == "" {
		t.Fatal("live evaluation requires explicit approval and a new report path")
	}
	key, name := os.Getenv("HUMAGEN_COMPACT_KEY"), os.Getenv("HUMAGEN_COMPACT_MODEL")
	var rates sdktypes.Pricing
	err := json.Unmarshal([]byte(os.Getenv("HUMAGEN_COMPACT_PRICES")), &rates)
	if key == "" || name == "" || err != nil || rates.Currency != "USD" || rates.Free ||
		rates.AsOf == "" || rates.Source == "" || rates.InputPerMTok <= 0 ||
		rates.OutputPerMTok <= 0 || rates.CachedInputPerMTok <= 0 ||
		rates.CacheWritePerMTok < 0 || rates.PerRequest < 0 {
		t.Fatal("set a model, dedicated key and dated USD rate card with input, cached input and output rates")
	}
	p, err := openai.New(openai.Config{APIKey: key, Model: sdktypes.ModelID(name)},
		openai.WithBaseURL("https://api.openai.com/v1"), openai.WithMaxTokens(1536),
		openai.WithRequestOptions(openaioption.WithMaxRetries(0)))
	if err != nil {
		t.Fatal(err)
	}
	return compactModel{"live", name, rates, p}
}

// Observe usage at the provider boundary. Run totals already include
// compaction, so never add those on top of these calls.
type compactMeter struct {
	model   compactModel
	compact bool

	mu       sync.Mutex
	calls    []map[string]any
	evidence string
	failed   bool
}

// Summaries have no tools. The decision call is always offered the same
// delegation tool. Block any unexpected call before sending it to a model.
func (m *compactMeter) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	summary := len(req.Tools) == 0
	if m.failed || summary != (m.compact && len(m.calls) == 0) ||
		len(m.calls) >= 2 || !m.compact && len(m.calls) != 0 {
		m.failed = true
		return nil, fmt.Errorf("unexpected request in paired compaction evaluation")
	}
	if len(m.calls) == 0 {
		m.evidence = sdktypes.MessagesToText(req.Messages.All())
	}
	// These are text-only decisions. Preserve identical tool definitions
	// in both arms, but never execute a generated action in this benchmark.
	start := time.Now()
	stream, err := m.model.provider.Stream(ctx, req)
	if err != nil {
		m.failed = true
		return nil, err
	}
	var usage sdktypes.UsageDelta
	var reply []sdktypes.Delta
	var action bool
	for d := range stream {
		switch v := d.(type) {
		case sdktypes.UsageDelta:
			usage = usage.Merge(v)
		case sdktypes.ErrorDelta:
			m.failed = true
		case sdktypes.PartStart:
			action = action || v.Kind == sdktypes.KindToolCall
		}
		reply = append(reply, d)
	}
	elapsed := time.Since(start)
	u := sdktypes.UsageFromDelta(usage)
	if usage.PromptTokens <= 0 || usage.CompletionTokens <= 0 || u.Requests != 1 ||
		u.CachedInputTokens+u.CacheWriteTokens > usage.PromptTokens || m.model.prices.Unpriced(u) {
		m.failed = true
	}
	stage := "answer"
	if summary {
		stage = "summary"
	}
	m.calls = append(m.calls, map[string]any{
		"stage": stage, "us": elapsed.Microseconds(), "input": usage.PromptTokens,
		"cached": u.CachedInputTokens, "written": u.CacheWriteTokens, "output": u.OutputTokens,
		"micros": int64(m.model.prices.Cost(u)), "response_model": usage.ResponseModel, "action": action,
	})
	if action {
		reply = spends(say("unexpected tool call"), usage.PromptTokens, usage.CompletionTokens)
	}
	out := make(chan sdktypes.Delta, len(reply))
	for _, d := range reply {
		out <- d
	}
	close(out)
	return out, nil
}

func (m *compactMeter) finish(t *testing.T, c warehouseCase) []map[string]any {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	want := 1
	if m.compact {
		want++
	}
	if m.failed || len(m.calls) != want {
		t.Fatalf("incomplete or unpriced trace: %+v", m.calls)
	}
	// A result left in the verbatim tail would give a misleading pass.
	if !strings.Contains(m.evidence, fmt.Sprintf("CAP=%d", c.Cap)) ||
		!strings.Contains(m.evidence, fmt.Sprintf("UNITS=%d", c.Units)) ||
		!strings.Contains(m.evidence, c.Receipt) {
		t.Fatal("decision evidence missing from the full prompt or summary input")
	}
	return m.calls
}

func TestCompactionMeter(t *testing.T) {
	rates := sdktypes.Pricing{InputPerMTok: 3, CachedInputPerMTok: 1, OutputPerMTok: 15}
	call := append(say("done"),
		sdktypes.UsageDelta{PromptTokens: 100, CachedPromptTokens: 40},
		sdktypes.UsageDelta{CompletionTokens: 10})
	m := compactMeter{model: compactModel{provider: script(call), prices: rates}}
	req := sdktypes.Request{
		Messages: sdktypes.ForModel([]sdktypes.Message{sdktypes.UserMsg(sdktypes.Text("CAP=3 UNITS=2 RECEIPT=WR-A1"))}),
		Tools:    []sdktypes.ToolDef{{Name: "agent"}},
	}
	if _, err := m.Stream(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got := m.finish(t, warehouseCase{Cap: 3, Units: 2, Receipt: "WR-A1"})
	if got[0]["micros"] != int64(370) || got[0]["cached"] != 40 {
		t.Fatalf("usage charged incorrectly: %+v", got)
	}
	if _, err := m.Stream(t.Context(), req); err == nil {
		t.Fatal("accepted another call after the answer")
	}
}

func TestCompactionLiveNeedsApproval(t *testing.T) {
	if *compactLive {
		t.Skip("offline only")
	}
	t.Setenv("HUMAGEN_COMPACT_APPROVAL", "paid-inference-approved")
	if got := compactProvider(t); got.mode != "fixture" {
		t.Fatal("environment alone enabled paid calls")
	}
}
