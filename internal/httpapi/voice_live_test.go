package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/realtime"
	"github.com/urmzd/humagen/pkg/speech"
)

// liveFixture is a server whose realtime provider is fake.
func liveFixture(t *testing.T, fake *realtime.Fake, bound func(*platform.Live)) *fixture {
	t.Helper()
	live := platform.Live{
		Provider: fake, Label: "fake/realtime", Price: realtime.Price{AudioOut: 1_000_000, HearPerHour: 3_600_000},
		MaxDuration: time.Minute, MaxMicros: 1_000_000, MaxLive: 2,
	}
	if bound != nil {
		bound(&live)
	}
	return newFixtureWith(t, platform.Config{Live: live})
}

// liveSession starts a session with the helper, and waits for its answer.
func liveSession(t *testing.T, f *fixture, tok string) string {
	t.Helper()
	if res, _ := rawCall(t, f, tok, "POST", "/api/agents", helperSpec); res != http.StatusCreated && res != http.StatusConflict {
		t.Fatalf("POST /api/agents = %d", res)
	}
	root := want(t, f, tok, "POST", "/api/sessions", `{"agent":"helper","project":"~","text":"Hello"}`, http.StatusCreated)
	for _, m := range root["messages"].([]any) {
		if r, ok := m.(map[string]any)["run"].(map[string]any); ok {
			waitRun(t, f, tok, r["id"].(string))
		}
	}
	return root["id"].(string)
}

// liveConn is the browser's end of a live conversation.
type liveConn struct {
	t *testing.T
	c *websocket.Conn
}

func dialLive(t *testing.T, f *fixture, tok, session string) (*liveConn, int) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/api/sessions/" + session + "/voice/live"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tok}}})
	if err != nil {
		if res == nil {
			t.Fatalf("dial: %v", err)
		}
		return nil, res.StatusCode
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return &liveConn{t: t, c: c}, res.StatusCode
}

// liveMsg is one thing the server sent: JSON, or audio.
type liveMsg struct {
	platform.LiveOut
	audio []byte
}

func (l *liveConn) read() liveMsg {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	kind, b, err := l.c.Read(ctx)
	if err != nil {
		l.t.Fatalf("read: %v", err)
	}
	if kind == websocket.MessageBinary {
		return liveMsg{LiveOut: platform.LiveOut{Type: "audio"}, audio: b}
	}
	var m liveMsg
	if err := json.Unmarshal(b, &m.LiveOut); err != nil {
		l.t.Fatal(err)
	}
	return m
}

// until reads until match, and returns what was read on the way.
func (l *liveConn) until(match func(liveMsg) bool) []liveMsg {
	l.t.Helper()
	var seen []liveMsg
	for range 200 {
		m := l.read()
		l.t.Logf("live: %+v (%d bytes of audio)", m.LiveOut, len(m.audio))
		seen = append(seen, m)
		if match(m) {
			return seen
		}
	}
	l.t.Fatalf("never matched; read %+v", seen)
	return nil
}

func isType(t string) func(liveMsg) bool { return func(m liveMsg) bool { return m.Type == t } }

func isState(s platform.LiveState) func(liveMsg) bool {
	return func(m liveMsg) bool { return m.Type == "state" && m.State == s }
}

func (l *liveConn) send(kind websocket.MessageType, b []byte) {
	l.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.c.Write(ctx, kind, b); err != nil {
		l.t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

// Live voice hears the person through the server, posts what they said as an
// ordinary spoken message the session's agent answers, reads that answer
// aloud, and counts what it cost.
func TestLiveVoiceHearsPostsAndSpeaksTheAnswer(t *testing.T) {
	fake := &realtime.Fake{SpeakUsage: realtime.Usage{AudioOut: 10}}
	f := liveFixture(t, fake, nil)
	tok := f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	if got := want(t, f, tok, "GET", "/api/voice", "", http.StatusOK); got["live"] != true || got["live_max_seconds"] != float64(60) {
		t.Fatalf("GET /api/voice = %v", got)
	}
	id := liveSession(t, f, tok)
	// Asked first without an upgrade, it says it would open, and opens nothing.
	if res, _ := rawCall(t, f, tok, "GET", "/api/sessions/"+id+"/voice/live", ""); res != http.StatusNoContent || len(fake.Conns()) != 0 {
		t.Fatalf("asked first = %d, %d opened", res, len(fake.Conns()))
	}

	l, status := dialLive(t, f, tok, id)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("dial = %d", status)
	}
	if m := l.read(); m.Type != "ready" || m.MaxSeconds != 60 || m.MaxMicros != 1_000_000 {
		t.Fatalf("first = %+v", m)
	}
	l.until(isState(platform.LiveListening))
	conn := fake.Conns()[0]
	if conn.Options().Safety == "" || strings.Contains(conn.Options().Safety, "ada") {
		t.Fatalf("safety id = %q", conn.Options().Safety)
	}

	// The microphone's audio reaches the provider; a frame that is not
	// whole samples does not.
	l.send(websocket.MessageBinary, make([]byte, 4800))
	l.send(websocket.MessageBinary, make([]byte, 3))
	eventually(t, "the audio is sent on", func() bool { return conn.Appended() == 4800 })

	conn.Talk()
	l.until(isState(platform.LiveHearing))
	conn.Hear("What is due today?", 3_000)
	seen := l.until(isType("heard"))
	heard := seen[len(seen)-1]
	if heard.Text != "What is due today?" || heard.Message == "" {
		t.Fatalf("heard = %+v", heard)
	}
	// The answer is read aloud as audio, captioned, and the person listens again.
	seen = l.until(isType("said"))
	if said := seen[len(seen)-1]; said.Text == "" || said.Run == "" {
		t.Fatalf("said = %+v", said)
	}
	seen = l.until(isType("audio"))
	if got := seen[len(seen)-1].audio; len(got) == 0 {
		t.Fatal("no audio")
	}
	l.until(isState(platform.LiveListening))
	if spoken := conn.Spoken(); len(spoken) == 0 {
		t.Fatal("nothing was spoken")
	}

	// What was said is in the session as the person's own spoken message.
	read := want(t, f, tok, "GET", "/api/sessions/"+id, "", http.StatusOK)
	spoken := false
	for _, m := range read["messages"].([]any) {
		if msg, ok := m.(map[string]any)["message"].(map[string]any); ok && msg["text"] == "What is due today?" {
			spoken = msg["spoken"] == true
		}
	}
	if !spoken {
		t.Fatalf("the heard words are not a spoken message: %v", read["messages"])
	}
	// Three seconds heard at $1 an hour, and the speech, are on its usage.
	voice, _ := read["voice"].(map[string]any)
	if voice == nil || voice["heard_ms"] != float64(3_000) || voice["micros"].(float64) < 834 {
		t.Fatalf("voice usage = %v", read["voice"])
	}

	l.send(websocket.MessageText, []byte(`{"type":"end"}`))
	eventually(t, "the provider is let go", conn.Closed)
}

// Talking over the agent stops its speech at once; the written answer stays.
func TestLiveVoiceStopsWhenTalkedOver(t *testing.T) {
	fake := &realtime.Fake{Hold: true}
	f := liveFixture(t, fake, nil)
	tok := f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	id := liveSession(t, f, tok)
	l, _ := dialLive(t, f, tok, id)
	l.until(isState(platform.LiveListening))
	conn := fake.Conns()[0]
	conn.Hear("Read me the plan", 1_000)
	// The part is captioned, the state says speaking, then its audio arrives.
	l.until(isState(platform.LiveSpeaking))
	l.until(isType("audio"))

	conn.Talk()
	l.until(isType("interrupted"))
	l.until(isState(platform.LiveHearing))
	if got := conn.Cancelled(); len(got) != 1 {
		t.Fatalf("cancelled = %v", got)
	}

	// The provider has said a part in full, and the person talks before the
	// next: the rest of that answer is not said over them.
	conn.Hear("And the second point?", 1_000)
	seen := l.until(isType("said"))
	first := seen[len(seen)-1].Run
	l.until(isType("audio"))
	conn.FinishAll()
	conn.Talk()
	l.until(isState(platform.LiveHearing))
	conn.Hear("Never mind that", 1_000)
	seen = l.until(isType("said"))
	if said := seen[len(seen)-1]; said.Run == first {
		t.Fatalf("the answer talked over went on: %+v", said)
	}
	l.until(isState(platform.LiveSpeaking))

	// The console's Stop does the same.
	l.send(websocket.MessageText, []byte(`{"type":"interrupt"}`))
	l.until(isType("interrupted"))
	if got := conn.Cancelled(); len(got) != 2 {
		t.Fatalf("cancelled = %v", got)
	}

	// Each message posted over the socket is audited, as a route's change is.
	got := want(t, f, tok, "GET", "/api/audit?resource=session", "", http.StatusOK)
	posted := 0
	for _, rec := range got["records"].([]any) {
		if rec.(map[string]any)["action"] == "session.voice.message" {
			posted++
		}
	}
	if posted != 3 {
		t.Fatalf("%d voice messages audited, want 3: %v", posted, got)
	}
}

// A live conversation ends at its cost bound, and says why.
func TestLiveVoiceEndsAtItsCostBound(t *testing.T) {
	fake := &realtime.Fake{}
	f := liveFixture(t, fake, func(l *platform.Live) { l.MaxMicros = 500 })
	tok := f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	id := liveSession(t, f, tok)
	l, _ := dialLive(t, f, tok, id)
	l.until(isState(platform.LiveListening))
	// A second heard at $1 an hour is 278 micro-USD; two are past 500.
	fake.Conns()[0].Hear("", 1_000)
	fake.Conns()[0].Hear("", 1_000)
	seen := l.until(isType("ended"))
	if end := seen[len(seen)-1]; end.Reason != platform.LiveCostLimit {
		t.Fatalf("ended = %+v", end)
	}
	eventually(t, "the provider is let go", fake.Conns()[0].Closed)
}

// Live voice is off without a provider, bounded per workspace, and only for
// a session the person can see, with speech:write.
func TestLiveVoiceIsRefusedWhereItMayNotOpen(t *testing.T) {
	off := newFixture(t)
	tok := off.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	if got := want(t, off, tok, "GET", "/api/voice", "", http.StatusOK); got["live"] != false {
		t.Fatalf("GET /api/voice without a provider = %v", got)
	}
	id := liveSession(t, off, tok)
	offID, offTok := id, tok
	if _, status := dialLive(t, off, tok, id); status != http.StatusConflict {
		t.Fatalf("live voice without a provider = %d, want 409", status)
	}

	fake := &realtime.Fake{}
	f := liveFixture(t, fake, func(l *platform.Live) { l.MaxLive = 1 })
	tok = f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	id = liveSession(t, f, tok)
	first, status := dialLive(t, f, tok, id)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("first = %d", status)
	}
	first.until(isState(platform.LiveListening))
	if _, status := dialLive(t, f, tok, id); status != http.StatusTooManyRequests {
		t.Fatalf("a second live conversation = %d, want 429", status)
	}
	// Ending the first frees its place.
	first.send(websocket.MessageText, []byte(`{"type":"end"}`))
	eventually(t, "the first is let go", fake.Conns()[0].Closed)
	second, status := dialLive(t, f, tok, id)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("after the first ended = %d", status)
	}
	second.until(isState(platform.LiveListening))

	// Someone who cannot see the session is told it is not there.
	ben := f.person(t, "acme", "00u-ben", "Ben", "humagen-operators")
	if _, status := dialLive(t, f, ben, id); status != http.StatusNotFound {
		t.Fatalf("another person's session = %d, want 404", status)
	}
	viewer := f.person(t, "acme", "00u-vic", "Vic", "humagen-viewers")
	if _, status := dialLive(t, f, viewer, id); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Fatalf("a viewer = %d", status)
	}
	// Asked without an upgrade, it says why it would not open.
	if res, _ := rawCall(t, f, tok, "GET", "/api/sessions/"+id+"/voice/live", ""); res != http.StatusTooManyRequests {
		t.Fatalf("asked while full = %d, want 429", res)
	}
	if res, _ := rawCall(t, off, offTok, "GET", "/api/sessions/"+offID+"/voice/live", ""); res != http.StatusConflict {
		t.Fatalf("asked without a provider = %d, want 409", res)
	}
}

// The upgrade is refused from another origin, so another site cannot open
// a person's microphone conversation with their cookie.
func TestLiveVoiceRefusesAnotherOrigin(t *testing.T) {
	fake := &realtime.Fake{}
	f := liveFixture(t, fake, nil)
	tok := f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	id := liveSession(t, f, tok)
	url := "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/api/sessions/" + id + "/voice/live"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{
		"Authorization": {"Bearer " + tok}, "Origin": {"https://evil.example"},
	}})
	if err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("another origin: %v %v", res, err)
	}
	// Refused before the provider is dialed: no key is spent on it.
	if n := len(fake.Conns()); n != 0 {
		t.Fatalf("the provider was dialed %d times for another origin", n)
	}
}

// With the console's address configured, the Origin is that address: a page
// another name resolves to this server is refused though its Host matches.
func TestLiveVoiceOpensOnlyFromTheConsolesAddress(t *testing.T) {
	for _, c := range []struct {
		public, origin, host string
		ok                   bool
	}{
		{"https://humagen.example", "https://humagen.example", "humagen.example", true},
		{"https://humagen.example", "http://humagen.example", "humagen.example", false},
		{"https://humagen.example", "https://rebound.example", "rebound.example", false},
		{"http://localhost:8080", "http://localhost:5173", "localhost:5173", true},
		{"http://127.0.0.1:8080", "http://evil.example", "127.0.0.1:8080", false},
		{"", "http://a.example:1", "a.example:1", true},
		{"", "http://evil.example", "a.example:1", false},
		{"https://humagen.example", "", "humagen.example", true},
		// A scheme's default port is the same address, written or not.
		{"https://humagen.example:443", "https://humagen.example", "humagen.example", true},
		{"https://humagen.example", "https://humagen.example:443", "humagen.example", true},
		{"http://humagen.example:80", "http://humagen.example", "humagen.example", true},
		{"https://humagen.example:8443", "https://humagen.example", "humagen.example", false},
		{"http://humagen.example:443", "https://humagen.example", "humagen.example", false},
	} {
		r := httptest.NewRequest("GET", "http://"+c.host+"/api/sessions/s/voice/live", nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := liveOrigin(r, c.public); got != c.ok {
			t.Errorf("public %q, origin %q, host %q: %v, want %v", c.public, c.origin, c.host, got, c.ok)
		}
	}
}

// A provider that refuses the connection is said to have not answered, and
// frees its place.
func TestLiveVoiceSaysAProviderDidNotAnswer(t *testing.T) {
	fake := &realtime.Fake{Err: realtime.ErrUnavailable}
	f := liveFixture(t, fake, func(l *platform.Live) { l.MaxLive = 1 })
	tok := f.person(t, "acme", "00u-ada", "Ada", "humagen-admins")
	id := liveSession(t, f, tok)
	for range 2 {
		if _, status := dialLive(t, f, tok, id); status != http.StatusServiceUnavailable {
			t.Fatalf("a refusing provider = %d, want 503", status)
		}
	}
}

// A workspace's own OpenAI voice provider talks live with its key, with no
// realtime provider in the deployment.
func TestAWorkspacesOwnProviderTalksLive(t *testing.T) {
	fake := &realtime.Fake{}
	var got []realtime.OpenAIConfig
	builds := &voiceBuilds{fake: &speech.Fake{Text: "hi"}}
	f := newFixtureWith(t, platform.Config{VoiceBuild: builds.build, LiveBuild: func(c realtime.OpenAIConfig) (realtime.Provider, error) {
		got = append(got, c)
		return fake, nil
	}})
	admin := f.person(t, "acme", "owner", "Owner", "humagen-admins")
	const provider = "/api/v1/voice/provider"
	id := liveSession(t, f, admin)
	if _, status := dialLive(t, f, admin, id); status != http.StatusConflict {
		t.Fatalf("with no provider = %d", status)
	}
	want(t, f, admin, "PUT", provider, `{"kind":"groq","key":"synthetic","live":true}`, http.StatusBadRequest)
	if v := want(t, f, admin, "PUT", provider, `{"kind":"openai","key":"synthetic","voice":"nova"}`, http.StatusOK); v["live"] != true {
		t.Fatalf("provider = %v", v)
	}
	if v := want(t, f, admin, "GET", "/api/v1/voice", "", http.StatusOK); v["live"] != true || v["live_max_seconds"] != 600.0 {
		t.Fatalf("voice = %v", v)
	}
	c, _ := dialLive(t, f, admin, id)
	if c == nil {
		t.Fatal("live voice did not open")
	}
	last := got[len(got)-1]
	// nova speaks recordings only.
	if key, err := last.Key(t.Context()); err != nil || key != "synthetic" || last.Voice != realtime.OpenAIVoice {
		t.Fatalf("key %q, voice %q, %v", key, last.Voice, err)
	}
	if v := want(t, f, admin, "PUT", provider, `{"kind":"openai","live":false}`, http.StatusOK); v["live"] != false {
		t.Fatalf("provider = %v", v)
	}
	if _, status := dialLive(t, f, admin, id); status != http.StatusConflict {
		t.Fatalf("turned off = %d", status)
	}
	// An edit that does not say keeps it, and voice off is live voice off.
	want(t, f, admin, "PUT", provider, `{"kind":"openai","live":true}`, http.StatusOK)
	if v := want(t, f, admin, "PUT", provider, `{"kind":"openai","voice":"coral"}`, http.StatusOK); v["live"] != true {
		t.Fatalf("provider = %v", v)
	}
	want(t, f, admin, "PATCH", provider, `{"enabled":false}`, http.StatusOK)
	if _, status := dialLive(t, f, admin, id); status != http.StatusConflict {
		t.Fatalf("voice off = %d", status)
	}
}
