package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
)

// A person compacts a session over the API. Everyone who has it open is
// sent the session with the mark on the answer that did it, as it happens
// and not when the answer ends; one who may only read it cannot ask.
func TestCompactingASessionMarksItForWhoeverHasItOpen(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "ana", "Ana", "humagen-admins")
	ben := f.person(t, "acme", "ben", "Ben", "humagen-viewers")
	if res, out := f.do(t, nil, "POST", "/api/v1/agents", ana, helperSpec); res.StatusCode != 201 {
		t.Fatalf("agent: %d %v", res.StatusCode, out)
	}
	long := strings.Repeat("plan the next step of the launch ", 200)
	res, out := f.do(t, nil, "POST", "/api/v1/sessions", ana, fmt.Sprintf(`{"agent":"helper","project":"~","text":%q}`, long))
	if res.StatusCode != 201 {
		t.Fatalf("start: %d %v", res.StatusCode, out)
	}
	id := out["id"].(string)
	path := "/api/v1/sessions/" + id
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			rr, err := f.p.Runs.Conversation("acme", id)
			if err != nil {
				t.Fatal(err)
			}
			working := 0
			for _, r := range rr {
				if r.Status != runs.Completed {
					working++
				}
			}
			if working == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d of %d runs never completed", working, len(rr))
			}
		}
	}
	// say posts a message and returns the run that answers it.
	say := func(text string) string {
		t.Helper()
		v, err := f.p.PostSession(t.Context(), auth.Principal{Tenant: "acme", Subject: "ana", Kind: auth.User, Roles: []auth.Role{auth.Admin}}, id, platform.MessageInput{Text: text})
		if err != nil || v.Posted == nil || len(v.Posted.Runs) != 1 {
			t.Fatalf("message: %+v %v", v.Posted, err)
		}
		return v.Posted.Runs[0].ID
	}
	idle()
	if res, out := f.do(t, nil, "POST", path+"/compact", ana, ""); res.StatusCode != 409 || !strings.Contains(fmt.Sprint(out["detail"]), "nothing in this session") {
		t.Fatalf("a short session: %d %v", res.StatusCode, out)
	}
	for range 3 {
		say(long)
		idle()
	}
	if res, _ := f.do(t, nil, "POST", path+"/compact", ben, ""); res.StatusCode != 403 {
		t.Fatalf("a viewer asked: %d", res.StatusCode)
	}
	if res, out := f.do(t, nil, "POST", path+"/compact", ana, ""); res.StatusCode != 200 || out["status"] != "next" || out["by"] != "Ana" {
		t.Fatalf("asked: %d %v", res.StatusCode, out)
	}
	if _, out := f.do(t, nil, "GET", path+"/usage", ana, ""); out["compaction"].(map[string]any)["status"] != "next" {
		t.Fatalf("the session's usage says %v", out["compaction"])
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+path+"/stream", nil)
	req.Header.Set("Authorization", "Bearer "+ana)
	stream, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Body.Close() }()
	answering := say("what is left?")
	scan := bufio.NewScanner(stream.Body)
	scan.Buffer(make([]byte, 4096), 4<<20)
	kind := ""
	for scan.Scan() {
		if v, ok := strings.CutPrefix(scan.Text(), "event: "); ok {
			kind = v
			continue
		}
		data, ok := strings.CutPrefix(scan.Text(), "data: ")
		if !ok {
			continue
		}
		if kind == "run" {
			var e platform.APIEvent
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				t.Fatal(err)
			}
			if e.Type == event.TypeCompleted && e.Run == answering {
				t.Fatal("the answer ended before the session was sent with its mark")
			}
			continue
		}
		var v platform.SessionView
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			t.Fatal(err)
		}
		for _, m := range v.Messages {
			if m.Run == nil || m.Run.ID != answering || len(m.Run.Compactions) == 0 {
				continue
			}
			if c := m.Run.Compactions; len(c) != 1 || c[0].Trigger != "requested" || c[0].By != "Ana" {
				t.Fatalf("the answer is marked %+v", c)
			}
			return
		}
	}
	t.Fatalf("the stream ended with no mark: %v", scan.Err())
}
