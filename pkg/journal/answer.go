package journal

import (
	"fmt"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	sdkjournal "github.com/urmzd/humagen-sdk/orchestration/journal"
)

// RunAnswer reads one run's own assistant text, including a turn still
// streaming. A run can resume after a deployment changes its journal format,
// so each attempt chooses its representation independently.
func (j *Journal) RunAnswer(tenant, run string) (string, error) {
	events, err := j.Events(tenant, []string{run})
	if err != nil {
		return "", err
	}
	var answer strings.Builder
	start := 0
	for end := 1; end < len(events); end++ {
		if startsAnswerAttempt(events[end]) {
			if err := appendAttemptAnswer(&answer, events[start:end]); err != nil {
				return "", err
			}
			start = end
		}
	}
	if err := appendAttemptAnswer(&answer, events[start:]); err != nil {
		return "", err
	}
	return answer.String(), nil
}

func startsAnswerAttempt(e event.Envelope) bool {
	switch e.Type {
	case event.TypeStarted, event.TypeResumed:
		return true
	case event.TypeMessage:
		if m, ok := e.Data.(event.Message); ok && len(m.Parent) == 0 {
			phase, _ := m.Status()
			return phase == "started" || phase == "resumed"
		}
	}
	return false
}

func appendAttemptAnswer(answer *strings.Builder, events []event.Envelope) error {
	var legacy, recorded, live strings.Builder
	for _, e := range events {
		switch b := e.Data.(type) {
		case event.Text:
			if len(b.Parent) == 0 {
				legacy.WriteString(b.Text)
			}
		case event.Message:
			if len(b.Parent) != 0 || b.Internal() || b.Role != string(sdktypes.RoleAssistant) {
				continue
			}
			// The complete assistant message replaces its streamed fragments.
			live.Reset()
			m, err := sdkjournal.DecodeMessage(b)
			if err != nil {
				return fmt.Errorf("journal: answer for %q at sequence %d: %w", e.Run, e.Seq, err)
			}
			recorded.WriteString(sdktypes.TextOf(m))
		case event.MessageDelta:
			if len(b.Parent) != 0 || b.Kind != "part.delta" {
				continue
			}
			d, _, err := sdkjournal.DecodeDelta(b)
			if err != nil {
				return fmt.Errorf("journal: answer for %q at sequence %d: %w", e.Run, e.Seq, err)
			}
			if fragment, ok := d.(sdktypes.PartDelta); ok {
				live.WriteString(fragment.Text)
			}
		}
	}
	recorded.WriteString(live.String())
	// A dual-write attempt may have only internal records in the journal, or
	// the typed reader may trail the legacy reader by a few text fragments.
	// Keep the longer legacy prefix until the typed answer catches up.
	if strings.HasPrefix(legacy.String(), recorded.String()) {
		answer.WriteString(legacy.String())
	} else {
		answer.WriteString(recorded.String())
	}
	return nil
}
