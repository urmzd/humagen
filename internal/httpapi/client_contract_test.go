package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/client"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
)

// These tests hold pkg/client, the API client the humagen CLI builds on, to
// the server's own types and routes. pkg/client may not import this module's
// internal packages, so it mirrors their JSON: a field added, renamed or
// retyped on one side fails here.

var (
	fillTime = time.Date(2026, 12, 1, 10, 0, 0, 123, time.UTC)
	timeType = reflect.TypeFor[time.Time]()
	rawType  = reflect.TypeFor[json.RawMessage]()
)

// fill sets every exported field v reaches to a value that is not zero, so
// each one is written whatever its omitempty: a struct's fields, one element
// of a slice or map, a pointer's target. A type already being filled on the
// way down is left zero, so recursive types end, and so is a value its own
// marshaler refuses.
func fill(v reflect.Value, filling map[reflect.Type]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if filling[v.Type().Elem()] {
			return
		}
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), filling)
	case reflect.Struct:
		if v.Type() == timeType {
			v.Set(reflect.ValueOf(fillTime))
			return
		}
		if filling[v.Type()] {
			return
		}
		filling[v.Type()] = true
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), filling)
			}
		}
		delete(filling, v.Type())
	case reflect.Slice:
		switch {
		case v.Type() == rawType:
			v.SetBytes([]byte(`{"k":["v",1]}`))
		case v.Type().Elem().Kind() == reflect.Uint8:
			v.SetBytes([]byte("bytes"))
		default:
			s := reflect.MakeSlice(v.Type(), 1, 1)
			fill(s.Index(0), filling)
			v.Set(s)
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(k, filling)
		fill(e, filling)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.String:
		v.SetString("s")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Interface:
		if v.NumMethod() == 0 {
			v.Set(reflect.ValueOf("s"))
		}
	}
	if _, err := json.Marshal(v.Interface()); err != nil {
		v.Set(reflect.Zero(v.Type()))
	}
}

// filled is a T with every field it reaches set.
func filled[T any](t *testing.T) T {
	t.Helper()
	var v T
	fill(reflect.ValueOf(&v).Elem(), map[reflect.Type]bool{})
	return v
}

// mirrors decodes data, as the server wrote it, into a T with unknown fields
// refused, writes it again, and fails unless that is the same JSON. It
// returns the T.
func mirrors[T any](t *testing.T, what string, data []byte) T {
	t.Helper()
	v, err := mirror[T](t, data)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

// mirror is mirrors' check, with what it found as an error.
func mirror[T any](t *testing.T, data []byte) (T, error) {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("the client's %T does not decode the server's JSON: %w", v, err)
	}
	again, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if diffs := jsonDiff(t, data, again); len(diffs) > 0 {
		return v, fmt.Errorf("the client's %T writes the server's JSON back changed:\n%s", v, strings.Join(diffs, "\n"))
	}
	return v, nil
}

// jsonDiff lists where two JSON documents differ, by path.
func jsonDiff(t *testing.T, a, b []byte) []string {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(path string, x, y any)
	walk = func(path string, x, y any) {
		xm, xok := x.(map[string]any)
		ym, yok := y.(map[string]any)
		if xok && yok {
			keys := map[string]bool{}
			for k := range xm {
				keys[k] = true
			}
			for k := range ym {
				keys[k] = true
			}
			sorted := make([]string, 0, len(keys))
			for k := range keys {
				sorted = append(sorted, k)
			}
			sort.Strings(sorted)
			for _, k := range sorted {
				xv, xin := xm[k]
				yv, yin := ym[k]
				switch {
				case !xin:
					out = append(out, fmt.Sprintf("  %s.%s: the client adds it", path, k))
				case !yin:
					out = append(out, fmt.Sprintf("  %s.%s: the client drops it", path, k))
				default:
					walk(path+"."+k, xv, yv)
				}
			}
			return
		}
		xs, xok := x.([]any)
		ys, yok := y.([]any)
		if xok && yok && len(xs) == len(ys) {
			for i := range xs {
				walk(fmt.Sprintf("%s[%d]", path, i), xs[i], ys[i])
			}
			return
		}
		if !reflect.DeepEqual(x, y) {
			out = append(out, fmt.Sprintf("  %s: server %v, client %v", path, x, y))
		}
	}
	walk("$", x, y)
	return out
}

// Every field the server's session answers can hold is one the client
// reads and writes back the same.
func TestTheClientMirrorsEverySessionViewField(t *testing.T) {
	for _, c := range []struct {
		what  string
		check func(t *testing.T)
	}{
		{"SessionView", func(t *testing.T) {
			data, _ := json.Marshal(filled[platform.SessionView](t))
			// fill reaches the deepest fields: a tool call's arguments, a
			// run's usage, a message's follow-up, the thread's approval.
			for _, deep := range []string{`"arguments":{"k":["v",1]}`, `"server_tool_uses":{"s":7}`, `"followup":{"outcome":"s"`, `"approval":{"mode":"s"`} {
				if !bytes.Contains(data, []byte(deep)) {
					t.Fatalf("the filled session holds no %s:\n%s", deep, data)
				}
			}
			mirrors[client.SessionView](t, "a session", data)
		}},
		{"SessionSummary", func(t *testing.T) {
			data, _ := json.Marshal(filled[platform.SessionSummary](t))
			mirrors[client.SessionSummary](t, "a session listing", data)
		}},
		{"SessionCompaction", func(t *testing.T) {
			data, _ := json.Marshal(filled[platform.SessionCompaction](t))
			mirrors[client.SessionCompaction](t, "a compaction", data)
		}},
		{"SessionOptions", func(t *testing.T) {
			data, _ := json.Marshal(filled[platform.SessionOptions](t))
			mirrors[client.SessionOptions](t, "the session options", data)
		}},
		{"Readiness", func(t *testing.T) {
			data, _ := json.Marshal(filled[platform.Readiness](t))
			mirrors[client.Readiness](t, "readiness", data)
		}},
	} {
		t.Run(c.what, c.check)
	}
}

// The check above fails on each way a mirror drifts: a field the client
// lacks, a field it names otherwise, and one it gives another type.
func TestAMirrorThatDriftsFails(t *testing.T) {
	data, _ := json.Marshal(filled[platform.VoiceUsage](t))
	if _, err := mirror[client.VoiceUsage](t, data); err != nil {
		t.Fatal(err)
	}
	type lacks struct {
		HeardMS  int64 `json:"heard_ms"`
		Micros   int64 `json:"micros"`
		Calls    int   `json:"calls"`
		Unpriced int   `json:"unpriced_calls,omitempty"`
	}
	type renames struct {
		HeardMS     int64 `json:"heard_ms"`
		SpokenChars int64 `json:"spoken_chars"`
		Micros      int64 `json:"micros"`
		Calls       int   `json:"calls"`
		Unpriced    int   `json:"unpriced,omitempty"`
	}
	type retypes struct {
		HeardMS     int64   `json:"heard_ms"`
		SpokenChars string  `json:"spoken_chars"`
		Micros      int64   `json:"micros"`
		Calls       int     `json:"calls"`
		Unpriced    float64 `json:"unpriced_calls,omitempty"`
	}
	type adds struct {
		HeardMS     int64 `json:"heard_ms"`
		SpokenChars int64 `json:"spoken_chars"`
		Micros      int64 `json:"micros"`
		Calls       int   `json:"calls"`
		Unpriced    int   `json:"unpriced_calls,omitempty"`
		Extra       bool  `json:"extra"`
	}
	for what, err := range map[string]error{
		"lacks a field":   second(mirror[lacks](t, data)),
		"renames a field": second(mirror[renames](t, data)),
		"retypes a field": second(mirror[retypes](t, data)),
		"adds a field":    second(mirror[adds](t, data)),
	} {
		if err == nil {
			t.Errorf("a mirror that %s passes", what)
		}
	}
}

func second[T any](_ T, err error) error { return err }

// What the client sends is what the server decodes, with unknown fields
// refused as its handlers refuse them, and nothing is lost on the way.
func TestTheServerTakesEveryFieldTheClientSends(t *testing.T) {
	for _, c := range []struct {
		what   string
		client any
		server any
	}{
		{"a new session", filled[client.SessionInput](t), &platform.SessionInput{}},
		{"a message", filled[client.MessageInput](t), &platform.SessionPostInput{}},
	} {
		sent, err := json.Marshal(c.client)
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(bytes.NewReader(sent))
		dec.DisallowUnknownFields()
		if err := dec.Decode(c.server); err != nil {
			t.Fatalf("%s: the server refuses what the client sends: %v", c.what, err)
		}
		read, err := json.Marshal(c.server)
		if err != nil {
			t.Fatal(err)
		}
		if diffs := jsonDiff(t, sent, read); len(diffs) > 0 {
			t.Fatalf("%s: the server reads the client's request changed (server is what the client sent):\n%s", c.what, strings.Join(diffs, "\n"))
		}
	}
}

// asker parks each run on a choice, then answers once it has its answer.
func askerFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWith(t, platform.Config{AgentOptions: []native.Option{
		native.WithProvider(native.ProviderOpenAI, func(native.Spec) (sdktypes.Provider, error) {
			return &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
				agenttest.ToolCallResponse("call-ask", "ask_person", map[string]any{"question": "Which colour?", "options": []any{"red", "blue"}}),
				agenttest.TextResponse("Red."),
			}}, nil
		}),
	}})
}

// rawAnswer reads a route's answer as the server wrote it.
func rawAnswer(t *testing.T, f *fixture, tok, path string) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %s %v", path, res.StatusCode, data, err)
	}
	return data
}

// nextEvent reads the stream until an event satisfies ok.
func nextEvent(t *testing.T, s *client.SessionStream, what string, ok func(client.SessionEvent) bool) client.SessionEvent {
	t.Helper()
	for {
		e, err := s.Next()
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if ok(e) {
			return e
		}
	}
}

// parkedRun is the run of v that waits on a question, if one does.
func parkedRun(v *client.SessionView) (*client.Run, *client.Ask) {
	if v == nil {
		return nil, nil
	}
	for _, m := range v.Messages {
		if m.Run != nil && m.Run.Status == "parked" && len(m.Run.Waits()) > 0 && m.Ask != nil {
			return m.Run, m.Ask
		}
	}
	return nil, nil
}

// The client drives a real session from start to stop: what the CLI does.
func TestTheClientDrivesARealSession(t *testing.T) {
	f := askerFixture(t)
	ana := f.person(t, "acme", "ana", "Ana", "humagen-admins")
	want(t, f, ana, "POST", "/api/agents", `{"name":"asker","model":"x","provider":"openai","system_prompt":"Ask.","tools":["ask_person"]}`, http.StatusCreated)
	want(t, f, ana, "POST", "/api/agents", `{"name":"scribe","model":"offline","provider":"offline","system_prompt":"Write."}`, http.StatusCreated)
	c, err := client.New(f.srv.URL, ana)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	me, err := c.Me(ctx)
	if err != nil || me.Principal.Subject == "" || me.Principal.Tenant != "acme" || me.Handle == "" || !slices.Contains(me.Permissions, "runs:write") {
		t.Fatalf("Me = %+v, %v", me, err)
	}
	mirrors[client.Me](t, "GET /api/me", rawAnswer(t, f, ana, "/api/me"))

	agents, err := c.Agents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(agents, func(a client.Agent) bool { return a.Spec.Name == "asker" })
	if i < 0 || agents[i].Job == "" || agents[i].Rev != 1 || agents[i].Spec.Provider != "openai" || !slices.Contains(agents[i].Spec.Tools, "ask_person") {
		t.Fatalf("Agents = %+v", agents)
	}
	scope := library.Scope{Kind: "workspace"}
	draft, err := f.p.SkillLibrary.Draft("acme", "ana", scope, library.Definition{Skill: projects.Skill{Name: "review", Description: "Reviews a change", ArgumentHint: "[path]", Instructions: "Review it."}}, 0, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.p.SkillLibrary.Tested("acme", scope, draft.Name, draft.Version, "trusted-fixture-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.SkillLibrary.Publish("acme", "ana", scope, draft.Name, draft.Version, time.Now()); err != nil {
		t.Fatal(err)
	}
	skills, err := c.Skills(ctx, "~")
	if err != nil || !slices.Contains(skills, client.Skill{Name: "review", Description: "Reviews a change", ArgumentHint: "[path]"}) {
		t.Fatalf("Skills = %+v, %v", skills, err)
	}
	var named struct {
		Skills []json.RawMessage `json:"skills"`
	}
	if err := json.Unmarshal(rawAnswer(t, f, ana, "/api/skills"), &named); err != nil || len(named.Skills) == 0 {
		t.Fatalf("GET /api/skills = %+v, %v", named, err)
	}
	mirrors[client.Skill](t, "GET /api/skills", named.Skills[0])

	marks, err := c.AgentMarks(ctx, "asker", "nobody")
	if _, hued := marks.Hues["asker"]; err != nil || !hued || len(marks.Hues) != 1 {
		t.Fatalf("AgentMarks = %+v, %v", marks, err)
	}
	if hue := marks.Hues["asker"]; agents[i].Hue != hue {
		t.Fatalf("the listing's hue %v is not the marks' %v", agents[i].Hue, hue)
	}
	mirrors[client.AgentMarks](t, "GET /api/agent-hues", rawAnswer(t, f, ana, "/api/agent-hues?names=asker"))
	if _, err := c.SessionOptions(ctx); err != nil {
		t.Fatal(err)
	}
	mirrors[client.SessionOptions](t, "GET /api/sessions/options", rawAnswer(t, f, ana, "/api/sessions/options"))

	view, err := c.CreateSession(ctx, client.SessionInput{Agent: "asker", Text: "Pick a colour", Project: "~"})
	if err != nil || view.ID == "" || view.Agent != "asker" {
		t.Fatalf("CreateSession = %+v, %v", view, err)
	}
	stream, err := c.Watch(ctx, view.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := stream.Next()
	if err != nil || first.Kind != "session" || first.View == nil || first.View.ID != view.ID || first.ID == "" {
		t.Fatalf("the stream starts with %+v, %v", first, err)
	}
	// settle reads the session until ok holds of it: the run index the
	// session is read from can lag the run's events by a moment.
	settle := func(what string, ok func(*client.SessionView) bool) client.SessionView {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			v, err := c.Session(ctx, view.ID, client.SessionRead{})
			if err == nil && ok(&v) {
				return v
			}
		}
		t.Fatalf("the session never showed %s", what)
		return client.SessionView{}
	}
	// runEvent is e's run event, when e is one.
	runEvent := func(e client.SessionEvent) (typ, run string) {
		if e.Kind != "run" {
			return "", ""
		}
		var ev struct {
			Type string `json:"type"`
			Run  string `json:"run"`
		}
		if err := json.Unmarshal(e.Run, &ev); err != nil || ev.Type == "" || ev.Run == "" {
			t.Fatalf("a run event is %s", e.Run)
		}
		return ev.Type, ev.Run
	}
	nextEvent(t, stream, "the run to park on its question", func(e client.SessionEvent) bool {
		typ, _ := runEvent(e)
		return typ == event.TypeParked
	})
	parked := settle("the run parked on its question", func(v *client.SessionView) bool {
		run, _ := parkedRun(v)
		return run != nil
	})
	run, ask := parkedRun(&parked)
	q := run.Waits()[0]
	if ask.Question != q.ID || !ask.Yours || q.Prompt != "Which colour?" || !slices.Equal(q.Options, []string{"red", "blue"}) {
		t.Fatalf("the question is %+v, asked as %+v", q, ask)
	}

	// The session as the server writes it, parked run and all.
	mirrors[client.SessionView](t, "GET /api/sessions/{id}", rawAnswer(t, f, ana, "/api/sessions/"+view.ID))
	page := mirrors[client.SessionPage](t, "GET /api/sessions", rawAnswer(t, f, ana, "/api/sessions?roots=true&mine=true"))
	if !slices.ContainsFunc(page.Sessions, func(s client.SessionSummary) bool { return s.ID == view.ID }) {
		t.Fatalf("the listing has no %s: %+v", view.ID, page)
	}
	listed, err := c.Sessions(ctx, client.SessionQuery{Roots: true, Mine: true, Agent: "asker", Limit: 10})
	if err != nil || len(listed.Sessions) != 1 || listed.Sessions[0].ID != view.ID {
		t.Fatalf("Sessions = %+v, %v", listed, err)
	}

	if err := c.Answer(ctx, run.ID, q.ID, client.Answer{Action: "choose", Choice: "red", Note: "my pick"}); err != nil {
		t.Fatal(err)
	}
	done := nextEvent(t, stream, "the run to complete", func(e client.SessionEvent) bool {
		typ, id := runEvent(e)
		return typ == event.TypeCompleted && id == run.ID
	})
	settle("the run completed", func(v *client.SessionView) bool {
		return slices.ContainsFunc(v.Messages, func(m client.SessionMessage) bool {
			return m.Run != nil && m.Run.ID == run.ID && m.Run.Status == "completed"
		})
	})
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}

	read, err := c.Session(ctx, view.ID, client.SessionRead{})
	if err != nil || read.Cursor == "" || len(read.Messages) == 0 {
		t.Fatalf("Session = %+v, %v", read, err)
	}
	if _, err := c.Session(ctx, view.ID, client.SessionRead{Since: read.Cursor}); err != nil {
		t.Fatalf("a read since the cursor: %v", err)
	}

	// A stream resumed after its last event sends what is new: the message.
	resumed, err := c.Watch(ctx, view.ID, done.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resumed.Close() }()
	sent, err := c.Send(ctx, view.ID, client.MessageInput{Text: "And again?"})
	if err != nil || sent.ID != view.ID {
		t.Fatalf("Send = %+v, %v", sent.ID, err)
	}
	nextEvent(t, resumed, "the new message", func(e client.SessionEvent) bool {
		return e.View != nil && slices.ContainsFunc(e.View.Messages, func(m client.SessionMessage) bool {
			return m.Message != nil && m.Message.Text == "And again?"
		})
	})

	if err := c.SetApproval(ctx, view.ID, "auto"); err != nil {
		t.Fatal(err)
	}
	if err := c.Stop(ctx, view.ID, true); err != nil {
		t.Fatal(err)
	}
	handed, err := c.Handoff(ctx, view.ID, "scribe")
	if err != nil || handed.Thread.Default != "scribe" || handed.Thread.Approval == nil || handed.Thread.Approval.Mode != "auto" {
		t.Fatalf("Handoff = %+v, %v", handed.Thread, err)
	}
	var short *client.StatusError
	if _, err := c.Compact(ctx, view.ID); !errors.As(err, &short) || short.Code != http.StatusConflict {
		t.Fatalf("Compact with nothing to compact = %v, want a 409", err)
	}

	// A refusal is the server's, with its status.
	var refused *client.StatusError
	if _, err := c.Session(ctx, "s_missing", client.SessionRead{}); !errors.As(err, &refused) || refused.Code != http.StatusNotFound {
		t.Fatalf("a missing session = %v", err)
	}
	// This server is not a local one, so it runs no agents in a directory
	// of its host.
	_, err = c.CreateSession(ctx, client.SessionInput{Agent: "asker", Text: "Work here", Workdir: t.TempDir()})
	if !errors.As(err, &refused) || refused.Code != http.StatusBadRequest || !strings.Contains(err.Error(), "this server does not run agents in your directory; it is not a local server") {
		t.Fatalf("a workdir on a server that is not local = %v", err)
	}
}
