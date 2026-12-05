package wire

import (
	"encoding/json"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
)

// RepositoryContextOf reads a run's repository guidance from either journal
// format. The typed record must be an internal system message of this run.
func RepositoryContextOf(e event.Envelope) (event.ContextLoaded, bool, error) {
	switch b := e.Data.(type) {
	case event.ContextLoaded:
		return b, true, nil
	case event.Message:
		if len(b.Parent) != 0 || !b.Internal() || b.Role != string(saigetypes.RoleSystem) {
			break
		}
		for _, raw := range b.Parts {
			var header struct {
				Type saigetypes.PartKind `json:"type"`
			}
			if json.Unmarshal(raw, &header) != nil || header.Type != saigetypes.KindRepositoryContext {
				continue
			}
			part, err := saigetypes.UnmarshalPart(raw)
			if err != nil {
				return event.ContextLoaded{}, false, err
			}
			c, ok := part.(saigetypes.RepositoryContextPart)
			if !ok {
				continue
			}
			out := event.ContextLoaded{
				Repository: c.Repository, Ref: c.Ref, Digest: c.Digest, OfferedSkills: c.OfferedSkills,
				Files: make([]event.ContextFile, 0, len(c.Files)),
			}
			for _, f := range c.Files {
				out.Files = append(out.Files, event.ContextFile(f))
			}
			return out, true, nil
		}
	}
	return event.ContextLoaded{}, false, nil
}
