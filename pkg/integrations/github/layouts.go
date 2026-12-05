package github

import (
	"context"
	"strings"
	"sync"
	"time"

	transport "github.com/urmzd/saige/orchestration/connectors/github"
	"github.com/urmzd/saige/orchestration/deliverystate"
)

// layouts records, for each run's native review, that it was posted in the
// current layout. Recovery reproduces a review byte for byte to match the
// digest it was posted with, so it must know the layout: a review with no
// record was posted by the code from before reviews read as prose. The
// record goes in the delivery store, beside the review's receipt, so every
// replica reads it; without one it is kept in this process, as the
// receipt is.
type layouts struct {
	store deliverystate.Store
	scope string
	mu    sync.Mutex
	local map[deliverystate.Key]string
}

// The layouts a run's record names: prose, prose with the agent's mark
// (presentation.AgentMark), which reviews carry since stale reviews are
// dismissed, and that with the arrow to the session at the end of the text
// in place of the footer under it, which reviews carry since the console
// may be private. An arrow record names the link it was posted with, on
// the line after the layout. A record with none of them is from before
// reviews read as prose.
const (
	proseLayout  = "prose"
	markedLayout = "prose+agent"
	arrowLayout  = "prose+agent+arrow"
)

// newLayouts keeps the records in cfg's delivery store. A record names its
// tenant, run and channel, which no other connector instance shares, so it
// is not kept per instance: it outlives a receipt kept under another scope.
func newLayouts(cfg Config) *layouts {
	return &layouts{store: cfg.DeliveryState, scope: "review-layout", local: map[deliverystate.Key]string{}}
}

func (l *layouts) key(v transport.View) deliverystate.Key {
	tenant := v.Tenant
	if tenant == "" {
		tenant = "-"
	}
	return deliverystate.Key{Tenant: tenant, Scope: l.scope, Run: v.RunID, Channel: v.Channel, Target: "review"}
}

// markArrow records the rendered footnote before posting. The transport checks
// for a posted review first and sends that recovery through posted instead.
func (l *layouts) markArrow(v transport.View, link, footnote string) (string, string, error) {
	record, err := l.update(v, func(old string) string {
		if strings.HasPrefix(old, arrowLayout+"\n") {
			_, link, _ = layoutParts(old)
		}
		return arrowLayout + "\n" + link + "\n" + footnote
	})
	_, link, footnote = layoutParts(record)
	return link, footnote, err
}

func (l *layouts) record(v transport.View, layout string) error {
	_, err := l.update(v, func(string) string { return layout })
	return err
}

func (l *layouts) update(v transport.View, change func(string) string) (string, error) {
	key := l.key(v)
	if l.store == nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		value := change(l.local[key])
		l.local[key] = value
		return value, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var value string
	err := l.store.Update(ctx, key, func(old []byte) ([]byte, bool, error) {
		value = change(string(old))
		if value == string(old) {
			return old, false, nil
		}
		return []byte(value), false, nil
	})
	return value, err
}

// posted reports the layout v's review was posted in: arrowLayout with the
// link it was posted with, markedLayout, proseLayout, or "" for the layout
// from before reviews read as prose.
func (l *layouts) posted(v transport.View) (layout, link, footnote string, err error) {
	record, err := l.update(v, func(old string) string { return old })
	layout, link, footnote = layoutParts(record)
	return layout, link, footnote, err
}

func layoutParts(record string) (layout, link, footnote string) {
	layout, rest, _ := strings.Cut(record, "\n")
	switch layout {
	case arrowLayout:
		link, footnote, _ = strings.Cut(rest, "\n")
		return layout, link, footnote
	case proseLayout, markedLayout:
		if record == layout {
			return layout, "", ""
		}
	}
	return "", "", ""
}
