package platform

import (
	"context"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/journal"
)

// observeJournalRecord folds internal records on the primary run stream.
func (p *Platform) observeJournalRecord(ctx context.Context, e event.Envelope) {
	if delta, ok := e.Data.(event.MessageDelta); ok {
		p.recordTypedRetrievalCitation(e, delta)
		return
	}
	body, ok := e.Data.(event.Message)
	if !ok || len(body.Parent) != 0 || body.Role != string(saigetypes.RoleSystem) || body.Visibility != string(saigetypes.VisibilityInternal) {
		return
	}
	decoded, err := journal.DecodeMessage(body)
	if err != nil {
		return
	}
	message, ok := decoded.(saigetypes.SystemMessage)
	if !ok {
		return
	}
	for _, part := range message.Parts {
		switch record := part.(type) {
		case saigetypes.UsagePart:
			// Typed and legacy twins have different sequences, so only the
			// runtime's accounting ID can deduplicate them.
			if record.AccountingID != "" {
				report := usageReport(record)
				fold := e
				fold.Type, fold.Data = report.Type(), report
				p.observeUsage(ctx, fold)
			}
		case saigetypes.StatusPart:
			p.observeJournalStatus(ctx, e, record)
		}
	}
}

func usageReport(u saigetypes.UsagePart) event.Body {
	var cost *event.Cost
	if u.Cost != nil {
		cost = &event.Cost{Micros: u.Cost.Micros, Currency: u.Cost.Currency, AsOf: u.Cost.AsOf}
	}
	var serverTools map[string]int
	if len(u.ServerToolUses) > 0 {
		serverTools = make(map[string]int, len(u.ServerToolUses))
		for tool, count := range u.ServerToolUses {
			serverTools[string(tool)] = count
		}
	}
	if u.Child == "" {
		return event.UsageCall{
			AccountingID: u.AccountingID, SaigeAccountingID: u.CallID, Agent: u.Agent, Depth: u.Depth, Model: u.Model,
			Requests: u.Requests, PromptTokens: u.PromptTokens, CachedPromptTokens: u.CachedPromptTokens,
			CacheWriteTokens: u.CacheWriteTokens, CompletionTokens: u.CompletionTokens, ServerToolUses: serverTools,
			ResponseCacheHit: u.CacheHit, Cost: cost, ContextWindow: u.ContextWindow,
			FirstTokenMS: u.FirstTokenMS, DurationMS: u.DurationMS,
		}
	}
	total := event.Usage{
		ModelCalls: u.Calls, Requests: u.Requests, PromptTokens: u.PromptTokens, CachedPromptTokens: u.CachedPromptTokens,
		CacheWriteTokens: u.CacheWriteTokens, CompletionTokens: u.CompletionTokens, ServerToolUses: serverTools,
		Cost: cost, UnpricedCalls: u.Unpriced,
	}
	for _, c := range u.OtherCosts {
		total.OtherCosts = append(total.OtherCosts, event.Cost{Micros: c.Micros, Currency: c.Currency, AsOf: c.AsOf})
	}
	return event.UsageChild{AccountingID: u.AccountingID, RunID: u.Child, Agent: u.Agent, Depth: u.Depth, Usage: total}
}
