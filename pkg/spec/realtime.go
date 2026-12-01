package spec

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/urmzd/humagen/pkg/realtime"
)

// RealtimeVoice is the openai realtime kind's block: live voice in a console
// session through OpenAI's Realtime API. Every field has a default, so
// `kind: openai` alone is enough with OPENAI_API_KEY set.
type RealtimeVoice struct {
	// BaseURL is the WebSocket endpoint. Empty is OpenAI's.
	BaseURL string `json:"base_url,omitempty"`
	// Key is the API key's reference. Left out: env:OPENAI_API_KEY.
	Key *Ref `json:"key,omitempty"`
	// Model speaks the answers; TranscriptionModel hears the person; Voice
	// is the voice. Empty are gpt-realtime-2.1, whisper-1 and marin.
	Model              string `json:"model,omitempty"`
	TranscriptionModel string `json:"transcription_model,omitempty"`
	Voice              string `json:"voice,omitempty"`
	// Language is the language people are expected to speak, an ISO 639-1
	// code such as en. Empty lets the provider tell.
	Language string `json:"language,omitempty"`
	// MaxDuration bounds one live conversation. Empty is 10m; at most 1h.
	MaxDuration string `json:"max_duration,omitempty"`
	// MaxCostMicros bounds what one live conversation spends, in micro-USD.
	// Zero is 1,000,000 ($1); at most 100,000,000.
	MaxCostMicros int64 `json:"max_cost_micros,omitempty"`
	// MaxLive bounds the live conversations one workspace has open on one
	// server at once. Zero is 4; at most 100.
	MaxLive int `json:"max_live,omitempty"`
	// Price is what the provider charges. Left out, the kind's published
	// price.
	Price *realtime.Price `json:"price,omitempty"`
}

// Realtime defaults and bounds.
const (
	DefaultRealtimeDuration          = 10 * time.Minute
	MaxRealtimeDuration              = time.Hour
	DefaultRealtimeCostMicros int64  = 1_000_000
	MaxRealtimeCostMicros     int64  = 100_000_000
	DefaultRealtimeLive              = 4
	MaxRealtimeLive                  = 100
	OpenAIRealtimeKey                = "env:OPENAI_API_KEY"
	realtimeNamePattern       string = `^[A-Za-z0-9][A-Za-z0-9._/-]{0,79}$`
)

var (
	realtimeName     = regexp.MustCompile(realtimeNamePattern)
	realtimeLanguage = regexp.MustCompile(`^[a-z]{2}$`)
)

// KeyRef is the block's key reference, or env:OPENAI_API_KEY.
func (r RealtimeVoice) KeyRef() string {
	if r.Key.Set() {
		return r.Key.Ref
	}
	return OpenAIRealtimeKey
}

// Duration is the block's bound on one live conversation.
func (r RealtimeVoice) Duration() time.Duration {
	if d, err := time.ParseDuration(r.MaxDuration); err == nil && d > 0 {
		return d
	}
	return DefaultRealtimeDuration
}

// CostMicros is the block's bound on what one live conversation spends.
func (r RealtimeVoice) CostMicros() int64 {
	if r.MaxCostMicros > 0 {
		return r.MaxCostMicros
	}
	return DefaultRealtimeCostMicros
}

// Live is the block's bound on a workspace's live conversations at once.
func (r RealtimeVoice) Live() int {
	if r.MaxLive > 0 {
		return r.MaxLive
	}
	return DefaultRealtimeLive
}

// PriceOr is the block's price, or def when it is left out.
func (r RealtimeVoice) PriceOr(def realtime.Price) realtime.Price {
	if r.Price != nil {
		return *r.Price
	}
	return def
}

// checkRealtime refuses a realtime kind that could not be built at start.
func checkRealtime(s Slot) error {
	if s.Kind != realtime.KindOpenAI {
		return nil
	}
	b, err := Block[RealtimeVoice](s)
	if err != nil {
		return fmt.Errorf("system: realtime: %s: %w", s.Kind, err)
	}
	if b.BaseURL != "" {
		if _, err := realtime.NewOpenAI(realtime.OpenAIConfig{BaseURL: b.BaseURL, Key: noKey}); err != nil {
			return fmt.Errorf("system: realtime: %s: base_url is a wss:// address (ws:// only on loopback)", s.Kind)
		}
	}
	for field, v := range map[string]string{"model": b.Model, "transcription_model": b.TranscriptionModel, "voice": b.Voice} {
		if v != "" && !realtimeName.MatchString(v) {
			return fmt.Errorf("system: realtime: %s: %s is letters, digits and . _ / -", s.Kind, field)
		}
	}
	if b.Language != "" && !realtimeLanguage.MatchString(b.Language) {
		return fmt.Errorf("system: realtime: %s: language is a two-letter code such as en", s.Kind)
	}
	if b.MaxDuration != "" {
		if d, err := time.ParseDuration(b.MaxDuration); err != nil || d < time.Minute || d > MaxRealtimeDuration {
			return fmt.Errorf("system: realtime: %s: max_duration is a duration from 1m to %s, such as 10m", s.Kind, MaxRealtimeDuration)
		}
	}
	if b.MaxCostMicros < 0 || b.MaxCostMicros > MaxRealtimeCostMicros {
		return fmt.Errorf("system: realtime: %s: max_cost_micros is from 0 to %d", s.Kind, MaxRealtimeCostMicros)
	}
	if b.MaxLive < 0 || b.MaxLive > MaxRealtimeLive {
		return fmt.Errorf("system: realtime: %s: max_live is from 0 to %d", s.Kind, MaxRealtimeLive)
	}
	if b.Price != nil && !b.Price.Valid() {
		return fmt.Errorf("system: realtime: %s: each price is from 0 to %d micro-USD", s.Kind, realtime.MaxPrice)
	}
	return nil
}

// noKey stands in for a key while a base URL is checked: nothing is dialed.
func noKey(context.Context) (string, error) { return "", nil }
