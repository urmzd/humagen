package join

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	saigetypes "github.com/urmzd/saige/agent/types"
)

var team = []Candidate{
	{Name: "lead", Description: "Coordinates the work."},
	{Name: "releaser", Description: "Cuts releases."},
	{Name: "oncall", Description: "Triages incidents."},
}

// Every agent is asked, at once, and each yes joins.
func TestEveryAgentIsAskedAndEachYesJoins(t *testing.T) {
	var running, peak atomic.Int32
	a := AskerFunc(func(_ context.Context, c Candidate, _ string) (Decision, error) {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		running.Add(-1)
		return Decision{Join: c.Name != "lead", Reason: "fits"}, nil
	})
	ds := Route(context.Background(), a, team, "the release broke prod")
	if len(ds) != 3 || ds[0].Agent != "lead" || ds[2].Agent != "oncall" {
		t.Fatalf("decisions = %+v", ds)
	}
	got := Joined(ds)
	if len(got) != 2 || got[0].Agent != "releaser" || got[1].Agent != "oncall" {
		t.Fatalf("joined = %+v", got)
	}
	if peak.Load() < 2 {
		t.Fatalf("agents were asked one at a time (peak %d)", peak.Load())
	}
}

// An agent that cannot be asked stays out, and so does everyone when nothing
// asks.
func TestFailingOrMissingAskerJoinsNobody(t *testing.T) {
	failing := AskerFunc(func(context.Context, Candidate, string) (Decision, error) {
		return Decision{Join: true}, errors.New("boom")
	})
	if got := Joined(Route(context.Background(), failing, team, "x")); len(got) != 0 {
		t.Fatalf("a failing asker joined %+v", got)
	}
	ds := Route(context.Background(), nil, team, "x")
	if len(ds) != 3 || len(Joined(ds)) != 0 {
		t.Fatalf("a nil asker: %+v", ds)
	}
}

type reply string

func (r reply) Stream(context.Context, saigetypes.Request) (<-chan saigetypes.Delta, error) {
	ch := make(chan saigetypes.Delta, 1)
	ch <- saigetypes.PartDelta{Text: string(r)}
	close(ch)
	return ch, nil
}

func TestModelReadsTheAnswer(t *testing.T) {
	for _, tc := range []struct {
		reply string
		join  bool
		err   bool
	}{
		{`{"join": true, "reason": "It cuts releases."}`, true, false},
		{"Sure.\n```json\n{\"join\": false, \"reason\": \"Not mine.\"}\n```", false, false},
		{`{"reason": "forgot"}`, false, true},
		{`yes`, false, true},
	} {
		d, err := Model{Provider: reply(tc.reply)}.Ask(context.Background(), team[1], "tag the release")
		if (err != nil) != tc.err || d.Join != tc.join {
			t.Errorf("%q: %+v, %v", tc.reply, d, err)
		}
		if err == nil && !strings.HasSuffix(d.Reason, ".") {
			t.Errorf("%q: reason %q", tc.reply, d.Reason)
		}
	}
}

// metered answers with a reply and its usage, and records the request.
type metered struct {
	reply   string
	options bool
	got     chan saigetypes.Request
	usage   []saigetypes.UsageDelta
	wait    bool
}

func (m *metered) SupportsOptions() bool { return m.options }

func (m *metered) Stream(ctx context.Context, req saigetypes.Request) (<-chan saigetypes.Delta, error) {
	if m.got != nil {
		m.got <- req
	}
	ch := make(chan saigetypes.Delta, 4)
	go func() {
		defer close(ch)
		if m.wait {
			<-ctx.Done()
			ch <- saigetypes.ErrorDelta{Error: ctx.Err()}
			return
		}
		ch <- saigetypes.PartDelta{Text: m.reply}
		for _, u := range m.usage {
			ch <- u
		}
	}()
	return ch, nil
}

// A model's question is bounded and heard: a provider that takes options is
// asked for a short answer, one that does not is sent none, and each call's
// usage reaches Meter once, merged, even when the provider reported none.
func TestModelBoundsAndMetersEachQuestion(t *testing.T) {
	var heard []saigetypes.UsageDelta
	meter := func(u saigetypes.UsageDelta) { heard = append(heard, u) }

	takes := &metered{reply: `{"join": true, "reason": "It cuts releases."}`, options: true, got: make(chan saigetypes.Request, 1),
		usage: []saigetypes.UsageDelta{{PromptTokens: 100, CompletionTokens: 5}, {PromptTokens: 20, CompletionTokens: 1}}}
	d, err := Model{Provider: takes, MaxOutput: 64, Meter: meter}.Ask(context.Background(), team[1], "tag the release")
	if err != nil || !d.Join {
		t.Fatalf("ask = %+v, %v", d, err)
	}
	req := <-takes.got
	if req.Options == nil || req.Options.MaxOutputTokens == nil || *req.Options.MaxOutputTokens != 64 || len(req.Tools) != 0 {
		t.Fatalf("a provider that takes options was sent %+v and %d tools", req.Options, len(req.Tools))
	}
	if len(heard) != 1 || heard[0].PromptTokens != 120 || heard[0].CompletionTokens != 6 {
		t.Fatalf("heard %+v, want one call of 120 and 6 tokens", heard)
	}

	plain := &metered{reply: `{"outcome": "stop", "reason": "They said stop."}`, got: make(chan saigetypes.Request, 1)}
	f, err := Model{Provider: plain, MaxOutput: 64, Meter: meter}.Followup(context.Background(), "build it", "never mind")
	if err != nil || f.Outcome != FollowupStop {
		t.Fatalf("followup = %+v, %v", f, err)
	}
	if req := <-plain.got; req.Options != nil {
		t.Fatalf("a provider that takes no options was sent %+v", req.Options)
	}
	// A call the provider reported nothing for is heard at a conservative
	// estimate, so limits still accrue: at least a token for every three
	// bytes sent, and the whole output cap.
	if len(heard) != 2 || heard[1].PromptTokens < len(followupQuestion)/3 || heard[1].CompletionTokens != 64 {
		t.Fatalf("an unreported call was heard as %+v", heard[len(heard)-1])
	}
}

// A join answer's reason is read as a follow-up's is: control characters
// and runs of space fold to one space, and it is cut short. An answer too
// long to be one line of JSON is refused.
func TestModelCleansTheReasonAndBoundsTheAnswer(t *testing.T) {
	d, err := Model{Provider: reply("{\"join\": true, \"reason\": \"It\\n\\tcuts   releases.\\u0007\"}")}.Ask(context.Background(), team[1], "tag it")
	if err != nil || d.Reason != "It cuts releases." {
		t.Fatalf("reason = %q, %v", d.Reason, err)
	}
	long := `{"join": true, "reason": "` + strings.Repeat("a", 10_000) + `"}`
	if _, err := (Model{Provider: reply(long)}).Ask(context.Background(), team[1], "tag it"); err == nil {
		t.Fatal("an answer far longer than one line of JSON was read")
	}
}

// A question that outlasts the model's Timeout ends, as an error, and is
// still heard.
func TestModelGivesUpAtItsTimeout(t *testing.T) {
	var heard int
	start := time.Now()
	_, err := Model{Provider: &metered{wait: true}, Timeout: 50 * time.Millisecond, Meter: func(saigetypes.UsageDelta) { heard++ }}.
		Ask(context.Background(), team[1], "tag the release")
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("a slow model answered %v after %s", err, time.Since(start))
	}
	if heard != 1 {
		t.Fatalf("heard %d calls, want 1", heard)
	}
}
