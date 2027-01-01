package httpapi

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The native apps (apps/apple, apps/android) read the API with types of their
// own, tested against answers a server once gave. This holds those answers to
// the contract as it stands, so a change to it cannot pass the apps by. Record
// them again with scripts/native/record.mjs.
func TestNativeFixturesMatchTheSpec(t *testing.T) {
	s := loadSpec(t)
	read := func(name string) []byte {
		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "native", name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	check := func(name, schema string, raw []byte) {
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := s.component(t, schema).Validate(v); err != nil {
			t.Errorf("%s is no %s: %v", name, schema, err)
		}
	}
	each := func(name, list, schema string) {
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(read(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		items := sliceOf(obj(v)[list])
		if len(items) == 0 {
			t.Errorf("%s holds no %s", name, list)
		}
		for _, item := range items {
			if err := s.component(t, schema).Validate(item); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	check("me.json", "Me", read("me.json"))
	check("sessions.json", "AgentSessionPage", read("sessions.json"))
	for _, name := range []string{"session-done.json", "session-failed.json", "session-waiting.json"} {
		check(name, "AgentSession", read(name))
	}
	each("alerts.json", "alerts", "Alert")
	each("notifications.json", "notifications", "NativeNotification")
	each("agents.json", "agents", "Revision")
	kinds := map[string]string{"session": "AgentSession", "run": "RunEvent"}
	for _, event := range strings.Split(strings.TrimSpace(string(read("stream.txt"))), "\n\n") {
		var kind, data string
		for line := range strings.Lines(event) {
			line = strings.TrimSuffix(line, "\n")
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				kind = v
			}
			if v, ok := strings.CutPrefix(line, "data: "); ok {
				data = v
			}
		}
		if kinds[kind] == "" {
			t.Fatalf("stream.txt has an event %q", kind)
		}
		check("stream.txt", kinds[kind], []byte(data))
	}
}
