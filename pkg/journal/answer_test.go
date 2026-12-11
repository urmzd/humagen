package journal

import (
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	sdkjournal "github.com/urmzd/humagen-sdk/orchestration/journal"
)

func TestRunAnswerReadsLegacyAndSDKAttempts(t *testing.T) {
	j := New(100)
	add := func(run string, seq uint64, body event.Body) {
		t.Helper()
		if err := j.Append(event.Envelope{
			ID: "answer", Type: body.Type(), Tenant: "acme", Run: run, Seq: seq, Time: time.Now(), Data: body,
		}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	delta := func(text string, parent ...string) event.Body {
		t.Helper()
		body, err := sdkjournal.EncodeDelta(sdkjournal.Nest(parent, sdktypes.PartDelta{Text: text}))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	message := func(visibility sdktypes.Visibility, text string, parent ...string) event.Body {
		t.Helper()
		m := sdktypes.AssistantMsg(sdktypes.Text(text))
		m.Visibility = visibility
		body, err := sdkjournal.EncodeMessage(m, parent)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}

	add("root", 1, event.Text{Text: "Earlier. "})
	add("root", 2, event.Text{Text: "Old hidden child. ", Parent: []string{"child"}})
	add("root", 3, event.Resumed{})
	add("root", 4, event.Text{Text: "Duplicate dual text. "})
	add("root", 5, delta("Complete. "))
	add("root", 6, message(sdktypes.VisibilityExternal, "Complete. "))
	add("root", 7, delta("Stream"))
	add("root", 8, message(sdktypes.VisibilityInternal, "Hidden record. "))
	add("root", 9, message(sdktypes.VisibilityExternal, "Hidden child. ", "child"))
	add("root", 10, delta("Hidden child delta. ", "child"))
	add("root", 11, delta("ing."))
	add("other", 1, delta("Another run."))
	add("legacy-tail", 1, event.Text{Text: "Legacy text. "})
	add("legacy-tail", 2, message(sdktypes.VisibilityInternal, "Hidden record. "))
	add("legacy-tail", 3, event.Text{Text: "Still streaming."})
	add("typed-lag", 1, event.Text{Text: "Typed prefix and legacy tail."})
	add("typed-lag", 2, delta("Typed prefix"))

	if got, err := j.RunAnswer("acme", "root"); err != nil || got != "Earlier. Complete. Streaming." {
		t.Fatalf("answer = %q, %v", got, err)
	}
	for run, want := range map[string]string{
		"legacy-tail": "Legacy text. Still streaming.",
		"typed-lag":   "Typed prefix and legacy tail.",
	} {
		if got, err := j.RunAnswer("acme", run); err != nil || got != want {
			t.Fatalf("%s answer = %q, %v, want %q", run, got, err, want)
		}
	}
	if got, err := j.RunAnswer("other-tenant", "root"); err != nil || got != "" {
		t.Fatalf("another tenant's answer = %q, %v", got, err)
	}
}
