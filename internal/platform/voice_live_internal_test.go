package platform

import (
	"context"
	"testing"

	"github.com/urmzd/humagen/pkg/realtime"
)

// Talking over an answer stops it between two of its parts too, when nothing
// is being said that instant but more is still to come: the rest of it is
// not said over the person.
func TestTalkingBetweenPartsStopsTheAnswer(t *testing.T) {
	c, err := (&realtime.Fake{}).Open(context.Background(), realtime.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var sent []LiveOut
	r := &live{
		LiveVoice: &LiveVoice{conn: c},
		send:      func(o LiveOut) error { sent = append(sent, o); return nil },
		chars:     map[string]int{},
		follow:    "r-1",
		from:      40,
		state:     LiveSpeaking,
	}
	if _, over := r.handle(context.Background(), realtime.Event{Kind: realtime.SpeechStarted}); over {
		t.Fatal("the conversation ended")
	}
	if r.follow != "" {
		t.Fatalf("the answer is still followed: %q", r.follow)
	}
	if len(sent) != 2 || sent[0].Type != "interrupted" || sent[1].State != LiveHearing {
		t.Fatalf("sent %+v, want interrupted, then hearing", sent)
	}
}
