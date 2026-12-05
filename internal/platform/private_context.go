package platform

import (
	"context"
	"errors"

	"github.com/urmzd/saige/orchestration/runtime"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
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
	if err := p.markPrivateLocked(tenant, run); err != nil {
		return err
	}
	// The run itself reads with its person's account: its conversation
	// records whose answer it holds, so another person's later turns are
	// not sent it (withheld, admitForeign).
	got, err := p.Runs.Get(tenant, run)
	if err != nil {
		return err
	}
	if person := personOf(got.Actor); person != "" && got.Thread != "" {
		// A conversation from before threads keeps no record: its later
		// turns are sent its runs, which carry their own marks (withheld).
		transcript := wire.Meta(got.Tag())[wire.MetaSession] != ""
		if err := p.Threads.MarkPrivateFor(tenant, got.Thread, person, transcript); err != nil && !errors.Is(err, threads.ErrNotFound) {
			return err
		}
	}
	return nil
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

// privateRun reports whether a run used anything private: a person's own
// skill or personal memory pinned on it (MetaPrivateLibraryContext,
// MetaPersonalMemoryContext, recorded in ContextFlags), or private context
// it read mid-run (runs.Run.UsesPrivateContext). Memory, replay, evals and
// routing leave such a run out.
func (p *Platform) privateRun(run runs.Run) bool {
	meta := wire.Meta(run.Tag())
	return run.UsesPrivateContext() || meta[MetaPrivateLibraryContext] == "true" || meta[MetaPersonalMemoryContext] == "true" || p.ContextFlags.Has(run.Tenant, run.ID)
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
	if p.privateRun(run) || p.RunUsesPersonalSources(ctx, run) {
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
