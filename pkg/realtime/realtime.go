// Package realtime is live, two-way voice: a person's audio is streamed to a
// realtime speech provider as it is said, the provider says when the person
// starts talking and what they said, and it speaks the text it is given until
// it is told to stop. A deployment declares the provider in the System
// spec's realtime slot; none is the default.
//
// The provider only hears and speaks. It never answers: what a person says
// is posted as an ordinary message, an agent answers it as it answers a
// typed one, and the provider reads that answer aloud. So routing, approvals
// and history are the same with or without it.
package realtime

import (
	"context"
	"errors"
	"sync"
	"unicode/utf8"
)

// The audio a Conn takes and gives: 16-bit little-endian PCM, mono, at
// SampleRate samples a second.
const (
	SampleRate = 24_000
	// BytesPerSecond is one second of that audio.
	BytesPerSecond = SampleRate * 2
	// MaxFrame bounds one frame of audio a client sends: about two thirds
	// of a second.
	MaxFrame = 32 << 10
	// MaxSpeak bounds the text one Speak says, in runes.
	MaxSpeak = 1_000
)

// Errors. Callers match with errors.Is.
var (
	// ErrUnavailable is a provider that could not be reached or refused.
	ErrUnavailable = errors.New("realtime: unavailable")
	// ErrClosed is a Conn used after Close.
	ErrClosed = errors.New("realtime: closed")
	// ErrFrame is a frame of audio over MaxFrame, or not whole samples.
	ErrFrame = errors.New("realtime: a frame of audio is too large or not whole samples")
)

// Provider opens live voice connections.
type Provider interface {
	Open(ctx context.Context, o Options) (Conn, error)
}

// Options are what one connection is opened with.
type Options struct {
	// Language is the language the person is expected to speak, as an ISO
	// 639-1 code, when known. Empty lets the provider tell.
	Language string
	// Safety is a stable, opaque id of the person, sent where the provider
	// takes one. It is never a name or an address.
	Safety string
}

// Conn is one live voice connection. Every method may be called from any
// goroutine. Events is closed when the connection ends.
type Conn interface {
	// Append sends a frame of the person's audio.
	Append(pcm []byte) error
	// Speak says text aloud. Its audio arrives as Audio events with the
	// same id, and a Spoken event ends it.
	Speak(id, text string) error
	// Cancel stops speaking id at once. Its Spoken event still arrives.
	Cancel(id string) error
	Events() <-chan Event
	Close() error
}

// Kind is what an Event reports.
type Kind string

// Kinds of Event.
const (
	// Heard is a whole utterance, in Text, once the person stopped.
	Heard Kind = "heard"
	// SpeechStarted is the person starting to talk.
	SpeechStarted Kind = "speech_started"
	// Audio is a piece of what Speech says.
	Audio Kind = "audio"
	// Spoken ends Speech: it was said in full, or cancelled.
	Spoken Kind = "spoken"
	// Failed is a provider error. When Fatal, the connection is over.
	Failed Kind = "failed"
)

// Event is something a provider reports.
type Event struct {
	Kind   Kind
	Text   string
	Speech string
	Audio  []byte
	// Usage is what the event was billed, on Heard and Spoken.
	Usage Usage
	Err   error
	Fatal bool
}

// Usage is what a provider billed. Token counts are the provider's own.
type Usage struct {
	TextIn   int64 `json:"text_in"`
	AudioIn  int64 `json:"audio_in"`
	CachedIn int64 `json:"cached_in"`
	TextOut  int64 `json:"text_out"`
	AudioOut int64 `json:"audio_out"`
	// HeardMS is audio transcribed by a model billed by its length.
	HeardMS int64 `json:"heard_ms"`
	// TranscribeIn and TranscribeOut are a transcription billed by tokens.
	TranscribeIn  int64 `json:"transcribe_in"`
	TranscribeOut int64 `json:"transcribe_out"`
}

// Zero says nothing was billed.
func (u Usage) Zero() bool { return u == Usage{} }

// Price is what a provider charges, in micro-USD: per million tokens of
// each kind, and per hour of audio for a transcription billed by its length.
type Price struct {
	TextIn        int64 `json:"text_in_per_million"`
	AudioIn       int64 `json:"audio_in_per_million"`
	CachedIn      int64 `json:"cached_in_per_million"`
	TextOut       int64 `json:"text_out_per_million"`
	AudioOut      int64 `json:"audio_out_per_million"`
	HearPerHour   int64 `json:"hear_per_hour"`
	TranscribeIn  int64 `json:"transcribe_in_per_million"`
	TranscribeOut int64 `json:"transcribe_out_per_million"`
}

// MaxPrice bounds each rate: $1,000 a million tokens, or an hour.
const MaxPrice int64 = 1_000_000_000

// Valid says whether every rate is from zero to MaxPrice.
func (p Price) Valid() bool {
	for _, v := range []int64{p.TextIn, p.AudioIn, p.CachedIn, p.TextOut, p.AudioOut, p.HearPerHour, p.TranscribeIn, p.TranscribeOut} {
		if v < 0 || v > MaxPrice {
			return false
		}
	}
	return true
}

// Zero says nothing is priced.
func (p Price) Zero() bool { return p == Price{} }

// maxTokens bounds a count a provider reports, so a wrong answer cannot
// price one event at more than a billion tokens.
const maxTokens = 1_000_000_000

// maxHeardMS bounds a transcribed length a provider reports: an hour.
const maxHeardMS = 3_600_000

// Cost is what u costs at p, rounded up to a whole micro-USD. Cached input
// is part of TextIn and AudioIn as the provider counts them, so it is
// charged at the cached rate and the rest at the full one.
func (p Price) Cost(u Usage) int64 {
	c := func(n int64) int64 { return min(max(n, 0), maxTokens) }
	textIn, audioIn := c(u.TextIn), c(u.AudioIn)
	// The cached share comes off the text first: a provider's cache is
	// mostly the conversation's text.
	cached := min(c(u.CachedIn), textIn+audioIn)
	fromText := min(cached, textIn)
	textIn -= fromText
	audioIn -= cached - fromText
	perMillion := textIn*p.TextIn + audioIn*p.AudioIn + cached*p.CachedIn +
		c(u.TextOut)*p.TextOut + c(u.AudioOut)*p.AudioOut +
		c(u.TranscribeIn)*p.TranscribeIn + c(u.TranscribeOut)*p.TranscribeOut
	heard := min(max(u.HeardMS, 0), maxHeardMS) * p.HearPerHour
	return ceilDiv(perMillion, 1_000_000) + ceilDiv(heard, 3_600_000)
}

func ceilDiv(a, b int64) int64 {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// CheckFrame refuses a frame of audio a Conn does not take.
func CheckFrame(pcm []byte) error {
	if len(pcm) == 0 || len(pcm) > MaxFrame || len(pcm)%2 != 0 {
		return ErrFrame
	}
	return nil
}

// Clip bounds text to MaxSpeak runes.
func Clip(text string) string {
	if utf8.RuneCountInString(text) <= MaxSpeak {
		return text
	}
	n := 0
	for i := range text {
		if n == MaxSpeak {
			return text[:i]
		}
		n++
	}
	return text
}

// Fake is a Provider for tests. Each Open makes a FakeConn, kept in Conns.
type Fake struct {
	// Err, when set, is what Open returns.
	Err error
	// Hold keeps each Speak going until Finish or Cancel, so a test can talk
	// over it.
	Hold bool
	// SpeakUsage is billed by each Speak that ends.
	SpeakUsage Usage

	mu    sync.Mutex
	conns []*FakeConn
}

// Open makes a FakeConn.
func (f *Fake) Open(_ context.Context, o Options) (Conn, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	c := &FakeConn{opts: o, hold: f.Hold, usage: f.SpeakUsage, events: make(chan Event, 256), open: map[string]bool{}}
	f.mu.Lock()
	f.conns = append(f.conns, c)
	f.mu.Unlock()
	return c, nil
}

// Conns are the connections opened, in order.
func (f *Fake) Conns() []*FakeConn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*FakeConn(nil), f.conns...)
}

// FakeConn is one fake connection. A test says what the person said with
// Hear and Talk; Speak answers the text's own bytes as audio.
type FakeConn struct {
	opts  Options
	hold  bool
	usage Usage

	mu        sync.Mutex
	events    chan Event
	closed    bool
	appended  int
	spoken    []string
	cancelled []string
	open      map[string]bool
}

func (c *FakeConn) emit(e Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.events <- e
	}
}

// Hear reports that the person said text, billed as heardMS of audio.
func (c *FakeConn) Hear(text string, heardMS int64) {
	c.emit(Event{Kind: Heard, Text: text, Usage: Usage{HeardMS: heardMS}})
}

// Talk reports that the person started talking.
func (c *FakeConn) Talk() { c.emit(Event{Kind: SpeechStarted}) }

// Fail reports a provider error that ends the connection.
func (c *FakeConn) Fail(err error) { c.emit(Event{Kind: Failed, Err: err, Fatal: true}) }

// Append counts the audio.
func (c *FakeConn) Append(pcm []byte) error {
	if err := CheckFrame(pcm); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return ErrClosed
	}
	c.appended += len(pcm)
	return nil
}

// Speak answers text's bytes as audio, then ends, unless the fake holds.
func (c *FakeConn) Speak(id, text string) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	c.spoken = append(c.spoken, text)
	c.open[id] = true
	c.mu.Unlock()
	c.emit(Event{Kind: Audio, Speech: id, Audio: []byte(text)})
	if !c.hold {
		c.Finish(id)
	}
	return nil
}

// Finish ends speaking id, billed the fake's usage.
func (c *FakeConn) Finish(id string) {
	c.mu.Lock()
	was := c.open[id]
	delete(c.open, id)
	c.mu.Unlock()
	if was {
		c.emit(Event{Kind: Spoken, Speech: id, Usage: c.usage})
	}
}

// FinishAll ends everything being said, as a provider that has said it in full.
func (c *FakeConn) FinishAll() {
	c.mu.Lock()
	var ids []string
	for id := range c.open {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	for _, id := range ids {
		c.Finish(id)
	}
}

// Cancel ends speaking id, recorded.
func (c *FakeConn) Cancel(id string) error {
	c.mu.Lock()
	c.cancelled = append(c.cancelled, id)
	c.mu.Unlock()
	c.Finish(id)
	return nil
}

// Events are the fake's events.
func (c *FakeConn) Events() <-chan Event { return c.events }

// Close ends the connection.
func (c *FakeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.events)
	}
	return nil
}

// Appended is how many bytes of audio were sent.
func (c *FakeConn) Appended() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.appended
}

// Spoken is every text Speak was given, in order.
func (c *FakeConn) Spoken() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.spoken...)
}

// Cancelled is every id Cancel was given, in order.
func (c *FakeConn) Cancelled() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.cancelled...)
}

// Closed says Close was called.
func (c *FakeConn) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// Options are what the connection was opened with.
func (c *FakeConn) Options() Options { return c.opts }
