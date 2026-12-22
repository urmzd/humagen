package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/realtime"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/threads"
)

// Live voice in a console session: the person's audio is streamed through
// this server to a realtime provider, the workspace's own or the deployment's, which says when they
// start talking and what they said. Each utterance is posted in the session
// as the person's own message, marked spoken, through the same path a typed
// message takes (postSession), so the session's agent answers it with its
// own routing, tools, approvals and history. The answer is read from the
// run, never from the client, and spoken a few sentences at a time as it is
// written (nextSpoken). Talking over it cancels the speech at once (barge-in);
// the written answer stays in the session.
//
// The provider's key never leaves the server. A live conversation is bounded
// in time and in cost, every response and transcription is counted in the
// usage ledger and on the session's voice usage, and a spend limit reached
// over the session ends it.

// Live is the deployment's realtime voice provider and its bounds. The zero
// value is off.
type Live struct {
	Provider realtime.Provider
	// Label names the provider and model, for usage and logs.
	Label string
	Price realtime.Price
	// Language is what people are expected to speak; empty lets the
	// provider tell.
	Language string
	// MaxDuration and MaxMicros bound one live conversation; MaxLive the
	// live conversations one workspace has open in this process.
	MaxDuration time.Duration
	MaxMicros   int64
	MaxLive     int
}

// On says live voice is set up.
func (l Live) On() bool { return l.Provider != nil }

// LiveBuild builds the realtime provider a workspace's voice provider talks
// live over. Nil in Config is OpenAI's.
type LiveBuild func(c realtime.OpenAIConfig) (realtime.Provider, error)

func buildLive(c realtime.OpenAIConfig) (realtime.Provider, error) { return realtime.NewOpenAI(c) }

// liveFor is what tenant's live conversations run on: its own voice provider
// when that has live voice, else the deployment's realtime provider. The zero
// value is off.
func (p *Platform) liveFor(tenant string) Live {
	if !p.VoiceOn(tenant) {
		return Live{}
	}
	v, ok := p.VoiceProvider(tenant)
	if !ok || !v.Live || !hasLive(v.Kind) {
		return p.cfg.Live
	}
	build := p.cfg.LiveBuild
	if build == nil {
		build = buildLive
	}
	voice := v.Voice
	if !realtime.OpenAIHasVoice(voice) {
		voice = realtime.OpenAIVoice // a voice only recorded speech has
	}
	provider, err := build(realtime.OpenAIConfig{Voice: voice, Key: p.voiceKey(tenant, v)})
	if err != nil {
		p.log.Warn("platform: live voice could not be built", "tenant", tenant, "error", err)
		return Live{}
	}
	var bounds spec.RealtimeVoice // the defaults a deployment's own has
	return Live{
		Provider: provider, Label: v.Kind + "/" + realtime.OpenAIModel, Price: realtime.OpenAIPrice,
		MaxDuration: bounds.Duration(), MaxMicros: bounds.CostMicros(), MaxLive: bounds.Live(),
	}
}

// Errors opening a live conversation.
var (
	// ErrLiveOff is a workspace with no realtime provider: voice in a session
	// is one message at a time.
	ErrLiveOff = errors.New("platform: live voice is off: no voice provider here has it on")
	// ErrLiveBusy is a workspace with as many live conversations open as
	// it may have.
	ErrLiveBusy = errors.New("platform: live voice: the workspace has as many live conversations open as it may")
)

// Bounds a live conversation keeps.
const (
	// liveTick is how often an answer being written is read for more to say.
	liveTick = 200 * time.Millisecond
	// liveWait bounds how long a message waits for the run that answers it.
	liveWait = 2 * time.Minute
	// liveRate bounds the audio a client sends: twice real time.
	liveRate = 2 * realtime.BytesPerSecond
)

// LiveState is what a live conversation is doing.
type LiveState string

// States of a live conversation.
const (
	LiveListening LiveState = "listening"
	LiveHearing   LiveState = "hearing"
	LiveThinking  LiveState = "thinking"
	LiveSpeaking  LiveState = "speaking"
	// LiveWaiting is an answer parked on a person: an approval or a
	// question, answered in the session.
	LiveWaiting LiveState = "waiting"
)

// LiveEnd is why a live conversation ended.
type LiveEnd string

// Reasons a live conversation ends.
const (
	LiveClosed     LiveEnd = "closed"
	LiveTimeLimit  LiveEnd = "time_limit"
	LiveCostLimit  LiveEnd = "cost_limit"
	LiveSpendLimit LiveEnd = "spend_limit"
	LiveProvider   LiveEnd = "provider"
)

// LiveOut is one thing a live conversation tells the client. Audio is sent
// as its own bytes, never as JSON.
type LiveOut struct {
	// Type is ready, state, heard, said, audio, interrupted, usage, problem
	// or ended.
	Type  string    `json:"type"`
	State LiveState `json:"state,omitempty"`
	// Text is what was heard or is being said, or a problem.
	Text string `json:"text,omitempty"`
	// Message is the message heard words were posted as; Run the run whose
	// answer is said.
	Message string  `json:"message,omitempty"`
	Run     string  `json:"run,omitempty"`
	Reason  LiveEnd `json:"reason,omitempty"`
	// MaxSeconds and MaxMicros are the conversation's bounds, on ready;
	// Micros what it has spent, on usage.
	MaxSeconds int    `json:"max_seconds,omitempty"`
	MaxMicros  int64  `json:"max_cost_micros,omitempty"`
	Micros     int64  `json:"cost_micros,omitempty"`
	Audio      []byte `json:"-"`
}

// liveCount counts each workspace's live conversations in this process.
type liveCount struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *liveCount) take(tenant string, most int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	if c.n[tenant] >= most {
		return false
	}
	c.n[tenant]++
	return true
}

func (c *liveCount) full(tenant string, most int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[tenant] >= most
}

func (c *liveCount) give(tenant string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[tenant] > 0 {
		c.n[tenant]--
	}
}

// LiveVoice is one live conversation in a session.
type LiveVoice struct {
	p    *Platform
	who  auth.Principal
	th   threads.Thread
	cfg  Live
	conn realtime.Conn
	ctl  chan string

	mu      sync.Mutex
	allowed float64
	last    time.Time
	closed  bool
}

// OpenLive opens a live conversation in a session the person can see and
// post in. It is refused when the server has no realtime provider, when a
// spend limit over the session is reached, and when the workspace has as
// many open as it may.
func (p *Platform) OpenLive(ctx context.Context, who auth.Principal, id string) (*LiveVoice, error) {
	cfg := p.liveFor(who.Tenant)
	th, err := p.checkLive(ctx, who, id)
	if err != nil {
		return nil, err
	}
	if !p.liveOpen.take(who.Tenant, max(cfg.MaxLive, 1)) {
		return nil, ErrLiveBusy
	}
	conn, err := cfg.Provider.Open(ctx, realtime.Options{Language: cfg.Language, Safety: safetyID(who)})
	if err != nil {
		p.liveOpen.give(who.Tenant)
		if !errors.Is(err, realtime.ErrUnavailable) {
			err = fmt.Errorf("%w: %w", realtime.ErrUnavailable, err)
		}
		return nil, err
	}
	return &LiveVoice{p: p, who: who, th: th, cfg: cfg, conn: conn, ctl: make(chan string, 8), allowed: liveRate, last: p.now()}, nil
}

// CheckLive says whether OpenLive would open a live conversation in a
// session now, without opening one: the console asks before it opens the
// microphone, so a refusal is said plainly.
func (p *Platform) CheckLive(ctx context.Context, who auth.Principal, id string) error {
	if _, err := p.checkLive(ctx, who, id); err != nil {
		return err
	}
	if p.liveOpen.full(who.Tenant, max(p.liveFor(who.Tenant).MaxLive, 1)) {
		return ErrLiveBusy
	}
	return nil
}

func (p *Platform) checkLive(ctx context.Context, who auth.Principal, id string) (threads.Thread, error) {
	if !p.liveFor(who.Tenant).On() {
		return threads.Thread{}, ErrLiveOff
	}
	if !who.Can(auth.RunsWrite) {
		return threads.Thread{}, fmt.Errorf("%w: live voice posts messages, which needs %s", auth.ErrForbidden, auth.RunsWrite)
	}
	th, err := p.SessionRecord(ctx, who, id)
	if err != nil {
		return threads.Thread{}, err
	}
	if err := p.speechAllowed(who.Tenant, th.Project, th.Answering()); err != nil {
		return threads.Thread{}, err
	}
	return th, nil
}

// PublicURL is the console's configured address, empty when none is set.
func (p *Platform) PublicURL() string { return p.cfg.PublicURL }

// safetyID is a stable id of a person a provider can tell apart from others
// by, which names nobody.
func safetyID(who auth.Principal) string {
	sum := sha256.Sum256([]byte(who.Tenant + "\x00" + who.Subject))
	return hex.EncodeToString(sum[:16])
}

// Audio sends a frame of the person's audio, 16-bit PCM at 24 kHz. A frame
// past twice real time is dropped.
func (l *LiveVoice) Audio(pcm []byte) error {
	if err := realtime.CheckFrame(pcm); err != nil {
		return err
	}
	l.mu.Lock()
	now := l.p.now()
	l.allowed = min(l.allowed+now.Sub(l.last).Seconds()*liveRate, liveRate)
	l.last = now
	over := l.allowed < float64(len(pcm))
	if !over {
		l.allowed -= float64(len(pcm))
	}
	l.mu.Unlock()
	if over {
		return nil
	}
	return l.conn.Append(pcm)
}

// Interrupt stops what is being said, as talking over it does.
func (l *LiveVoice) Interrupt() { l.control("interrupt") }

// End ends the conversation.
func (l *LiveVoice) End() { l.control("end") }

func (l *LiveVoice) control(c string) {
	select {
	case l.ctl <- c:
	default:
	}
}

// Close lets the provider go. It is safe to call more than once.
func (l *LiveVoice) Close() {
	l.mu.Lock()
	closed := l.closed
	l.closed = true
	l.mu.Unlock()
	if closed {
		return
	}
	_ = l.conn.Close()
	l.p.liveOpen.give(l.who.Tenant)
}

// live is a Run's own state.
type live struct {
	*LiveVoice
	send     func(LiveOut) error
	state    LiveState
	follow   string
	from     int
	awaiting string
	since    time.Time
	speaking string
	chars    map[string]int
	seq      int
	micros   int64
}

// Run carries the conversation until it ends, telling the client through
// send, and says why it ended. A send that fails ends it as closed.
func (l *LiveVoice) Run(ctx context.Context, send func(LiveOut) error) LiveEnd {
	r := &live{LiveVoice: l, send: send, chars: map[string]int{}}
	end := r.run(ctx)
	if end != LiveClosed {
		_ = send(LiveOut{Type: "ended", Reason: end})
	}
	return end
}

func (r *live) run(ctx context.Context) LiveEnd {
	limit := time.NewTimer(r.cfg.MaxDuration)
	defer limit.Stop()
	tick := time.NewTicker(liveTick)
	defer tick.Stop()
	if r.send(LiveOut{Type: "ready", MaxSeconds: int(r.cfg.MaxDuration / time.Second), MaxMicros: r.cfg.MaxMicros}) != nil {
		return LiveClosed
	}
	if !r.set(LiveListening) {
		return LiveClosed
	}
	events := r.conn.Events()
	for {
		select {
		case <-ctx.Done():
			return LiveClosed
		case <-limit.C:
			return LiveTimeLimit
		case c := <-r.ctl:
			switch c {
			case "end":
				return LiveClosed
			case "interrupt":
				if !r.interrupt() {
					return LiveClosed
				}
			}
		case ev, ok := <-events:
			if !ok {
				return LiveProvider
			}
			if end, over := r.handle(ctx, ev); over {
				return end
			}
		case <-tick.C:
			if !r.next() {
				return LiveClosed
			}
		}
	}
}

// set says the state when it changes.
func (r *live) set(s LiveState) bool {
	if s == r.state {
		return true
	}
	r.state = s
	return r.send(LiveOut{Type: "state", State: s}) == nil
}

// interrupt stops what is being said. The answer is no longer followed; it
// stays written in the session.
func (r *live) interrupt() bool {
	if r.speaking == "" && r.follow == "" {
		return true
	}
	if r.speaking != "" {
		_ = r.conn.Cancel(r.speaking)
		r.speaking = ""
	}
	r.follow = ""
	return r.send(LiveOut{Type: "interrupted"}) == nil
}

// handle takes one provider event. over is a conversation that ends.
func (r *live) handle(ctx context.Context, ev realtime.Event) (LiveEnd, bool) {
	gone := func(ok bool) (LiveEnd, bool) {
		if !ok {
			return LiveClosed, true
		}
		return "", false
	}
	switch ev.Kind {
	case realtime.SpeechStarted:
		// Talking over the agent stops it at once: what is being said, and
		// what of the answer is still to be said.
		if r.speaking != "" || r.follow != "" {
			if !r.interrupt() {
				return LiveClosed, true
			}
		}
		return gone(r.set(LiveHearing))
	case realtime.Heard:
		if end, over := r.meter(ev.Usage, 0); over {
			return end, true
		}
		return gone(r.heard(ctx, ev.Text))
	case realtime.Audio:
		if ev.Speech != "" && ev.Speech == r.speaking {
			return gone(r.send(LiveOut{Type: "audio", Audio: ev.Audio}) == nil)
		}
	case realtime.Spoken:
		chars := r.chars[ev.Speech]
		delete(r.chars, ev.Speech)
		if ev.Speech != "" && ev.Speech == r.speaking {
			r.speaking = ""
		}
		return r.meter(ev.Usage, chars)
	case realtime.Failed:
		if ev.Fatal {
			r.p.log.Warn("platform: live voice provider ended", "tenant", r.who.Tenant, "provider", r.cfg.Label, "error", ev.Err)
			return LiveProvider, true
		}
		r.p.log.Warn("platform: live voice provider", "tenant", r.who.Tenant, "provider", r.cfg.Label, "error", ev.Err)
	}
	return "", false
}

// heard posts what the person said as their message, and awaits its answer.
// The answer to the newest message is the one read aloud; an older one
// stays written in the session.
func (r *live) heard(ctx context.Context, text string) bool {
	text = strings.TrimSpace(clipRunes(text, threads.MaxText))
	if text == "" {
		return r.set(r.idle())
	}
	posted, err := r.post(ctx, text)
	if err != nil {
		r.p.log.Info("platform: live voice could not post what was heard", "tenant", r.who.Tenant, "session", r.th.ID, "error", err)
		if r.send(LiveOut{Type: "problem", Text: liveProblem(err)}) != nil {
			return false
		}
		return r.set(r.idle())
	}
	if r.send(LiveOut{Type: "heard", Text: text, Message: posted.Message.ID}) != nil {
		return false
	}
	if r.speaking != "" {
		_ = r.conn.Cancel(r.speaking)
		r.speaking = ""
	}
	r.follow, r.from, r.awaiting = "", 0, ""
	for _, run := range posted.Runs {
		if run.Parent == "" {
			r.follow = run.ID
			break
		}
	}
	if r.follow == "" && posted.Message.ID != "" {
		r.awaiting, r.since = posted.Message.ID, r.p.now()
	}
	if r.follow == "" && r.awaiting == "" {
		// Nobody answers the message: only people were tagged.
		return r.set(LiveListening)
	}
	return r.set(LiveThinking)
}

// post posts what was heard as the person's message, audited as a message
// posted through the API is logged: a WebSocket's messages pass no route of
// their own.
func (r *live) post(ctx context.Context, text string) (Posted, error) {
	if r.p.Audit == nil {
		return r.p.postSession(ctx, r.who, r.th.ID, MessageInput{Text: text, Spoken: true}, SessionMessageOptions{})
	}
	attempt, err := r.p.BeginAudit(r.who, audit.Change{
		Route: "GET /api/sessions/{id}/voice/live", Rule: string(auth.RunsWrite),
		Action: "session.voice.message", Resource: "session", ID: r.th.ID, Scope: "project",
		Project: r.th.Project, Thread: r.th.ID, Agent: r.th.Answering(),
		After: map[string]string{"chars": fmt.Sprint(utf8.RuneCountInString(text))},
	})
	if err != nil {
		return Posted{}, err
	}
	posted, err := r.p.postSession(ctx, r.who, r.th.ID, MessageInput{Text: text, Spoken: true}, SessionMessageOptions{})
	if ferr := attempt.Finish(err); ferr != nil {
		r.p.LogAuditCompletionFailure(ferr)
	}
	r.p.log.Info("platform: live voice posted a message", "subject", r.who.Subject, "tenant", r.who.Tenant, "session", r.th.ID, "message", posted.Message.ID)
	return posted, err
}

// liveProblem is why a message could not be posted, said to its author.
func liveProblem(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, "platform: "); i >= 0 {
		msg = msg[i+len("platform: "):]
	}
	return clipRunes("What you said could not be sent: "+msg, 240)
}

// idle is the state with nothing to say and nothing awaited.
func (r *live) idle() LiveState {
	if r.follow != "" || r.awaiting != "" {
		return LiveThinking
	}
	return LiveListening
}

// next reads more of the answer followed, and says it when a whole part is
// written and nothing else is being said.
func (r *live) next() bool {
	tenant := r.who.Tenant
	if r.awaiting != "" && r.follow == "" {
		r.follow = r.answering(r.awaiting)
		if r.follow != "" {
			r.awaiting, r.from = "", 0
		} else if r.p.now().Sub(r.since) > liveWait {
			r.awaiting = ""
			return r.set(LiveListening)
		}
	}
	if r.follow == "" || r.speaking != "" {
		return true
	}
	run, err := r.p.Runs.Get(tenant, r.follow)
	if err != nil {
		return true
	}
	answer, final, err := r.p.answerSoFar(tenant, run)
	if err != nil {
		return true
	}
	say, next, done := nextSpoken(answer, r.from, final)
	switch {
	case say != "":
		r.seq++
		id := fmt.Sprintf("s%d", r.seq)
		if err := r.conn.Speak(id, say); err != nil {
			r.p.log.Warn("platform: live voice could not speak", "tenant", tenant, "error", err)
			r.follow = ""
			return r.set(LiveListening)
		}
		r.speaking, r.from = id, next
		r.chars[id] = utf8.RuneCountInString(say)
		if r.send(LiveOut{Type: "said", Text: say, Run: run.ID}) != nil {
			return false
		}
		return r.set(LiveSpeaking)
	case done:
		r.follow = ""
		if run.Status == runs.Failed && strings.TrimSpace(answer) == "" {
			if r.send(LiveOut{Type: "problem", Text: "The agent could not answer. The session says why."}) != nil {
				return false
			}
		}
		return r.set(LiveListening)
	case run.Status == runs.Parked:
		return r.set(LiveWaiting)
	}
	r.from = next
	return r.set(LiveThinking)
}

// answering is the run that answers a message of the session, once one has
// started: a follow-up waits its turn, as a typed one does.
func (r *live) answering(message string) string {
	rr, err := r.p.Runs.Conversation(r.who.Tenant, r.th.ID)
	if err != nil {
		return ""
	}
	for _, run := range rr {
		if run.Parent == "" && (run.Message == message || run.Prev == message) {
			return run.ID
		}
	}
	return ""
}

// meter counts what an event was billed: in the usage ledger, toward the
// session's project, its agent and the workspace, and on the session's
// voice usage. It ends the conversation past its own cost bound, or once a
// spend limit over the session is reached.
func (r *live) meter(u realtime.Usage, chars int) (LiveEnd, bool) {
	if u.Zero() {
		return "", false
	}
	cost := r.cfg.Price.Cost(u)
	unpriced := cost == 0 && r.cfg.Price.Zero()
	r.p.meterSpeech(speechUse{tenant: r.who.Tenant, project: r.th.Project, agent: r.th.Answering(), label: r.cfg.Label, micros: cost, unpriced: unpriced})
	r.p.addVoiceUsage(r.who.Tenant, r.th.ID, VoiceUsage{HeardMS: max(u.HeardMS, 0), SpokenChars: int64(chars), Micros: cost, Calls: 1, Unpriced: unpricedIf(unpriced)})
	r.micros += cost
	if r.send(LiveOut{Type: "usage", Micros: r.micros}) != nil {
		return LiveClosed, true
	}
	if r.cfg.MaxMicros > 0 && r.micros >= r.cfg.MaxMicros {
		return LiveCostLimit, true
	}
	if err := r.p.speechAllowed(r.who.Tenant, r.th.Project, r.th.Answering()); err != nil {
		return LiveSpendLimit, true
	}
	return "", false
}
