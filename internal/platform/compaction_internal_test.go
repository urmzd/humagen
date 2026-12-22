package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
)

func requestOn(provider, model string) runtime.Request {
	return runtime.Request{Tenant: "acme", RunID: "r1", Definition: native.Revision{Name: "a", Version: "1", Spec: native.Spec{Name: "a", Provider: provider, Model: model}}}
}

// Every run has a budget: the one its settings name, a share of the window
// the catalog lists, or, for a model it does not know, none to guess at but
// a compaction when the model refuses a request as too long.
func TestEveryRunCompacts(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	known := p.withContextBudget(requestOn("openai", "gpt-4o")).Compaction
	if known == nil || known.MaxInputTokens != 128_000*compactPercent/100 {
		t.Fatalf("a known model's budget = %+v", known)
	}
	searches := requestOn(nativeRef([]string{"web_search"}, "openai"), "gpt-4o")
	if got := p.withContextBudget(searches).Compaction; got == nil || got.MaxInputTokens != known.MaxInputTokens {
		t.Fatalf("the budget with a tool the model runs = %+v", got)
	}
	unknown := p.withContextBudget(requestOn("offline", "offline")).Compaction
	if unknown == nil || unknown.MaxInputTokens != 0 || !unknown.OnRequest {
		t.Fatalf("an unknown model's budget = %+v", unknown)
	}
	set := requestOn("openai", "gpt-4o")
	set.Compaction = &native.Compaction{MaxInputTokens: 5000}
	if got := p.withContextBudget(set).Compaction; got.MaxInputTokens != 5000 {
		t.Fatalf("compaction_tokens became %+v", got)
	}
}

func exchange(q, a string) []native.Message {
	return []native.Message{{Role: native.RoleUser, Text: q}, {Role: native.RoleAssistant, Text: a}}
}

func TestATranscriptIsCutAtAPersonsMessage(t *testing.T) {
	history := slices.Concat(exchange("q1", "a1"), exchange("q2", "a2"), exchange("q3", "a3"))
	for name, c := range map[string]struct {
		sizes []int
		keep  int
		want  int
	}{
		"all of it fits":                        {[]int{1, 1, 1, 1, 1, 1}, 10, 0},
		"the newest two fit":                    {[]int{5, 5, 1, 1, 1, 1}, 6, 2},
		"an answer is not kept alone":           {[]int{5, 5, 5, 1, 1, 1}, 4, 4},
		"the newest is kept past its share":     {[]int{5, 5, 5, 5, 6, 1}, 4, 4},
		"a newest far past its share goes too":  {[]int{5, 5, 5, 5, 90, 1}, 4, 6},
		"a long answer goes with its question":  {[]int{5, 5, 5, 5, 1, 90}, 4, 6},
		"a question alone is not kept for long": {[]int{1, 90, 1, 1, 1, 1}, 5, 2},
	} {
		if got := transcriptCut(history, c.sizes, c.keep); got != c.want {
			t.Errorf("%s: cut at %d, want %d", name, got, c.want)
		}
	}
}

// A summary stands only for the very messages it was made from, and the one
// for the most of them is sent.
func TestASummaryStandsOnlyForItsOwnMessages(t *testing.T) {
	history := slices.Concat(exchange("q1", "a1"), exchange("q2", "a2"), exchange("q3", "a3"))
	digests := transcriptDigests(history)
	rec := transcriptRecord{Summaries: []transcriptSummary{
		{Digest: digests[3], Through: 4, Text: "two"}, {Digest: digests[1], Through: 2, Text: "one"},
	}}
	if got := rec.best(history); got.Text != "two" {
		t.Fatalf("best = %+v", got)
	}
	if got := rec.best(history[:2]); got.Text != "one" {
		t.Fatalf("best of an earlier run's history = %+v", got)
	}
	branch := slices.Clone(history)
	branch[2].Text = "another way"
	if got := rec.best(branch); got.Text != "one" {
		t.Fatalf("best of another branch = %+v", got)
	}
	branch[0].Text = "taken out"
	if got := rec.best(branch); got.Through != 0 {
		t.Fatalf("a changed transcript was sent %+v", got)
	}
	sent := sentSummary(history, rec.best(history))
	if len(sent) != 3 || sent[0].Role != native.RoleUser || !strings.HasSuffix(sent[0].Text, "\n\ntwo") || sent[1].Text != "q3" {
		t.Fatalf("sent %+v", sent)
	}
	if len(history) != 6 || history[0].Text != "q1" {
		t.Fatal("the transcript itself was changed")
	}
}

// A run that waits on a person keeps the summary it was sent however many
// are made after it, and lets it go once it is over.
func TestAnUnfinishedRunKeepsTheSummaryItWasSent(t *testing.T) {
	over := map[string]bool{}
	summary := func(n int) transcriptSummary {
		return transcriptSummary{Digest: strings.Repeat("d", n), Through: n, Text: "s"}
	}
	rec := transcriptRecord{}.keep("waits", summary(1), over)
	for n := 2; n <= 9; n++ {
		id := strings.Repeat("r", n)
		rec = rec.keep(id, summary(n), over)
		over[id] = true
	}
	if _, ok := rec.find("d"); !ok || rec.Runs["waits"] != "d" || len(rec.Summaries) != maxTranscriptSummaries+1 {
		t.Fatalf("kept %+v", rec)
	}
	over["waits"] = true
	rec = rec.keep("last", summary(10), over)
	if _, ok := rec.find("d"); ok || len(rec.Runs) != 1 || len(rec.Summaries) != maxTranscriptSummaries {
		t.Fatalf("after it ended, kept %+v", rec)
	}
	// An attempt sent no summary forgets the one an earlier attempt was.
	if rec = rec.keep("last", transcriptSummary{}, over); len(rec.Runs) != 0 {
		t.Fatalf("still says %+v", rec.Runs)
	}
}

func TestATranscriptIsReadInBoundedPieces(t *testing.T) {
	history := slices.Concat(exchange("q1", "a1"), exchange(strings.Repeat("x", 100), "a2"))
	got := transcriptPieces(history, []int{4, 4, 25, 4}, 8)
	if len(got) != 3 || got[0] != "Person: q1\n\nAgent: a1\n\n" || !strings.HasPrefix(got[1], "Person: xxx") || len(got[1]) > 40 || got[2] != "Agent: a2\n\n" {
		t.Fatalf("pieces = %q", got)
	}
}

// Asked to stop while the summary is written, the run stops. A stop that
// comes after it is left for the turn itself to hear.
func TestAStopIsHeardWhileASummaryIsWritten(t *testing.T) {
	p := &Platform{}
	stops := make(chan turn.Stop, 1)
	ctx := turn.WithStopSignal(t.Context(), stops)
	began := make(chan struct{})
	waits := turn.Func(func(ctx context.Context, _ turn.Pinned, _ turn.Input, _ func(context.Context, event.Body) error) (turn.Result, error) {
		close(began)
		select {
		case s := <-turn.StopSignal(ctx):
			return turn.Result{Text: "half a summ", Stopped: &s}, nil
		case <-time.After(10 * time.Second):
			return turn.Result{}, errors.New("never asked to stop")
		}
	})
	go func() {
		<-began
		stops <- turn.Stop{By: "ana"}
	}()
	text, stopped, err := p.writeSummary(ctx, waits, requestOn("openai", "gpt-4o"), 0, "", "q", nil)
	if err != nil || text != "" || stopped == nil || stopped.By != "ana" {
		t.Fatalf("text %q, stopped %+v, err %v", text, stopped, err)
	}

	quick := turn.Func(func(context.Context, turn.Pinned, turn.Input, func(context.Context, event.Body) error) (turn.Result, error) {
		return turn.Result{Text: "a summary"}, nil
	})
	if text, stopped, err = p.writeSummary(ctx, quick, requestOn("openai", "gpt-4o"), 0, "", "q", nil); err != nil || stopped != nil || text != "a summary" {
		t.Fatalf("text %q, stopped %+v, err %v", text, stopped, err)
	}
	stops <- turn.Stop{By: "bo"}
	select {
	case s := <-stops:
		if s.By != "bo" {
			t.Fatalf("stop = %+v", s)
		}
	case <-time.After(time.Second):
		t.Fatal("the summary's turn took a stop meant for the run's own")
	}
}

// The turn that writes a summary is given the run's model and nothing it
// may do: no tool, source, agent, area or person's context.
func TestTheSummarysTurnIsGrantedNothing(t *testing.T) {
	p := &Platform{}
	req := requestOn(nativeRef([]string{"web_search"}, "openai"), "gpt-4o")
	req.Pin.Hash = "sha256:0123456789abcdef"
	req.Ephemeral, req.Shared, req.Park, req.Meta = "private", "shared", true, map[string]string{"k": "v"}
	spec := &req.Definition.Spec
	spec.Tools, spec.Sources, spec.Access.Spawn, spec.Access.WorkspaceAreas = []string{"shell"}, []native.Source{{Name: "s"}}, []string{"b"}, []string{"x/"}
	spec.Fallbacks = []native.ModelRef{{Provider: nativeRef([]string{"web_search"}, "anthropic"), Model: "m"}}
	var got runtime.Request
	inner := turn.Func(func(ctx context.Context, _ turn.Pinned, _ turn.Input, emit func(context.Context, event.Body) error) (turn.Result, error) {
		got, _ = runtime.RequestFrom(ctx)
		_ = emit(ctx, event.Text{Text: "words"})
		_ = emit(ctx, event.UsageCall{AccountingID: "x", PromptTokens: 7})
		return turn.Result{Text: "a summary"}, nil
	})
	var sent []event.Body
	if _, _, err := p.writeSummary(t.Context(), inner, req, 0, "before", "q", func(_ context.Context, b event.Body) error { sent = append(sent, b); return nil }); err != nil {
		t.Fatal(err)
	}
	s := got.Definition.Spec
	if s.Provider != "openai" || s.Model != "gpt-4o" || len(s.Fallbacks) != 1 || s.Fallbacks[0].Provider != "anthropic" {
		t.Errorf("model = %s/%s, fallbacks %+v", s.Provider, s.Model, s.Fallbacks)
	}
	if len(s.Tools)+len(s.Sources)+len(s.Access.Spawn)+len(s.Access.WorkspaceAreas)+len(got.Meta)+len(got.History) != 0 || got.Ephemeral != "" || got.Shared != "" || got.Park || got.Session != nil {
		t.Errorf("granted %+v", got)
	}
	if runtime.DeploymentName(got.Pin) == runtime.DeploymentName(req.Pin) || got.Accounting != "r1/a1/summary-1" || !strings.Contains(got.Text, "before") {
		t.Errorf("pin %+v, accounting %q", got.Pin, got.Accounting)
	}
	if len(sent) != 1 || sent[0].(event.UsageCall).Depth != 1 {
		t.Errorf("the run's stream was sent %+v", sent)
	}
	if spec.Provider == "openai" || spec.Fallbacks[0].Provider == "anthropic" {
		t.Error("the run's own spec was changed")
	}
}

// Ahead of a turn: a transcript over its share is sent as a summary and its
// newest messages; the next turn is sent the same one without asking for it
// again; one that reads differently gets its own; a run that continues after
// a wait is sent what it was before; and a run with an allowance of its own,
// or on a model whose window is not known, is sent the transcript whole.
func TestATranscriptIsCompactedAheadOfATurn(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	inner := turn.Func(func(context.Context, turn.Pinned, turn.Input, func(context.Context, event.Body) error) (turn.Result, error) {
		asked++
		return turn.Result{Text: "summary " + strings.Repeat("i", asked)}, nil
	})
	long := strings.Repeat("plan the launch ", 200)
	history := slices.Concat(exchange("q1 "+long, "a1"), exchange("q2 "+long, "a2"), exchange("q3 "+long, "a3"))
	size := messageTokens(history[0])
	send := func(run string, history []native.Message, change func(*runtime.Request)) ([]native.Message, error) {
		t.Helper()
		req := requestOn("openai", "gpt-4o")
		req.RunID, req.History, req.Compaction = run, history, &native.Compaction{MaxInputTokens: size * 7 / 2}
		if change != nil {
			change(&req)
		}
		got, stop, err := p.compactTranscript(t.Context(), "s1", inner, req, len(history), nil)
		if stop != nil {
			t.Fatalf("stopped by %+v", stop)
		}
		return got, err
	}
	want := func(step string, got []native.Message, err error, calls, messages int, first string) {
		t.Helper()
		if err != nil || asked != calls || len(got) != messages || !strings.HasSuffix(got[0].Text, first) {
			t.Fatalf("%s: %d messages after %d calls, first %.60q, err %v", step, len(got), asked, fmt.Sprint(got), err)
		}
	}
	got, err := send("r1", history, nil)
	want("the first long turn", got, err, 1, 3, "\n\nsummary i")
	later := append(slices.Clone(history), exchange("q4", "a4")...)
	got, err = send("r2", later, nil)
	want("the next turn", got, err, 1, 5, "\n\nsummary i")

	edited := slices.Clone(history)
	edited[0].Text = "taken out " + long
	got, err = send("r3", edited, nil)
	want("an edited transcript", got, err, 2, 3, "\n\nsummary ii")

	resume := func(r *runtime.Request) { r.Resume = &native.Parked{} }
	got, err = send("r1", history, resume)
	want("a run that waited", got, err, 2, 3, "\n\nsummary i")
	got, err = send("never sent one", history, resume)
	want("a run that waited from before", got, err, 2, 6, long)

	got, err = send("r4", edited[:2:2], func(r *runtime.Request) { r.Budget = &turn.Budget{Tokens: 1} })
	want("a run with an allowance", got, err, 2, 2, long)
	other := slices.Clone(history)
	other[2].Text = "another " + long
	got, err = send("r5", other, func(r *runtime.Request) { r.Compaction = &native.Compaction{OnRequest: true} })
	want("a model with no known window", got, err, 2, 6, long)

	if err := p.forgetConversation("acme", "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.transcripts.Lookup("acme", "s1"); err == nil {
		t.Fatal("a deleted session keeps its summary")
	}
}
