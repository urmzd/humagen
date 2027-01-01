package library

import (
	"sync"
	"time"
)

// OfferedFor is how long Offered trusts its last read of a scope: a revision
// another process publishes is offered within it, and one this process
// publishes at once. A skill is never unpublished, so what an earlier read
// offers can still be loaded.
const OfferedFor = 5 * time.Second

// maxOfferedScopes bounds the scopes Offered keeps the last read of.
const maxOfferedScopes = 4096

// Offer is a published skill as a list offers it: what it is called and what
// it is for, without its instructions or files.
type Offer struct {
	Name        string
	Description string
	// Files reports that the skill has supporting files.
	Files bool
}

// offered keeps the last read of each scope. The zero value is ready.
type offered struct {
	mu sync.Mutex
	// writes counts this process's writes, so a read one overlapped is not
	// kept.
	writes uint64
	reads  map[string]offeredRead
}

type offeredRead struct {
	at         time.Time
	offers     []Offer
	unreadable []string
}

// wrote is told of every write of a skill record.
func (o *offered) wrote(tenant string, scope Scope) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.writes++
	delete(o.reads, offeredKey(tenant, scope))
}

func offeredKey(tenant string, scope Scope) string { return tenant + "\x00" + scope.Key() }

// Offered returns the published skills of a scope as a list offers them, by
// name, and the names of the skills there this release cannot read. Every
// turn that may load a skill reads it, so it is read from the store at most
// once every OfferedFor; Published reads one skill as it is now. The answer
// is shared, so the caller changes none of it.
func (s *Store) Offered(tenant string, scope Scope) ([]Offer, []string, error) {
	key := offeredKey(tenant, scope)
	s.offered.mu.Lock()
	last, ok := s.offered.reads[key]
	writes := s.offered.writes
	s.offered.mu.Unlock()
	if ok && time.Since(last.at) < OfferedFor {
		return last.offers, last.unreadable, nil
	}
	at := time.Now()
	published, unreadable, err := s.ListPublished(tenant, scope)
	if err != nil {
		return nil, nil, err
	}
	offers := make([]Offer, 0, len(published))
	for _, r := range published {
		// A package's own SKILL.md is not a supporting file.
		offers = append(offers, Offer{Name: r.Name, Description: r.Description, Files: len(r.Files) > 1})
	}
	s.offered.mu.Lock()
	defer s.offered.mu.Unlock()
	if s.offered.writes == writes {
		if s.offered.reads == nil || len(s.offered.reads) >= maxOfferedScopes {
			s.offered.reads = map[string]offeredRead{}
		}
		s.offered.reads[key] = offeredRead{at: at, offers: offers, unreadable: unreadable}
	}
	return offers, unreadable, nil
}
