package platform

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/runs"
	durable "github.com/urmzd/saige/durable/run"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/journal"
	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/turn/native"
)

func TestJournalStatusProjectsOnlyCanonicalLifecycleSlots(t *testing.T) {
	p, _ := ledgerEnded(t, "r1", nil)
	deliver := journalStatusFixture(t, p)
	open := uint64(runtime.DefaultStride + 1)
	close := uint64(2 * runtime.DefaultStride)
	deliver(open+1, event.Started{Attempt: 1})
	if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status == runs.Running {
		t.Fatalf("the dual-written start was applied: %+v, %v", r, err)
	}
	deliver(open, event.Started{Attempt: 1})
	want := []event.Question{{ID: "q1"}, {ID: "q2"}}
	deliver(close-1, event.Parked{Attempt: 1, Reason: "needs input", Questions: want})
	if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status != runs.Running {
		t.Fatalf("the canonical start or dual-written park was misapplied: %+v, %v", r, err)
	}
	deliver(close, event.Parked{Attempt: 1, Reason: "needs input", Questions: want})
	if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status != runs.Parked || len(r.Waits()) != 2 || r.Waits()[1].ID != "q2" {
		t.Fatalf("the canonical park lost its batch of questions: %+v, %v", r, err)
	}
	deliver(close+1, event.Resumed{Attempt: 2, Answers: []event.Answer{{QuestionID: "q1"}, {QuestionID: "q2"}}})
	if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status != runs.Running || len(r.Waits()) != 0 {
		t.Fatalf("the canonical resume did not clear the park: %+v, %v", r, err)
	}
}

func TestJournalTerminalUsesRecordedResultAndPreservesOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stop   *native.Stop
		signal event.Body
		want   runs.Status
	}{
		{"completed", nil, event.Completed{Attempt: 1, Forced: true}, runs.Completed},
		{"stopped", &native.Stop{By: "operator"}, event.Stopped{Attempt: 1, By: "operator"}, runs.Stopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spend := event.Usage{ModelCalls: 1, Cost: &event.Cost{Micros: 34, Currency: "USD"}}
			used := &event.RunUsage{Own: spend, Total: spend}
			p, ledger := ledgerEnded(t, "r1", used)
			rec := ledger.ended["r1"]
			recorded := rec
			raw, err := json.Marshal(runtime.Output{Text: "Durable answer", Usage: used, Forced: tc.stop == nil, Stopped: tc.stop})
			if err != nil {
				t.Fatal(err)
			}
			recorded.Output = raw
			rec.Status = durable.StatusPending
			ledger.ended["r1"] = rec
			journalStatusFixture(t, p)(2*runtime.DefaultStride, tc.signal)
			if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status.Terminal() {
				t.Fatalf("typed status prematurely ended a run: %+v, %v", r, err)
			}
			invalid := recorded
			invalid.Output = json.RawMessage(`null`)
			ledger.ended["r1"] = invalid
			p.reconcile(t.Context())
			if r, err := p.Runs.Get("t", "r1"); err != nil || r.Status.Terminal() {
				t.Fatalf("unreadable output prematurely ended a run: %+v, %v", r, err)
			}
			ledger.ended["r1"] = recorded
			p.reconcile(t.Context())
			result, err := p.Runs.Get("t", "r1")
			if err != nil || result.Status != tc.want || result.Answer != "Durable answer" ||
				result.Usage == nil || result.Usage.Total.Cost == nil || result.Usage.Total.Cost.Micros != 34 ||
				result.Forced != (tc.stop == nil) || (tc.stop != nil && result.Cause != "Stopped by operator") {
				t.Fatalf("settled run lost the durable outcome: %+v, %v", result, err)
			}
		})
	}
}

func journalStatusFixture(t *testing.T, p *Platform) func(uint64, event.Body) {
	t.Helper()
	return func(seq uint64, body event.Body) {
		t.Helper()
		message, ok, err := journal.Record(body)
		if err != nil || !ok {
			t.Fatalf("typed status: %+v, %v", message, err)
		}
		record, err := journal.EncodeMessage(message, nil)
		if err != nil {
			t.Fatal(err)
		}
		p.observe(t.Context(), event.Envelope{Tenant: "t", Run: "r1", Seq: seq, Time: time.Now(), Type: record.Type(), Data: record})
	}
}
