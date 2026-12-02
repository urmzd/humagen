package spec

import (
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/realtime"
)

// The realtime slot is off by default, openai needs nothing but its kind,
// and a block that could not be built is refused when the file is read.
func TestTheRealtimeSlotIsCheckedWhenRead(t *testing.T) {
	var kinds Kinds
	for _, ok := range []Slot{{}, {Kind: "none"}, {Kind: "openai"}, {Kind: "openai", Block: MustJSON(RealtimeVoice{
		MaxDuration: "30m", MaxCostMicros: 5_000_000, MaxLive: 2, Language: "en", Voice: "cedar",
		BaseURL: "wss://example.com/v1/realtime", Price: &realtime.Price{AudioOut: 1},
	})}} {
		if err := kinds.check(SlotRealtime, ok); err != nil {
			t.Errorf("%+v: %v", ok, err)
		} else if err := checkRealtime(ok); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	for want, bad := range map[string]RealtimeVoice{
		"max_duration":    {MaxDuration: "2h"},
		"from 1m":         {MaxDuration: "10s"},
		"max_cost_micros": {MaxCostMicros: MaxRealtimeCostMicros + 1},
		"max_live":        {MaxLive: -1},
		"base_url":        {BaseURL: "https://api.openai.com/v1/realtime"},
		"wss://":          {BaseURL: "ws://proxy.example/v1/realtime"},
		"language":        {Language: "english"},
		"voice":           {Voice: "a voice"},
		"price":           {Price: &realtime.Price{TextIn: -1}},
	} {
		err := checkRealtime(Slot{Kind: "openai", Block: MustJSON(bad)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want an error naming %q", bad, err, want)
		}
	}
	if err := (Kinds{}).check(SlotRealtime, Slot{Kind: "groq"}); err == nil {
		t.Error("a realtime kind that does not exist was accepted")
	}
	if err := kinds.check(SlotRealtime, Slot{Kind: "openai", Block: []byte(`{"key":"sk_plain"}`)}); err == nil {
		t.Error("a key given as a value was accepted")
	}
	var zero RealtimeVoice
	if zero.KeyRef() != "env:OPENAI_API_KEY" || zero.Duration() != DefaultRealtimeDuration || zero.CostMicros() != 1_000_000 ||
		zero.Live() != 4 || zero.PriceOr(realtime.OpenAIPrice) != realtime.OpenAIPrice {
		t.Fatalf("defaults = %v %v %v %v", zero.KeyRef(), zero.Duration(), zero.CostMicros(), zero.Live())
	}
}
