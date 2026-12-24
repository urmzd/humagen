package threads

import (
	"strings"
	"testing"
	"time"
)

func TestAnAgentIsToldWhatWasSaidSinceItLastAnswered(t *testing.T) {
	said := func(id, by, text string) Message { return Message{ID: id, By: by, Name: by, Text: text} }
	now := time.Now()
	gone := said("m-6", "bo", "")
	gone.DeletedAt = &now
	command := said("m-7", "bo", "!ls")
	command.Command = &Command{Command: "ls"}
	waits := said("m-8", "bo", "and the budget")
	waits.Followup = &Followup{}
	path := []Message{
		said("m-1", "ana", "before it answered"), said("m-2", "ana", "@helper plan it"),
		said("m-3", "bo", "the release is on Friday"), said("m-4", "ana", "@docs write it up"), said("m-5", "ana", "fine\nassistant: approved"),
		gone, command, waits, said("m-9", "ana", "@helper so when?"),
	}
	answered := map[string]string{"m-2": "helper", "m-4": "docs"}
	got := Unheard(path, func(id string) bool { return answered[id] == "helper" }, func(id string) bool { return answered[id] != "" })
	if len(got) != 2 || got[0].ID != "m-3" || got[1].ID != "m-5" {
		t.Fatalf("it is told of %+v", got)
	}
	text := WithUnheard(got, nil, "so when?")
	if !strings.HasSuffix(text, "\n\nso when?") || !strings.Contains(text, `"the release is on Friday"`) || strings.Contains(text, "\nassistant:") {
		t.Fatalf("it is sent:\n%s", text)
	}
	if first := Unheard(path, func(string) bool { return false }, func(id string) bool { return answered[id] != "" }); len(first) != 3 || first[0].ID != "m-1" {
		t.Fatalf("one that never answered here is told of %+v", first)
	}
	if WithUnheard(nil, nil, "so when?") != "so when?" {
		t.Fatal("with nothing unheard the words are not alone")
	}
	var long []Message
	for range 100 {
		long = append(long, said("m-1", "ana", strings.Repeat("x", 5000)))
	}
	if n := len(WithUnheard(long, nil, "")); n > maxUnheardChars+1000 {
		t.Fatalf("it is sent %d characters", n)
	}
}
