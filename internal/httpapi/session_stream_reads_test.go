package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/readaudit"
	"github.com/urmzd/humagen/pkg/runs"
)

// A session's stream hears every run of the workspace and shows its own
// session's and those of the sessions under it. An administrator who follows
// it by exception is recorded as reading those, and no other session.
func TestASessionStreamRecordsOnlyTheSessionsItShows(t *testing.T) {
	f := newFixture(t)
	olu := auth.Principal{Subject: "olu", Tenant: "acme", Kind: auth.User, Name: "Olu", Roles: []auth.Role{auth.Admin}}
	ana := f.person(t, "acme", "ana", "Ana", "humagen-admins")
	if _, err := f.p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "helper", Model: "offline", Provider: "offline", SystemPrompt: "Help."}, "olu"); err != nil {
		t.Fatal(err)
	}
	// answered waits until a session's runs are done, and names the last.
	answered := func(id string, want int) string {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			sum, err := f.p.Runs.ConversationSummary("acme", id)
			if err == nil && sum.Turns >= want && sum.Active == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("session %s has %d of %d runs, %d active: %v", id, sum.Turns, want, sum.Active, err)
			}
		}
		turns, err := f.p.Runs.Conversation("acme", id)
		if err != nil || len(turns) != want {
			t.Fatalf("session %s has %d runs, want %d: %v", id, len(turns), want, err)
		}
		return slices.MaxFunc(turns, func(a, b runs.Run) int { return a.CreatedAt.Compare(b.CreatedAt) }).ID
	}
	start := func(text, parent string) string {
		t.Helper()
		v, err := f.p.StartSession(t.Context(), olu, platform.SessionInput{Agent: "helper", Text: text, Parent: parent, Fresh: parent != ""})
		if err != nil {
			t.Fatal(err)
		}
		answered(v.ID, 1)
		return v.ID
	}
	followed := start("The one Ana follows", "")
	under := start("Under the one Ana follows", followed)
	earlier, live := start("Answered before", ""), start("Answered meanwhile", "")

	kept := func() []string {
		t.Helper()
		all, err := f.p.ReadAudit.List("acme", time.Now().Add(-time.Hour), time.Now().Add(time.Minute), readaudit.MaxRows)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range all {
			out = append(out, r.Thread)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	if got := kept(); len(got) != 0 {
		t.Fatalf("read records of %v before anyone read", got)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+"/api/sessions/"+followed+"/stream", nil)
	req.Header.Set("Authorization", "Bearer "+ana)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", res.StatusCode)
	}

	// The stream takes the runs in order: once it shows the last one, it has
	// decided about those of the other sessions.
	for _, id := range []string{live, followed} {
		if _, err := f.p.PostSession(t.Context(), olu, id, platform.MessageInput{Text: "And one more"}); err != nil {
			t.Fatal(err)
		}
		answered(id, 2)
	}
	last := answered(followed, 2)
	shown := map[string]bool{}
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(make([]byte, 4096), 2<<20)
	kind := ""
	for done := false; !done; {
		if !scan.Scan() {
			t.Fatalf("the stream ended before it showed run %s: %v", last, scan.Err())
		}
		if k, ok := strings.CutPrefix(scan.Text(), "event: "); ok {
			kind = k
		}
		if data, ok := strings.CutPrefix(scan.Text(), "data: "); ok && kind == "run" {
			var e platform.APIEvent
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				t.Fatal(err)
			}
			shown[e.Session] = true
			done = e.Run == last && e.Type == event.TypeCompleted
		}
	}
	if shown[earlier] || shown[live] {
		t.Fatalf("the stream showed another session's runs: %v", shown)
	}
	want := []string{followed, under}
	slices.Sort(want)
	if got := kept(); !slices.Equal(got, want) {
		t.Fatalf("read records of %v, want the session followed and the one under it, %v; the others were %s and %s", got, want, earlier, live)
	}
}
