package github

import (
	"context"
	"strings"
	"sync"
	"time"

	transport "github.com/urmzd/saige/flow/connectors/github"
	"github.com/urmzd/saige/flow/deliverystate"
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

// markArrow records that v's review is posted in the current layout, with
// the agent's mark and an arrow to link, which may be "".
func (l *layouts) markArrow(v transport.View, link string) error {
	return l.record(v, arrowLayout+"\n"+link)
}

// record records that v's review is posted in layout.
func (l *layouts) record(v transport.View, layout string) error {
	key := l.key(v)
	if l.store == nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.local[key] = layout
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return l.store.Update(ctx, key, func([]byte) ([]byte, bool, error) { return []byte(layout), false, nil })
}

// posted reports the layout v's review was posted in: arrowLayout with the
// link it was posted with, markedLayout, proseLayout, or "" for the layout
// from before reviews read as prose.
func (l *layouts) posted(v transport.View) (layout, link string, err error) {
	key := l.key(v)
	var record string
	if l.store == nil {
		l.mu.Lock()
		record = l.local[key]
		l.mu.Unlock()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err = l.store.Update(ctx, key, func(old []byte) ([]byte, bool, error) {
			record = string(old)
			return old, false, nil
		})
	}
	switch layout, link, _ = strings.Cut(record, "\n"); {
	case layout == arrowLayout:
		return layout, link, err
	case record == proseLayout || record == markedLayout:
		return record, "", err
	}
	return "", "", err
}
