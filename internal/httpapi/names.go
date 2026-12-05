package httpapi

import (
	"encoding/json"
	"strings"

	"github.com/urmzd/saige/orchestration/event"

	"github.com/urmzd/humagen/internal/platform"
)

// How a run's events call the people in them.
//
// The runtime records who answered a question as the platform authenticated
// them, by subject, and an event keeps it so: it is the record. A console
// shows a name, and never a subject that holds an address, so an event a
// route hands out carries what the answerer is called beside the subject
// (answer.by_name on run.resumed.v1). The journal is not changed.

// shownEvent is an event as it is handed out: a resumed run's answer with
// what whoever answered is called. Any other event, and one whose body does
// not read as the runtime writes it, is handed out as it is.
func shownEvent(names platform.Names, e platform.APIEvent) platform.APIEvent {
	if e.Type == event.TypeFeedback {
		var feedback event.Feedback
		if json.Unmarshal(e.Data, &feedback) == nil {
			// This actor is authenticated by the native evidence writer, not a
			// person lookup. Preserve its system attribution in API projections.
			if feedback.Actor.Bot && strings.HasPrefix(feedback.Actor.ID, "system:github:commit:") {
				return e
			}
			who := feedback.Actor.User
			if who == "" {
				who = feedback.Actor.ID
			}
			feedback.Actor = event.Actor{ID: names.Key(who), Display: names.Of(who)}
			e.Data, _ = json.Marshal(feedback)
		}
		return e
	}
	if e.Type != event.TypeResumed || len(e.Data) == 0 {
		return e
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(e.Data, &body); err != nil || (len(body["answer"]) == 0 && len(body["answers"]) == 0) {
		return e
	}
	// named is an answer with the name of whoever gave it beside their
	// subject, or the answer as it was when it names nobody.
	named := func(raw json.RawMessage) json.RawMessage {
		var answer map[string]json.RawMessage
		if err := json.Unmarshal(raw, &answer); err != nil || answer == nil {
			return raw
		}
		var by string
		if err := json.Unmarshal(answer["by"], &by); err != nil || by == "" {
			return raw
		}
		name, err := json.Marshal(names.Of(by))
		if err != nil {
			return raw
		}
		answer["by_name"] = name
		out, err := json.Marshal(answer)
		if err != nil {
			return raw
		}
		return out
	}
	if len(body["answer"]) > 0 {
		body["answer"] = named(body["answer"])
	}
	// A run parked on several questions resumes with every answer.
	var all []json.RawMessage
	if len(body["answers"]) > 0 && json.Unmarshal(body["answers"], &all) == nil {
		for i := range all {
			all[i] = named(all[i])
		}
		if raw, err := json.Marshal(all); err == nil {
			body["answers"] = raw
		}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return e
	}
	e.Data = data
	return e
}

// shownEvents is a run's events as they are handed out (shownEvent).
func shownEvents(names platform.Names, events []platform.APIEvent) []platform.APIEvent {
	out := make([]platform.APIEvent, len(events))
	for i, e := range events {
		out[i] = shownEvent(names, e)
	}
	return out
}
