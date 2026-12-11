package platform_test

import (
	"reflect"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/journal"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestJournalUsageMetersTypedRecordsAndDeduplicatesLegacy(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	const tenant, runID = "usage", "r1"
	at := time.Now()
	tag := wire.NewEvent(wire.Raise{ID: runID, Tenant: tenant, Origin: runs.OriginAPI, Agent: "lead", At: at})
	if err := p.Runs.Record(runID, tag, 1); err != nil {
		t.Fatal(err)
	}
	deliver := func(seq uint64, report event.Body) {
		t.Helper()
		p.Redeliver(t.Context(), event.Envelope{Tenant: tenant, Run: runID, Seq: seq, Time: at, Type: report.Type(), Data: report})
	}
	typed := func(seq uint64, report event.Body, parent []string, visibility sdktypes.Visibility) {
		t.Helper()
		m, ok, err := journal.Record(report)
		if err != nil || !ok {
			t.Fatalf("usage record = %+v %v %v", m, ok, err)
		}
		body, err := journal.EncodeMessage(sdktypes.WithVisibility(m, visibility), parent)
		if err != nil {
			t.Fatal(err)
		}
		deliver(seq, body)
	}
	call := event.UsageCall{
		AccountingID: "r1/a1/1", PromptTokens: 40, CompletionTokens: 5, CachedPromptTokens: 6, CacheWriteTokens: 7,
		Requests: 3, Model: "test-model", ContextWindow: 1000, ServerToolUses: map[string]int{"web_search": 2},
		Cost: &event.Cost{Micros: 20_045, Currency: "USD", AsOf: "2026-12-02"},
	}
	child := event.UsageChild{
		AccountingID: event.ChildRunAccountingID("r2"), RunID: "r2", Agent: "helper", Depth: 1,
		Usage: event.Usage{
			ModelCalls: 2, PromptTokens: 90, CompletionTokens: 3, ServerToolUses: map[string]int{"web_search": 1},
			UnpricedCalls: 1, Cost: &event.Cost{Micros: 12_000, Currency: "GBP"},
			OtherCosts: []event.Cost{{Micros: 1_000, Currency: "EUR"}},
		},
	}
	typed(49, call, []string{"embedded-call"}, sdktypes.VisibilityInternal)
	typed(50, call, nil, sdktypes.VisibilityExternal)
	withoutID := call
	withoutID.AccountingID = ""
	typed(51, withoutID, nil, sdktypes.VisibilityInternal)
	if got := spendOf(p, tenant); got.Spend != 0 || got.ModelCalls != 0 {
		t.Fatalf("untallied records affected spend: %+v", got)
	}
	typed(53, call, nil, sdktypes.VisibilityInternal)
	typed(55, child, nil, sdktypes.VisibilityInternal)
	run, err := p.Runs.Get(tenant, runID)
	if err != nil {
		t.Fatal(err)
	}
	var expected event.Tally
	expected.Call(call)
	expected.Child(child)
	want := expected.Usage()
	if run.Usage == nil || !reflect.DeepEqual(*run.Usage, want) || run.Spent != call.Cost.Micros {
		t.Fatalf("typed tally or spend differs: usage %+v, spent %d; want usage %+v, spent %d", run.Usage, run.Spent, want, call.Cost.Micros)
	}
	deliver(52, call)
	deliver(54, child)
	typed(53, call, nil, sdktypes.VisibilityInternal)
	typed(55, child, nil, sdktypes.VisibilityInternal)
	legacyFirst := call
	legacyFirst.AccountingID = "r1/a1/2"
	deliver(56, legacyFirst)
	typed(57, legacyFirst, nil, sdktypes.VisibilityInternal)
	if got := spendOf(p, tenant); got.Spend != 2*call.Cost.Micros || got.ModelCalls != 2 || got.Tokens != 90 {
		t.Fatalf("dual publication changed accounting: %+v", got)
	}
	run, err = p.Runs.Get(tenant, runID)
	if err != nil || run.Usage.Own.ModelCalls != 2 || run.Usage.Children.ModelCalls != 2 || run.UsageRecorded() {
		t.Fatalf("dual publication changed the live tally: %+v, %v", run, err)
	}
}
