package platform_test

import (
	"context"
	"sync"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// recordReads counts the records read by key, by namespace and key.
type recordReads struct {
	state.Store
	mu   sync.Mutex
	seen map[[2]string]int
}

func (l *recordReads) Lookup(ctx context.Context, namespace, tenant, key string) (state.Record, error) {
	l.mu.Lock()
	l.seen[[2]string{namespace, key}]++
	l.mu.Unlock()
	return l.Store.Lookup(ctx, namespace, tenant, key)
}

func (l *recordReads) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = map[[2]string]int{}
}

func (l *recordReads) of(namespace, key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen[[2]string{namespace, key}]
}

// Reading a session reads its record a few times, not again for every
// question each of its turns asks of where it lives: on a database every
// read is a round trip, and the session page waits on all of them.
func TestReadingASessionReadsItsRecordAFewTimesWhateverItsTurns(t *testing.T) {
	store := &recordReads{Store: state.NewMemory(), seen: map[[2]string]int{}}
	c := &cast{says: map[string][][]sdktypes.Delta{
		"lead":   {tagging("helper", "Draft the note"), say("The helper drafted it."), say("Shorter now."), say("Done.")},
		"helper": {say("Here is the note.")},
	}, spawn: map[string][]string{"lead": {"helper"}}}
	p := stage(t, c, platform.Config{Backends: platform.Backends{State: store}, Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	root, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "lead", Text: "Ask the helper for a note"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	for _, text := range []string{"Make it shorter.", "Thanks."} {
		v, err := p.PostSession(t.Context(), admin, root.ID, platform.MessageInput{Text: text}, platform.SessionMessageOptions{})
		if err != nil {
			t.Fatal(err)
		}
		await(t, p, v.Messages[len(v.Messages)-1].Run.ID, runs.Completed)
	}
	store.reset()
	view, err := p.ReadSession(t.Context(), admin, root.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if answers := len(view.Messages); answers < 6 {
		t.Fatalf("the session holds %d messages, want 3 asked and 3 answered", answers)
	}
	// It was 54 here, about ten for each answer, as each turn asked again
	// where it lives. Now it does not grow with the turns.
	if n := store.of("threads", "t:"+root.ID); n > 12 {
		t.Fatalf("reading the session read its record %d times, want at most 12", n)
	}
}
