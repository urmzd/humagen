package realtime

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// KindOpenAI is OpenAI's Realtime API over a WebSocket
// (https://developers.openai.com/api/docs/guides/realtime-websocket).
const KindOpenAI = "openai"

// OpenAI's defaults, as published when they were set
// (https://developers.openai.com/api/docs/models/gpt-realtime-2.1).
const (
	OpenAIBaseURL = "wss://api.openai.com/v1/realtime"
	OpenAIModel   = "gpt-realtime-2.1"
	// OpenAITranscriptionModel is billed by the length of the audio, which
	// the transcription event reports.
	OpenAITranscriptionModel = "whisper-1"
	// OpenAIVoice is one of the two voices OpenAI recommends for quality.
	OpenAIVoice = "marin"
	// OpenAIDialTimeout bounds opening a connection.
	OpenAIDialTimeout = 15 * time.Second
)

// OpenAIPrice is gpt-realtime-2.1's published price, in micro-USD a million
// tokens ($4 text in, $0.40 cached, $24 text out, $32 audio in, $64 audio
// out), and whisper-1's $0.006 a minute of audio.
var OpenAIPrice = Price{
	TextIn: 4_000_000, AudioIn: 32_000_000, CachedIn: 400_000,
	TextOut: 24_000_000, AudioOut: 64_000_000, HearPerHour: 360_000,
}

// speakInstructions keep the model to reading aloud. It is asked to answer
// nothing: the agent has answered already.
const speakInstructions = "You are the voice of a written answer. Read the text you are given aloud, " +
	"exactly as written, in a natural, friendly voice. Do not answer it, add to it, " +
	"explain it, translate it or leave anything out. Say nothing else."

// openAIVoices are the voices the Realtime API speaks in. The speech API has
// others.
var openAIVoices = []string{"alloy", "ash", "ballad", "coral", "echo", "sage", "shimmer", "verse", "marin", "cedar"}

// OpenAIHasVoice says the Realtime API has a voice.
func OpenAIHasVoice(voice string) bool { return slices.Contains(openAIVoices, voice) }

// OpenAIConfig is an OpenAI Realtime provider. A zero field takes its default.
type OpenAIConfig struct {
	BaseURL            string
	Model              string
	TranscriptionModel string
	Voice              string
	// Key reads the API key when a connection opens, so it is never held.
	Key  func(context.Context) (string, error)
	HTTP *http.Client
}

// OpenAI is an OpenAI Realtime provider.
type OpenAI struct{ c OpenAIConfig }

// NewOpenAI is an OpenAI Realtime provider.
func NewOpenAI(c OpenAIConfig) (*OpenAI, error) {
	if c.Key == nil {
		return nil, errors.New("realtime: openai needs a key")
	}
	c.BaseURL = cmp.Or(c.BaseURL, OpenAIBaseURL)
	c.Model = cmp.Or(c.Model, OpenAIModel)
	c.TranscriptionModel = cmp.Or(c.TranscriptionModel, OpenAITranscriptionModel)
	c.Voice = cmp.Or(c.Voice, OpenAIVoice)
	u, err := url.Parse(c.BaseURL)
	// The key travels in the request: over TLS, or to this machine.
	secure := err == nil && (u.Scheme == "wss" || u.Scheme == "ws" && loopback(u.Hostname()))
	if !secure || u.Host == "" {
		return nil, fmt.Errorf("realtime: openai: base_url %q is not a wss:// address (ws:// only on loopback)", c.BaseURL)
	}
	return &OpenAI{c: c}, nil
}

// Label names the provider and its model, for usage and logs.
func (o *OpenAI) Label() string { return KindOpenAI + "/" + o.c.Model }

// Open connects and sets the session up to hear and to speak, never to
// answer by itself: a person's turn ends with a transcript and no response
// (turn_detection's create_response and interrupt_response are off).
func (o *OpenAI) Open(ctx context.Context, opts Options) (Conn, error) {
	key, err := o.c.Key(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: the key could not be read", ErrUnavailable)
	}
	u, _ := url.Parse(o.c.BaseURL)
	q := u.Query()
	q.Set("model", o.c.Model)
	u.RawQuery = q.Encode()
	header := http.Header{"Authorization": {"Bearer " + key}}
	if opts.Safety != "" {
		header.Set("OpenAI-Safety-Identifier", clipID(opts.Safety))
	}
	dial, cancel := context.WithTimeout(ctx, OpenAIDialTimeout)
	defer cancel()
	ws, resp, err := websocket.Dial(dial, u.String(), &websocket.DialOptions{HTTPHeader: header, HTTPClient: o.c.HTTP})
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		// The error is the provider's status, never the request, which
		// holds the key.
		return nil, fmt.Errorf("%w: openai answered %d", ErrUnavailable, status)
	}
	ws.SetReadLimit(8 << 20)
	c := &openAIConn{ws: ws, events: make(chan Event, 64), speech: map[string]string{}, cancelled: map[string]bool{}}
	c.ctx, c.stop = context.WithCancel(context.Background())
	transcription := map[string]any{"model": o.c.TranscriptionModel}
	if opts.Language != "" {
		transcription["language"] = opts.Language
	}
	update := map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"type":              "realtime",
			"instructions":      speakInstructions,
			"output_modalities": []string{"audio"},
			"audio": map[string]any{
				"input": map[string]any{
					"format":        map[string]any{"type": "audio/pcm", "rate": SampleRate},
					"transcription": transcription,
					"turn_detection": map[string]any{
						"type": "server_vad", "create_response": false, "interrupt_response": false,
					},
				},
				"output": map[string]any{
					"format": map[string]any{"type": "audio/pcm", "rate": SampleRate},
					"voice":  o.c.Voice,
				},
			},
		},
	}
	if err := c.send(update); err != nil {
		_ = ws.CloseNow()
		return nil, fmt.Errorf("%w: the session could not be set up", ErrUnavailable)
	}
	go c.read()
	return c, nil
}

// clipID bounds a safety identifier to the 128 characters OpenAI takes.
func clipID(s string) string {
	if len(s) > 128 {
		return s[:128]
	}
	return s
}

type openAIConn struct {
	ws     *websocket.Conn
	ctx    context.Context
	stop   context.CancelFunc
	events chan Event

	mu sync.Mutex
	// speech is each response's speech id; cancelled, the speech ids
	// cancelled, whose audio is dropped.
	speech    map[string]string
	cancelled map[string]bool
	closed    bool
}

func (c *openAIConn) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageText, b)
}

func (c *openAIConn) Append(pcm []byte) error {
	if err := CheckFrame(pcm); err != nil {
		return err
	}
	if c.isClosed() {
		return ErrClosed
	}
	return c.send(map[string]any{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(pcm)})
}

// Speak creates a response outside the conversation, from text alone, so
// nothing the person said is answered and nothing said before is read again.
func (c *openAIConn) Speak(id, text string) error {
	if c.isClosed() {
		return ErrClosed
	}
	return c.send(map[string]any{
		"type": "response.create",
		"response": map[string]any{
			"conversation":      "none",
			"output_modalities": []string{"audio"},
			"instructions":      speakInstructions,
			"metadata":          map[string]string{"speech": id},
			"input": []any{map[string]any{
				"type": "message", "role": "user",
				"content": []any{map[string]any{"type": "input_text", "text": Clip(text)}},
			}},
		},
	})
}

// Cancel stops a response at once. One not yet created is cancelled as it
// is (read).
func (c *openAIConn) Cancel(id string) error {
	c.mu.Lock()
	c.cancelled[id] = true
	resp := ""
	for r, s := range c.speech {
		if s == id {
			resp = r
		}
	}
	c.mu.Unlock()
	if resp == "" {
		return nil
	}
	return c.send(map[string]any{"type": "response.cancel", "response_id": resp})
}

func (c *openAIConn) Events() <-chan Event { return c.events }

func (c *openAIConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *openAIConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	err := c.ws.Close(websocket.StatusNormalClosure, "")
	c.stop()
	return err
}

func (c *openAIConn) emit(e Event) bool {
	select {
	case c.events <- e:
		return true
	case <-c.ctx.Done():
		return false
	}
}

// serverEvent is the part of a server event read here
// (https://developers.openai.com/api/reference/resources/realtime/server-events).
type serverEvent struct {
	Type       string          `json:"type"`
	Transcript string          `json:"transcript"`
	Delta      string          `json:"delta"`
	ResponseID string          `json:"response_id"`
	Usage      json.RawMessage `json:"usage"`
	Response   struct {
		ID       string            `json:"id"`
		Status   string            `json:"status"`
		Metadata map[string]string `json:"metadata"`
		Usage    *responseUsage    `json:"usage"`
	} `json:"response"`
	Error struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type responseUsage struct {
	InputTokenDetails struct {
		TextTokens   int64 `json:"text_tokens"`
		AudioTokens  int64 `json:"audio_tokens"`
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"input_token_details"`
	OutputTokenDetails struct {
		TextTokens  int64 `json:"text_tokens"`
		AudioTokens int64 `json:"audio_tokens"`
	} `json:"output_token_details"`
}

// transcriptionUsage is billed by tokens or by the audio's length.
type transcriptionUsage struct {
	Type         string  `json:"type"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Seconds      float64 `json:"seconds"`
}

func (c *openAIConn) read() {
	defer func() {
		c.stop()
		close(c.events)
	}()
	for {
		_, b, err := c.ws.Read(c.ctx)
		if err != nil {
			if !c.isClosed() {
				c.emit(Event{Kind: Failed, Err: fmt.Errorf("%w: the connection ended", ErrUnavailable), Fatal: true})
			}
			return
		}
		var e serverEvent
		if json.Unmarshal(b, &e) != nil {
			continue
		}
		if !c.handle(e) {
			return
		}
	}
}

func (c *openAIConn) handle(e serverEvent) bool {
	switch e.Type {
	case "input_audio_buffer.speech_started":
		return c.emit(Event{Kind: SpeechStarted})
	case "conversation.item.input_audio_transcription.completed":
		return c.emit(Event{Kind: Heard, Text: strings.TrimSpace(e.Transcript), Usage: transcribed(e.Usage)})
	case "response.created":
		id := e.Response.Metadata["speech"]
		if id == "" {
			return true
		}
		c.mu.Lock()
		c.speech[e.Response.ID] = id
		cancel := c.cancelled[id]
		c.mu.Unlock()
		if cancel {
			_ = c.send(map[string]any{"type": "response.cancel", "response_id": e.Response.ID})
		}
	case "response.output_audio.delta":
		c.mu.Lock()
		id := c.speech[e.ResponseID]
		drop := id == "" || c.cancelled[id]
		c.mu.Unlock()
		if drop {
			return true
		}
		pcm, err := base64.StdEncoding.DecodeString(e.Delta)
		if err != nil || len(pcm) == 0 {
			return true
		}
		return c.emit(Event{Kind: Audio, Speech: id, Audio: pcm})
	case "response.done":
		c.mu.Lock()
		id := c.speech[e.Response.ID]
		delete(c.speech, e.Response.ID)
		delete(c.cancelled, id)
		c.mu.Unlock()
		var u Usage
		if r := e.Response.Usage; r != nil {
			u = Usage{
				TextIn: r.InputTokenDetails.TextTokens, AudioIn: r.InputTokenDetails.AudioTokens, CachedIn: r.InputTokenDetails.CachedTokens,
				TextOut: r.OutputTokenDetails.TextTokens, AudioOut: r.OutputTokenDetails.AudioTokens,
			}
		}
		// A response no speech is known for is billed all the same.
		if id == "" && u.Zero() {
			return true
		}
		return c.emit(Event{Kind: Spoken, Speech: id, Usage: u})
	case "error":
		// Cancelling a response that has just ended is not a failure.
		if e.Error.Code == "response_cancel_not_active" {
			return true
		}
		msg := e.Error.Message
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return c.emit(Event{Kind: Failed, Err: fmt.Errorf("%w: %s", ErrUnavailable, cmp.Or(msg, e.Error.Type))})
	}
	return true
}

// transcribed is a transcription's usage: its tokens, or its length.
func transcribed(raw json.RawMessage) Usage {
	var t transcriptionUsage
	if len(raw) == 0 || json.Unmarshal(raw, &t) != nil {
		return Usage{}
	}
	if t.Type == "duration" || (t.Seconds > 0 && t.InputTokens == 0) {
		return Usage{HeardMS: int64(t.Seconds * 1000)}
	}
	return Usage{TranscribeIn: t.InputTokens, TranscribeOut: t.OutputTokens}
}

// loopback says a host is this machine, where an unencrypted socket carries
// the key nowhere.
func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
