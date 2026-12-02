package realtime_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/urmzd/humagen/pkg/realtime"
)

func TestCostPricesEachKindOfToken(t *testing.T) {
	p := realtime.OpenAIPrice
	// A spoken answer: 100 text tokens in, 1,000 audio tokens out, 50 text out.
	u := realtime.Usage{TextIn: 100, TextOut: 50, AudioOut: 1_000}
	// 100*4 + 50*24 + 1000*64 = 400 + 1200 + 64000 micro-USD: about 7 cents.
	if got := p.Cost(u); got != 65_600 {
		t.Fatalf("cost = %d, want 65600", got)
	}
	// A part of a micro-USD is rounded up.
	if got := p.Cost(realtime.Usage{TextIn: 1}); got != 4 {
		t.Fatalf("one token = %d", got)
	}
	// A minute of audio heard by whisper-1 is $0.006.
	if got := p.Cost(realtime.Usage{HeardMS: 60_000}); got != 6_000 {
		t.Fatalf("a minute heard = %d", got)
	}
	// Cached tokens are part of the input, charged at the cached rate.
	cached := p.Cost(realtime.Usage{TextIn: 1_000_000, CachedIn: 1_000_000})
	if cached != 400_000 {
		t.Fatalf("a million cached = %d", cached)
	}
	// A provider's wrong count cannot price one event without bound.
	if got := p.Cost(realtime.Usage{AudioOut: 1 << 50}); got != 64_000_000_000 {
		t.Fatalf("a huge count = %d, want a billion tokens' worth", got)
	}
	if got := p.Cost(realtime.Usage{AudioOut: -5}); got != 0 {
		t.Fatalf("a negative count = %d", got)
	}
	if !p.Valid() || (realtime.Price{AudioOut: -1}).Valid() || (realtime.Price{TextIn: realtime.MaxPrice + 1}).Valid() {
		t.Fatal("Valid")
	}
}

func TestFramesAreBounded(t *testing.T) {
	for _, n := range []int{0, 3, realtime.MaxFrame + 2} {
		if err := realtime.CheckFrame(make([]byte, n)); !errors.Is(err, realtime.ErrFrame) {
			t.Fatalf("a frame of %d bytes: %v", n, err)
		}
	}
	if err := realtime.CheckFrame(make([]byte, 4800)); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", realtime.MaxSpeak+10)
	if got := realtime.Clip(long); len([]rune(got)) != realtime.MaxSpeak {
		t.Fatalf("clipped to %d runes", len([]rune(got)))
	}
}

// openAIServer is a stand-in for OpenAI's Realtime endpoint: it records what
// the client sends and answers as the API does.
type openAIServer struct {
	t     *testing.T
	auth  chan string
	got   chan map[string]any
	reply chan string
}

func newOpenAIServer(t *testing.T) (*openAIServer, *httptest.Server) {
	s := &openAIServer{t: t, auth: make(chan string, 1), got: make(chan map[string]any, 64), reply: make(chan string, 64)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("model") != "gpt-realtime-2.1" {
			http.Error(w, "model", http.StatusBadRequest)
			return
		}
		s.auth <- r.Header.Get("Authorization")
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		go func() {
			for msg := range s.reply {
				if c.Write(ctx, websocket.MessageText, []byte(msg)) != nil {
					return
				}
			}
		}()
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			s.got <- m
		}
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *openAIServer) next(want string) map[string]any {
	s.t.Helper()
	select {
	case m := <-s.got:
		if m["type"] != want {
			s.t.Fatalf("got %v, want %s", m["type"], want)
		}
		return m
	case <-time.After(5 * time.Second):
		s.t.Fatalf("no %s", want)
	}
	return nil
}

func event(t *testing.T, c realtime.Conn) realtime.Event {
	t.Helper()
	select {
	case e, ok := <-c.Events():
		if !ok {
			t.Fatal("the events ended")
		}
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	return realtime.Event{}
}

func TestOpenAIHearsSpeaksAndStops(t *testing.T) {
	s, srv := newOpenAIServer(t)
	p, err := realtime.NewOpenAI(realtime.OpenAIConfig{
		BaseURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
		Key:     func(context.Context) (string, error) { return "sk-test", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Open(context.Background(), realtime.Options{Language: "en", Safety: "person-1"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got := <-s.auth; got != "Bearer sk-test" {
		t.Fatalf("authorization = %q", got)
	}

	// The session hears and speaks, and never answers by itself.
	up := s.next("session.update")["session"].(map[string]any)
	input := up["audio"].(map[string]any)["input"].(map[string]any)
	turns := input["turn_detection"].(map[string]any)
	if turns["create_response"] != false || turns["interrupt_response"] != false || turns["type"] != "server_vad" {
		t.Fatalf("turn detection = %v", turns)
	}
	if tr := input["transcription"].(map[string]any); tr["model"] != "whisper-1" || tr["language"] != "en" {
		t.Fatalf("transcription = %v", tr)
	}
	if v := up["audio"].(map[string]any)["output"].(map[string]any)["voice"]; v != "marin" {
		t.Fatalf("voice = %v", v)
	}

	pcm := []byte{1, 0, 2, 0}
	if err := c.Append(pcm); err != nil {
		t.Fatal(err)
	}
	if got := s.next("input_audio_buffer.append")["audio"]; got != base64.StdEncoding.EncodeToString(pcm) {
		t.Fatalf("audio = %v", got)
	}

	s.reply <- `{"type":"input_audio_buffer.speech_started","item_id":"i1","audio_start_ms":10}`
	if e := event(t, c); e.Kind != realtime.SpeechStarted {
		t.Fatalf("event = %+v", e)
	}
	s.reply <- `{"type":"conversation.item.input_audio_transcription.completed","item_id":"i1","transcript":" What is due today? ","usage":{"type":"duration","seconds":2.5}}`
	if e := event(t, c); e.Kind != realtime.Heard || e.Text != "What is due today?" || e.Usage.HeardMS != 2500 {
		t.Fatalf("heard = %+v", e)
	}

	// Speaking is a response outside the conversation, from the text alone.
	if err := c.Speak("s1", "Two reviews are due."); err != nil {
		t.Fatal(err)
	}
	resp := s.next("response.create")["response"].(map[string]any)
	if resp["conversation"] != "none" || resp["metadata"].(map[string]any)["speech"] != "s1" {
		t.Fatalf("response.create = %v", resp)
	}
	text := resp["input"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != "Two reviews are due." {
		t.Fatalf("spoke %v", text)
	}
	s.reply <- `{"type":"response.created","response":{"id":"r1","metadata":{"speech":"s1"}}}`
	s.reply <- `{"type":"response.output_audio.delta","response_id":"r1","delta":"` + base64.StdEncoding.EncodeToString([]byte{9, 9}) + `"}`
	if e := event(t, c); e.Kind != realtime.Audio || e.Speech != "s1" || string(e.Audio) != "\t\t" {
		t.Fatalf("audio = %+v", e)
	}

	// Talking over it cancels that response, and its late audio is dropped.
	if err := c.Cancel("s1"); err != nil {
		t.Fatal(err)
	}
	if got := s.next("response.cancel")["response_id"]; got != "r1" {
		t.Fatalf("cancelled %v", got)
	}
	s.reply <- `{"type":"response.output_audio.delta","response_id":"r1","delta":"AAAA"}`
	s.reply <- `{"type":"response.done","response":{"id":"r1","status":"cancelled","usage":{"input_token_details":{"text_tokens":20,"cached_tokens":0},"output_token_details":{"text_tokens":5,"audio_tokens":40}}}}`
	if e := event(t, c); e.Kind != realtime.Spoken || e.Speech != "s1" || e.Usage.TextIn != 20 || e.Usage.AudioOut != 40 {
		t.Fatalf("done = %+v", e)
	}

	// A response cancelled before it was created is cancelled as it is.
	_ = c.Cancel("s2")
	_ = c.Speak("s2", "Never mind.")
	s.next("response.create")
	s.reply <- `{"type":"response.created","response":{"id":"r2","metadata":{"speech":"s2"}}}`
	if got := s.next("response.cancel")["response_id"]; got != "r2" {
		t.Fatalf("cancelled %v", got)
	}

	s.reply <- `{"type":"error","error":{"type":"invalid_request_error","code":"response_cancel_not_active","message":"no active response"}}`
	s.reply <- `{"type":"error","error":{"type":"server_error","message":"overloaded"}}`
	if e := event(t, c); e.Kind != realtime.Failed || e.Fatal || !strings.Contains(e.Err.Error(), "overloaded") {
		t.Fatalf("error = %+v", e)
	}
}

func TestOpenAIRefusalNamesNoKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	p, err := realtime.NewOpenAI(realtime.OpenAIConfig{
		BaseURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
		Key:     func(context.Context) (string, error) { return "sk-secret", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Open(context.Background(), realtime.Options{})
	if !errors.Is(err, realtime.ErrUnavailable) || strings.Contains(err.Error(), "sk-secret") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
	noKey := func(context.Context) (string, error) { return "", nil }
	if _, err := realtime.NewOpenAI(realtime.OpenAIConfig{BaseURL: "https://api.openai.com", Key: noKey}); err == nil {
		t.Fatal("an https base URL was taken")
	}
	// The key travels only over TLS, but to this machine.
	if _, err := realtime.NewOpenAI(realtime.OpenAIConfig{BaseURL: "ws://api.openai.com/v1/realtime", Key: noKey}); err == nil {
		t.Fatal("a plain ws:// base URL to another host was taken")
	}
	for _, ok := range []string{"wss://api.openai.com/v1/realtime", "ws://127.0.0.1:9/v1", "ws://localhost:9/v1", "ws://[::1]:9/v1"} {
		if _, err := realtime.NewOpenAI(realtime.OpenAIConfig{BaseURL: ok, Key: noKey}); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
	if _, err := realtime.NewOpenAI(realtime.OpenAIConfig{}); err == nil {
		t.Fatal("no key was taken")
	}
}

func TestFakeHoldsUntilCancelled(t *testing.T) {
	f := &realtime.Fake{Hold: true, SpeakUsage: realtime.Usage{AudioOut: 10}}
	c, err := f.Open(context.Background(), realtime.Options{})
	if err != nil {
		t.Fatal(err)
	}
	fc := f.Conns()[0]
	_ = c.Speak("a", "hello")
	if e := event(t, c); e.Kind != realtime.Audio || string(e.Audio) != "hello" {
		t.Fatalf("audio = %+v", e)
	}
	_ = c.Cancel("a")
	if e := event(t, c); e.Kind != realtime.Spoken || e.Usage.AudioOut != 10 {
		t.Fatalf("spoken = %+v", e)
	}
	if got := fc.Cancelled(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("cancelled = %v", got)
	}
	_ = c.Close()
	if !fc.Closed() || c.Append([]byte{0, 0}) == nil {
		t.Fatal("a closed fake takes audio")
	}
}
