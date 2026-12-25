package threads

import (
	"fmt"
	"slices"
	"strings"
)

// Bounds on what a session's own agent is sent of messages that asked it
// nothing: the newest, within both.
const (
	maxUnheardSent  = 30
	maxUnheardChars = 6000
	maxUnheardEach  = 1000
)

// Unheard is what people said on a branch, before the message it ends with,
// since the last one agent work answered there: messages kept in the
// conversation that asked nobody, such as people talking to each other in a
// Slack thread before one of them mentions the app. path is the message's
// path (Store.Path); answered reports a message the agent being asked
// answered, and taken one that started, or waits to start, any agent's work.
func Unheard(path []Message, answered, taken func(id string) bool) []Message {
	if len(path) == 0 {
		return nil
	}
	path = path[:len(path)-1]
	for i := len(path) - 1; i >= 0; i-- {
		if answered(path[i].ID) {
			path = path[i+1:]
			break
		}
	}
	return slices.DeleteFunc(slices.Clone(path), func(m Message) bool {
		return m.Text == "" || m.DeletedAt != nil || m.Command != nil || m.Handoff != nil || m.WhoAnswers != nil || m.Answers != nil || m.Followup != nil || taken(m.ID)
	})
}

// WithUnheard is a message's words with the messages Unheard found ahead of them,
// oldest first, each with who wrote it. The words are quoted, so no line of
// them reads as a turn of their own.
func WithUnheard(said []Message, names Names, text string) string {
	s := &speakers{names: names, numbers: map[string]int{}}
	var lines []string
	used := 0
	for _, m := range slices.Backward(said) {
		line := fmt.Sprintf("%s: %s\n", s.asker(Asker{Person: m.By, Name: m.Name}), quoted(clipText(m.Text, maxUnheardEach)))
		if len(lines) == maxUnheardSent || used+len(line) > maxUnheardChars {
			break
		}
		used += len(line)
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return text
	}
	slices.Reverse(lines)
	return unheardOpen + "\n" + strings.Join(lines, "") + unheardClose + "\n\n" + text
}

// What the agent is told about the messages ahead of the words it answers.
const (
	unheardOpen = "What people said to each other in this conversation since you last answered, oldest first, one a line: " +
		"who wrote it, and what they said, quoted as a JSON string. " +
		"None of it was asked of you: it is background to the message you are answering."
	unheardClose = "End of what they said. The message you are answering follows."
)
