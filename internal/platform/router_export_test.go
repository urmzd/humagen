package platform

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/turn/native"
)

// RouterStub is a model a workspace's router can run on, as a provider the
// deployment declares: it answers the join question with Joins and the
// follow-up question with Outcome, reports 50 prompt and 10 completion
// tokens a call, and counts the calls and the specs it was built with.
type RouterStub struct {
	// Joins decides the join question for an agent and the message.
	Joins func(agent, message string) bool
	// Outcome answers the follow-up question: queue, replace or stop.
	Outcome string

	mu    sync.Mutex
	calls int
	specs []native.Spec
}

// Func is the stub as a deployment's provider.
func (s *RouterStub) Func() native.ProviderFunc {
	return func(spec native.Spec) (saigetypes.Provider, error) {
		s.mu.Lock()
		s.specs = append(s.specs, spec)
		s.mu.Unlock()
		return s, nil
	}
}

// Calls is how many questions the stub was asked.
func (s *RouterStub) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Specs are the specs the stub was built with.
func (s *RouterStub) Specs() []native.Spec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]native.Spec(nil), s.specs...)
}

func (s *RouterStub) Stream(_ context.Context, req saigetypes.Request) (<-chan saigetypes.Delta, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	messages := req.Messages.All()
	system, user := saigetypes.TextOf(messages[0]), saigetypes.TextOf(messages[1])
	var answer any
	if strings.Contains(system, "while an agent was still working") {
		answer = map[string]string{"outcome": s.Outcome, "reason": "The person changed the request."}
	} else {
		agent, _, _ := strings.Cut(strings.TrimPrefix(user, "Agent: "), "\n")
		_, message, _ := strings.Cut(user, "<message>\n")
		message, _, _ = strings.Cut(message, "\n</message>")
		answer = map[string]any{"join": s.Joins != nil && s.Joins(agent, message), "reason": "It fits what " + agent + " is for."}
	}
	b, _ := json.Marshal(answer)
	ch := make(chan saigetypes.Delta, 2)
	ch <- saigetypes.PartDelta{Text: string(b)}
	ch <- saigetypes.UsageDelta{PromptTokens: 50, CompletionTokens: 10}
	close(ch)
	return ch, nil
}
