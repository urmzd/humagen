package platform

import (
	"context"

	"github.com/urmzd/saige/flow/runtime"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

// MarkPrivateContext must succeed before a person-scoped tool executes. It
// shares admission with publication and never changes accepted tag identity.
//
// When the run answers where its person alone reads, its conversation is
// marked too (privateThread), so every later turn of it is admitted private
// (private_tree.go). In a conversation others read, what the run found was
// answered to all of them, and each later turn is its own poster's request:
// the run alone carries the mark.
func (p *Platform) MarkPrivateContext(tenant, run string) error {
	p.admission.Lock()
	defer p.admission.Unlock()
	return p.markPrivateLocked(tenant, run)
}

// markPrivateLocked is MarkPrivateContext for a caller holding admission.
func (p *Platform) markPrivateLocked(tenant, runID string) error {
	if err := p.Runs.MarkPrivateContext(tenant, runID); err != nil {
		return err
	}
	run, err := p.Runs.Get(tenant, runID)
	if err != nil {
		return err
	}
	if run.Thread == "" || p.ContextFlags == nil {
		return nil
	}
	if person := personOf(run.Actor); person == "" || p.aloneWith(runtime.Request{Tenant: tenant, RunID: runID}, person) != nil {
		return nil
	}
	return p.ContextFlags.Mark(tenant, privateThread(run.Thread))
}

func (p *Platform) runNeedsSummary(ctx context.Context, run runs.Run, destination string) bool {
	// A source name can be deleted and recreated with different authority.
	// Publication also checks retained query-time proofs so a later local
	// collection cannot relabel external or unknown historical evidence.
	proofs, err := p.SourceEvidence.ForRun(run.Tenant, run.ID)
	if err != nil {
		// Unread proofs may be external: summarize rather than publish.
		return true
	}
	for _, proof := range proofs {
		if proof.Provider != "manual" {
			return true
		}
	}
	if run.UsesPrivateContext() || wire.Meta(run.Tag())[MetaPersonalMemoryContext] == "true" || wire.Meta(run.Tag())[MetaPrivateLibraryContext] == "true" || p.ContextFlags.Has(run.Tenant, run.ID) || p.RunUsesPersonalSources(ctx, run) {
		return true
	}
	revision, err := p.Catalog().Get(ctx, run.Tenant, run.Agent, run.Rev)
	if err != nil || p.grantsPersonScoped(ctx, run.Tenant, revision.Spec.Tools, run.CreatedAt) {
		return true
	}
	for _, source := range runs.SourcesOf(wire.Meta(run.Tag())) {
		if !p.SourceMayPublishIn(run.Tenant, source, destination) {
			return true
		}
	}
	return false
}

// RunRequiresReviewedSummary classifies the complete call tree for passive
// snapshots as well as live publication, including inherited private results.
func (p *Platform) RunRequiresReviewedSummary(ctx context.Context, run runs.Run, destination string) bool {
	tree, err := p.Runs.Tree(run.Tenant, run.ID)
	if err != nil {
		return true
	}
	for _, entry := range tree {
		if p.runNeedsSummary(ctx, entry, destination) {
			return true
		}
	}
	return false
}
