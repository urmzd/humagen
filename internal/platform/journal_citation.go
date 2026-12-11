package platform

import (
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/journal"
)

func (p *Platform) recordTypedRetrievalCitation(e event.Envelope, body event.MessageDelta) {
	if body.Kind != sdktypes.WireCitation || len(body.Parent) != 0 {
		return
	}
	delta, _, err := journal.DecodeDelta(body)
	if err != nil {
		return
	}
	c, ok := delta.(sdktypes.CitationDelta)
	if !ok || c.Retrieval == nil || c.Citation.Kind != sdktypes.CitationRetrieval || c.ToolCallID != "" {
		return
	}
	source := c.Retrieval
	cited := e
	cited.Type = event.TypeCitation
	cited.Data = event.Citation{
		Label: source.Label, Text: c.Citation.Quote, Index: max(c.Citation.Ordinal-1, 0),
		Source: event.Provenance{
			DocumentUUID: source.DocumentID, DocumentTitle: c.Citation.Title, SourceURI: c.Citation.URI,
			SectionIndex: source.SectionIndex,
		},
	}
	// The runtime carries the coordinates. Only the independently
	// retained query evidence authorizes the contents.
	metadata, _, trusted := p.trustedCitation(cited)
	if !trusted {
		return
	}
	if err := p.Runs.RecordCitation(cited, metadata); err != nil {
		p.log.Error("typed citation could not be retained", "error", err)
	}
}
