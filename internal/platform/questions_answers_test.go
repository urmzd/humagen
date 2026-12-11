package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/runs"
)

// threeWrites stages an agent whose one model message makes three gated
// writes and asks one question, and parks a run of it, asked by ada. Its
// writes are approved by operators and by ada, who may never approve her own
// work; grace answers its question.
func threeWrites(t *testing.T) (*platform.Platform, runs.Run, []string, string) {
	t.Helper()
	write := func(id, path string) []sdktypes.Delta {
		return agenttest.ToolCallResponse(id, platform.ToolFileWrite, map[string]any{"path": path, "content": "x"})
	}
	c := &cast{continues: true,
		says: map[string][][]sdktypes.Delta{
			"batcher": {
				together(
					write("call-a", "a.md"),
					write("call-b", "b.md"),
					write("call-c", "c.md"),
					agenttest.ToolCallResponse("call-colour", "ask_person", map[string]any{"question": "Which colour?", "options": []any{"red", "blue"}}),
				),
				say("Done."),
			},
		},
		tools: map[string][]string{"batcher": {"ask_person", platform.ToolFileWrite}},
		shape: map[string]func(*wire.AgentSpec){
			"batcher": func(s *wire.AgentSpec) {
				s.Approvals, s.Approvers = []string{platform.ToolFileWrite}, []string{"role:operator", "ada"}
				s.Answerers = []string{"grace"}
			},
		},
	}
	p := stage(t, c, platform.Config{})
	run := ask(t, p, "api-batcher", "batcher")
	asked := run.Waits()
	if len(asked) != 4 {
		t.Fatalf("the run waits on %d questions, want 4", len(asked))
	}
	questionsFor(t, p, run.ID, 4)
	return p, run, []string{asked[0].ID, asked[1].ID, asked[2].ID}, asked[3].ID
}

// statuses is each answer's question and status, in order.
func statuses(got []platform.BatchAnswer) string {
	out := make([]string, len(got))
	for i, a := range got {
		out[i] = a.Question + "=" + a.Status
	}
	return strings.Join(out, " ")
}

// A batch answers exactly the questions it names, each through the checks a
// single answer passes, and says of each what became of it: answered by this
// request, settled before it, refused and why, or not waiting at all. The
// questions it does not name stay open.
func TestABatchAnswersOnlyTheQuestionsItNames(t *testing.T) {
	p, run, writes, colour := threeWrites(t)
	ctx := t.Context()
	a, b, c := writes[0], writes[1], writes[2]
	approve := platform.QuestionAnswer{Action: platform.ActApprove}

	got, err := p.AnswerQuestions(ctx, olu, run.ID, []string{a, b}, approve)
	if err != nil {
		t.Fatal(err)
	}
	if want := a + "=answered " + b + "=answered"; statuses(got) != want {
		t.Fatalf("the batch = %s, want %s", statuses(got), want)
	}
	for _, x := range got {
		if o := recordedIn(*x.Message, x.Question); o == nil || o.Action != platform.ActApprove || o.By != "olu" {
			t.Fatalf("%s was recorded as %+v", x.Question, o)
		}
	}
	// The write it did not name, and the question, still wait.
	if still, _ := p.Runs.Get(tenant, run.ID); still.Status != runs.Parked {
		t.Fatalf("the run is %s with two questions open", still.Status)
	}
	for _, id := range []string{c, colour} {
		if _, open := mustRun(t, p, run.ID).WaitsOn(id); !open {
			t.Fatalf("question %s was answered though the batch did not name it", id)
		}
	}

	// Pressed again: nothing new is recorded, and each says what stands.
	again, err := p.AnswerQuestions(ctx, pat, run.ID, []string{a, b}, platform.QuestionAnswer{Action: platform.ActDeny})
	if err != nil {
		t.Fatal(err)
	}
	if want := a + "=settled " + b + "=settled"; statuses(again) != want {
		t.Fatalf("the second batch = %s, want %s", statuses(again), want)
	}
	for _, x := range again {
		if o := recordedIn(*x.Message, x.Question); o == nil || o.Action != platform.ActApprove || o.By != "olu" {
			t.Fatalf("a second answer changed %s to %+v", x.Question, o)
		}
	}

	// The person who asked for the work may not approve its calls, a viewer
	// may not answer at all, a choice is not approved, and a question that
	// is not waiting is said to be missing. Nothing of it changes anything.
	for _, tc := range []struct {
		who  auth.Principal
		ids  []string
		want string
		why  string
	}{
		{admin, []string{c}, c + "=refused", "someone else must approve"},
		{vic, []string{c}, c + "=refused", "answering needs"},
		{grace, []string{colour}, colour + "=refused", ""},
		{olu, []string{"q-404"}, "q-404=not_found", ""},
	} {
		got, err := p.AnswerQuestions(ctx, tc.who, run.ID, tc.ids, approve)
		if err != nil {
			t.Fatalf("%s: %v", tc.who.Subject, err)
		}
		if statuses(got) != tc.want {
			t.Fatalf("%s: the batch = %s, want %s", tc.who.Subject, statuses(got), tc.want)
		}
		if got[0].Reason == "" || !strings.Contains(got[0].Reason, tc.why) || strings.Contains(got[0].Reason, "platform:") {
			t.Fatalf("%s: the reason = %q, want plain words with %q", tc.who.Subject, got[0].Reason, tc.why)
		}
	}
	if _, open := mustRun(t, p, run.ID).WaitsOn(c); !open {
		t.Fatal("a refused answer was recorded")
	}

	// A mix: what can be answered is, and the rest is said.
	mixed, err := p.AnswerQuestions(ctx, olu, run.ID, []string{c, a, "q-404", c}, approve)
	if err != nil {
		t.Fatal(err)
	}
	if want := c + "=answered " + a + "=settled q-404=not_found"; statuses(mixed) != want {
		t.Fatalf("the mixed batch = %s, want %s", statuses(mixed), want)
	}
}

// A batch is bounded and needs an approve or a deny; another workspace's run
// does not exist for it.
func TestABatchIsBoundedAndConfined(t *testing.T) {
	p, run, writes, _ := threeWrites(t)
	ctx := t.Context()
	approve := platform.QuestionAnswer{Action: platform.ActApprove}
	tooMany := make([]string, platform.MaxBatchAnswers+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("q-%d", i)
	}
	for name, tc := range map[string]struct {
		ids []string
		a   platform.QuestionAnswer
	}{
		"none":     {nil, approve},
		"too many": {tooMany, approve},
		"a choice": {writes, platform.QuestionAnswer{Action: platform.ActChoose, Choice: "red"}},
		"a note":   {writes, platform.QuestionAnswer{Action: platform.ActDeny, Note: "no"}},
		"an empty": {[]string{""}, approve},
	} {
		if _, err := p.AnswerQuestions(ctx, olu, run.ID, tc.ids, tc.a); !errors.Is(err, platform.ErrAction) {
			t.Errorf("%s: err = %v, want ErrAction", name, err)
		}
	}
	if _, err := p.AnswerQuestions(ctx, stranger, run.ID, writes, approve); !errors.Is(err, runs.ErrNotFound) {
		t.Fatalf("another workspace's run: err = %v, want not found", err)
	}
	if _, open := mustRun(t, p, run.ID).WaitsOn(writes[0]); !open {
		t.Fatal("a refused batch answered a question")
	}
}

// A batch and a single answer racing for one question record one answer,
// and the batch says it answered only when its answer is the one recorded.
func TestABatchAndASingleAnswerRecordOneAnswer(t *testing.T) {
	p, run, writes, _ := threeWrites(t)
	ctx := t.Context()
	var (
		wg     sync.WaitGroup
		batch  []platform.BatchAnswer
		bErr   error
		single inbox.Message
		sErr   error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		batch, bErr = p.AnswerQuestions(ctx, olu, run.ID, writes[:1], platform.QuestionAnswer{Action: platform.ActApprove})
	}()
	go func() {
		defer wg.Done()
		single, sErr = p.AnswerQuestion(ctx, pat, run.ID, writes[0], platform.QuestionAnswer{Action: platform.ActDeny})
	}()
	wg.Wait()
	if bErr != nil || sErr != nil {
		t.Fatalf("batch %v, single %v", bErr, sErr)
	}
	o := recordedIn(single, writes[0])
	if o == nil {
		t.Fatal("the single answer's message records nothing")
	}
	switch batch[0].Status {
	case platform.BatchAnswered:
		if o.Action != platform.ActApprove || o.By != "olu" {
			t.Fatalf("the batch says it answered, but %+v was recorded", o)
		}
	case platform.BatchSettled:
		if o.Action != platform.ActDeny || o.By != "pat" {
			t.Fatalf("the batch says it was settled before, but %+v was recorded", o)
		}
	default:
		t.Fatalf("the batch = %s", statuses(batch))
	}
}

func mustRun(t *testing.T, p *platform.Platform, id string) runs.Run {
	t.Helper()
	r, err := p.Runs.Get(tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// recordedIn is the outcome a message records for a question, or nil.
func recordedIn(m inbox.Message, question string) *inbox.Outcome {
	for _, part := range m.Parts {
		if part.Question != nil && part.Question.ID == question {
			return part.Outcome
		}
	}
	return nil
}

// An answer the runtime recorded is reported as recorded even when its
// message cannot be read back afterwards, in a batch and on its own.
func TestARecordedAnswerIsReportedWhenItsMessageCannotBeRead(t *testing.T) {
	p, run, writes, _ := threeWrites(t)
	ctx := t.Context()
	p.BreakAnswerViews()
	got, err := p.AnswerQuestions(ctx, olu, run.ID, writes[:1], platform.QuestionAnswer{Action: platform.ActApprove})
	if err != nil {
		t.Fatal(err)
	}
	if statuses(got) != writes[0]+"=answered" || got[0].Message == nil {
		t.Fatalf("the batch = %s", statuses(got))
	}
	if o := recordedIn(*got[0].Message, writes[0]); o == nil || o.Action != platform.ActApprove || o.By != "olu" {
		t.Fatalf("the batch reports %+v", o)
	}
	one, err := p.AnswerQuestion(ctx, olu, run.ID, writes[1], platform.QuestionAnswer{Action: platform.ActDeny})
	if err != nil {
		t.Fatalf("a recorded single answer failed: %v", err)
	}
	if o := recordedIn(one, writes[1]); o == nil || o.Action != platform.ActDeny || o.By != "olu" {
		t.Fatalf("the single answer reports %+v", o)
	}
}
