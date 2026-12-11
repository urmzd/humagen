package platform

import (
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/journal"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/knowledge"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestTypedRetrievalCitationRequiresTheExactStoredEvidence(t *testing.T) {
	p := sourceGroundingPlatform(t)
	p.Threads = threads.NewStore()
	tag := wire.NewEvent(wire.Raise{ID: "turn", Tenant: "tenant", Agent: "worker", Text: "ask", At: p.now(), Context: map[string]string{runs.MetaProject: "Secret"}})
	if err := p.Runs.Record("run1", tag, 1); err != nil {
		t.Fatal(err)
	}
	proof := knowledge.CitationEvidence{
		Provider: "manual", Source: "private", Project: "Secret", DocumentID: "doc", Index: 7, Title: "Runbook",
		URI: "https://example.test/runbook", Text: "private evidence", Mode: knowledge.Indexed,
	}
	proofs, err := p.SourceEvidence.RecordQuery("tenant", "run1", "rag:1", []knowledge.CitationEvidence{proof})
	if err != nil || len(proofs) != 1 {
		t.Fatalf("could not record evidence: %+v, %v", proofs, err)
	}
	cite := sdktypes.CitationDelta{
		Citation:  sdktypes.Citation{Ordinal: 1, Kind: sdktypes.CitationRetrieval, URI: proof.URI, Title: proof.Title, Quote: proof.Text},
		Retrieval: &sdktypes.RetrievalSource{Label: proofs[0].Label, DocumentID: proof.DocumentID, SectionIndex: proof.Index},
	}
	deliver := func(d sdktypes.Delta) event.Envelope {
		t.Helper()
		record, err := journal.EncodeDelta(d)
		if err != nil {
			t.Fatal(err)
		}
		e := event.Envelope{Tenant: "tenant", Run: "run1", Type: record.Type(), Data: record, Time: p.now()}
		p.observeJournalRecord(t.Context(), e)
		return e
	}
	falseQuote, falseSection, noSource := cite, cite, cite
	falseQuote.Citation.Quote = "invented"
	falseSection.Retrieval = new(*cite.Retrieval)
	falseSection.Retrieval.SectionIndex++
	noSource.Retrieval = nil
	for _, d := range []sdktypes.Delta{falseQuote, falseSection, noSource, sdktypes.ToolExecDelta{ToolCallID: "child", Inner: cite}} {
		deliver(d)
	}
	if got, err := p.Runs.Get("tenant", "run1"); err != nil || len(got.Citations) != 0 {
		t.Fatalf("a citation was accepted without exact evidence: %+v, %v", got.Citations, err)
	}
	record := deliver(cite)
	deliver(cite)
	got, err := p.Runs.Get("tenant", "run1")
	if err != nil || len(got.Citations) != 1 || got.Citations[0].Mode != "indexed" {
		t.Fatalf("typed citation was lost or duplicated: %+v, %v", got.Citations, err)
	}
	reader := auth.Principal{Tenant: "tenant", Subject: "owner", Kind: auth.User, Scopes: []auth.Permission{auth.KnowledgeRead}}
	if result := p.ShownRunAs(reader, got); len(result.Citations) != 1 || result.Citations[0].Snippet != proof.Text {
		t.Fatalf("authorized reader lost the retained citation: %+v", result.Citations)
	}
	reader.Scopes = nil
	if result := p.ShownRunAs(reader, got); len(result.Citations) != 0 {
		t.Fatalf("typed citation survived permission removal: %+v", result.Citations)
	}
	if _, visible := p.ShownAPI(reader, record); visible {
		t.Fatal("raw typed citation reached a public reader")
	}
}
