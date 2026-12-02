package app

import (
	"context"
	"fmt"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/realtime"
	"github.com/urmzd/humagen/pkg/spec"
)

// openRealtime builds the System spec's realtime slot. None, the default, is
// the zero Live: live voice is off, and a session's voice is one message at
// a time. The key is a reference read when a live conversation opens, never
// held.
func openRealtime(ctx context.Context, o Options, l loaded, keys credref.Resolver) (platform.Live, error) {
	slot := l.cfg.System.Spec.Realtime
	switch slot.Kind {
	case "", "none":
		return platform.Live{}, nil
	case realtime.KindOpenAI:
		b, err := spec.Block[spec.RealtimeVoice](slot)
		if err != nil {
			return platform.Live{}, fmt.Errorf("realtime: %w", err)
		}
		ref := b.KeyRef()
		p, err := realtime.NewOpenAI(realtime.OpenAIConfig{
			BaseURL: b.BaseURL, Model: b.Model, TranscriptionModel: b.TranscriptionModel, Voice: b.Voice,
			Key: func(ctx context.Context) (string, error) { return keys.Resolve(ctx, ref) },
		})
		if err != nil {
			return platform.Live{}, fmt.Errorf("realtime: %w", err)
		}
		return liveOf(p, p.Label(), b, b.PriceOr(realtime.OpenAIPrice)), nil
	default:
		p, err := build[realtime.Provider](ctx, o, spec.SlotRealtime, slot)
		if err != nil {
			return platform.Live{}, fmt.Errorf("realtime: %w", err)
		}
		// A registered kind's block is its own, so its bounds are the
		// defaults, and it is unpriced unless it prices itself.
		return liveOf(p, slot.Kind, spec.RealtimeVoice{}, realtime.Price{}), nil
	}
}

func liveOf(p realtime.Provider, label string, b spec.RealtimeVoice, price realtime.Price) platform.Live {
	return platform.Live{
		Provider: p, Label: label, Price: price, Language: b.Language,
		MaxDuration: b.Duration(), MaxMicros: b.CostMicros(), MaxLive: b.Live(),
	}
}
