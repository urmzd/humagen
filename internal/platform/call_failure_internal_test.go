package platform

import (
	"slices"
	"strconv"
	"testing"

	"github.com/urmzd/saige/orchestration/event"
)

// failedCalls keeps the agent calls that failed since a call last succeeded,
// and says when another tool failed among them.
func TestFailedCallsKeepsTheAgentCallsSinceTheLastSuccess(t *testing.T) {
	failedAgent := func(id string) event.Body { return event.ToolDone{ID: id, Name: ToolAgent, Error: "helper failed"} }
	for _, c := range []struct {
		name   string
		events []event.Body
		want   []string
		only   bool
	}{
		{name: "nothing failed"},
		{name: "agent calls failed", events: []event.Body{failedAgent("a"), failedAgent("b")}, want: []string{"a", "b"}, only: true},
		{name: "a success starts again", events: []event.Body{
			event.ToolDone{ID: "r", Name: ToolFileRead, Error: "no such file"}, event.ToolDone{ID: "ok", Name: ToolFileRead, Result: "text"}, failedAgent("a"),
		}, want: []string{"a"}, only: true},
		{name: "another tool failed among them", events: []event.Body{failedAgent("a"), event.ToolDone{ID: "r", Name: ToolFileRead, Error: "no such file"}}, want: []string{"a"}},
		{name: "only another tool failed", events: []event.Body{event.ToolDone{ID: "r", Name: ToolFileRead, Error: "no such file"}}},
		{name: "a call inside another call is not counted", events: []event.Body{
			failedAgent("a"), event.ToolDone{ID: "n", Name: ToolFileRead, Error: "no such file", Parent: []string{"a"}}, &event.ToolDone{ID: "b", Name: ToolAgent, Error: "helper failed"},
		}, want: []string{"a", "b"}, only: true},
		{name: "other events are not counted", events: []event.Body{failedAgent("a"), event.Text{Text: "hello"}}, want: []string{"a"}, only: true},
	} {
		var f failedCalls
		for _, e := range c.events {
			f.observe(e)
		}
		if got, only := f.onlyAgentCalls(); !slices.Equal(got, c.want) || only != c.only {
			t.Errorf("%s: onlyAgentCalls = %q, %v, want %q, %v", c.name, got, only, c.want, c.only)
		}
	}
	// More failed agent calls than are kept is not an answer for all of them.
	var f failedCalls
	for i := range maxFailedCalls + 1 {
		f.observe(failedAgent(strconv.Itoa(i)))
	}
	if got, only := f.onlyAgentCalls(); only || len(got) != maxFailedCalls {
		t.Errorf("past the bound: %d kept, only = %v", len(got), only)
	}
}
