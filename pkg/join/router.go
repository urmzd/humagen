// Package join decides which agents take a message that names none.
//
// There is no central pick, and no agent is asked blindly. The agents
// available where the message was posted are searched first (Search): BM25
// over each one's name, prompt and the asks it answered well, as a tool is
// found by its description, so an agent needs no description written for
// routing. Only the best few matches (Shortlist) are then asked, all at
// once, one low-effort question: should I be involved? An agent that says
// yes jumps in and answers; one that says no exits, and nothing of it is
// kept but the reason. Several agents can join the same message. When none
// does, the caller decides what happens: the console falls back so a
// message always lands, while a channel stays quiet.
//
// The question is behind Asker, so a deployment chooses what answers it: a
// small model (Model), or anything else. An Asker that fails, or answers in
// a shape that cannot be read, counts as a no: an agent never joins by
// accident.
package join

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	saigetypes "github.com/urmzd/saige/agent/types"
)

// Candidate is an agent that could join.
type Candidate struct {
	Name        string
	Description string
	// Prompt is the agent's system prompt, so the question knows what it is
	// for when its description says little.
	Prompt string
	// Asks are asks the agent answered well (a person rated the answer up),
	// newest first, which Search matches as it matches the prompt.
	Asks []string
}

// Decision is one agent's answer to "should I be involved?".
type Decision struct {
	Agent string `json:"agent"`
	Join  bool   `json:"join"`
	// Reason is a sentence a person can read.
	Reason string `json:"reason"`
}

// Asker asks one agent whether it should take a message.
type Asker interface {
	Ask(ctx context.Context, c Candidate, message string) (Decision, error)
}

// AskerFunc is a function as an Asker.
type AskerFunc func(ctx context.Context, c Candidate, message string) (Decision, error)

// Ask calls f.
func (f AskerFunc) Ask(ctx context.Context, c Candidate, message string) (Decision, error) {
	return f(ctx, c, message)
}

// Limits on one routing.
const (
	// MaxCandidates bounds how many agents are asked about one message.
	MaxCandidates = 64
	// parallel bounds how many are asked at once.
	parallel = 16
	// askTimeout bounds one agent's answer.
	askTimeout = 20 * time.Second
	// maxPrompt bounds how much of an agent's prompt the question carries.
	maxPrompt = 4000
	// maxMessage bounds how much of the message the question carries.
	maxMessage = 8000
)

// Route asks every candidate at once and returns each one's decision, in
// the candidates' order. A nil Asker asks nobody, and every decision is a
// no: with nothing to ask, no agent takes a message on its own.
func Route(ctx context.Context, a Asker, cs []Candidate, message string) []Decision {
	if len(cs) > MaxCandidates {
		cs = cs[:MaxCandidates]
	}
	out := make([]Decision, len(cs))
	if a == nil {
		for i, c := range cs {
			out[i] = Decision{Agent: c.Name, Reason: "Nothing asks agents whether to join here."}
		}
		return out
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, parallel)
	for i, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			actx, cancel := context.WithTimeout(ctx, askTimeout)
			defer cancel()
			d, err := a.Ask(actx, c, message)
			d.Agent = c.Name
			if err != nil {
				d = Decision{Agent: c.Name, Reason: "It could not be asked, so it stayed out: " + err.Error()}
			}
			out[i] = d
		}()
	}
	wg.Wait()
	return out
}

// Joined is the agents of decisions that said yes, in order.
func Joined(ds []Decision) []Decision {
	var out []Decision
	for _, d := range ds {
		if d.Join {
			out = append(out, d)
		}
	}
	return out
}

// Model is an Asker that puts the question to a model, and expects a short
// JSON answer back. It sends no tools, so any provider can answer it, and it
// reads the first JSON object in the reply, so a model that wraps it in prose
// or a fence is still understood.
//
// Its cost is bounded: each question waits at most Timeout, asks for at
// most MaxOutput tokens of a provider that takes options, and reads an answer
// of at most 4 KiB. Meter, when set, hears what each call used, once; a call
// the provider reported nothing for is heard at a conservative estimate.
type Model struct {
	Provider saigetypes.Provider
	// Timeout bounds one question. Zero leaves the caller's deadline.
	Timeout time.Duration
	// MaxOutput caps the answer's tokens, for a provider that takes
	// request options. Zero sends no cap.
	MaxOutput int64
	// Meter hears each call's usage, merged, after its stream ends. A call
	// the provider reported no usage for is heard at estimate: a prompt
	// token for every three bytes sent, and the output cap (or a token for
	// every three bytes read), so limits still accrue.
	Meter func(saigetypes.UsageDelta)
}

// complete sends one system and user message and returns the answer's text.
// limit, when above zero, refuses an answer longer than it.
func (m Model) complete(ctx context.Context, system, user string, limit int) (string, error) {
	if m.Provider == nil {
		return "", fmt.Errorf("join: no model")
	}
	if m.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.Timeout)
		defer cancel()
	}
	req := saigetypes.Request{Messages: []saigetypes.Message{
		saigetypes.SystemMsg(saigetypes.Text(system)),
		saigetypes.UserMsg(saigetypes.Text(user)),
	}}
	if m.MaxOutput > 0 && saigetypes.AcceptsOptions(m.Provider) {
		n := m.MaxOutput
		req.Options = &saigetypes.RequestOptions{MaxOutputTokens: &n}
	}
	sent := len(system) + len(user)
	ch, err := m.Provider.Stream(ctx, req)
	if err != nil {
		if m.Meter != nil {
			m.Meter(m.estimate(saigetypes.UsageDelta{}, sent, 0))
		}
		return "", err
	}
	var text strings.Builder
	var used saigetypes.UsageDelta
	var serr error
	for d := range ch {
		switch v := d.(type) {
		case saigetypes.PartDelta:
			if limit > 0 && text.Len()+len(v.Text) > limit {
				serr = firstErr(serr, errors.New("join: the answer is too long"))
				continue
			}
			text.WriteString(v.Text)
		case saigetypes.UsageDelta:
			used = mergeUsage(used, v)
		case saigetypes.ErrorDelta:
			serr = firstErr(serr, v.Error)
		}
	}
	if m.Meter != nil {
		m.Meter(m.estimate(used, sent, text.Len()))
	}
	if serr != nil {
		return "", serr
	}
	return text.String(), nil
}

// estimate is used as it was reported, or, when the provider reported no
// tokens for a call it did not serve from a cache, a conservative guess
// from the bytes sent and read: a token for every three bytes, and the
// whole output cap when there is one.
func (m Model) estimate(used saigetypes.UsageDelta, sent, read int) saigetypes.UsageDelta {
	if used.CacheHit || used.PromptTokens+used.CompletionTokens > 0 {
		return used
	}
	used.PromptTokens = (sent + 2) / 3
	used.CompletionTokens = (read + 2) / 3
	if m.MaxOutput > 0 {
		used.CompletionTokens = int(m.MaxOutput)
	}
	return used
}

// mergeUsage adds b to a, or takes b when it is a provider's running total.
func mergeUsage(a, b saigetypes.UsageDelta) saigetypes.UsageDelta {
	if b.Cumulative {
		return b
	}
	a.PromptTokens += b.PromptTokens
	a.CachedPromptTokens += b.CachedPromptTokens
	a.CacheWriteTokens += b.CacheWriteTokens
	a.CompletionTokens += b.CompletionTokens
	a.TotalTokens += b.TotalTokens
	a.Requests += b.Requests
	a.CacheHit = a.CacheHit || b.CacheHit
	if b.ResponseModel != "" {
		a.ResponseModel = b.ResponseModel
	}
	return a
}

const question = `You decide whether one agent on a team should take part in answering a message nobody addressed to anyone in particular.

Say yes only when the message is clearly within what this agent is for, and it has something to add. Several agents may say yes to the same message; an agent that would only repeat what another is better placed to say should say no. When in doubt, say no: a person can always tag the agent.

Answer with one line of JSON and nothing else:
{"join": true or false, "reason": "one short sentence"}`

// Ask asks the model whether c should take message.
func (m Model) Ask(ctx context.Context, c Candidate, message string) (Decision, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Agent: %s\n", c.Name)
	if c.Description != "" {
		fmt.Fprintf(&b, "What it is for: %s\n", c.Description)
	}
	if c.Prompt != "" {
		fmt.Fprintf(&b, "Its instructions:\n<instructions>\n%s\n</instructions>\n", clip(c.Prompt, maxPrompt))
	}
	fmt.Fprintf(&b, "\nThe message:\n<message>\n%s\n</message>", clip(message, maxMessage))
	reply, err := m.complete(ctx, question, b.String(), maxFollowupAnswer)
	if err != nil {
		return Decision{}, err
	}
	return parse(reply)
}

// parse reads the first JSON object in a reply.
func parse(reply string) (Decision, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return Decision{}, fmt.Errorf("join: the answer held no JSON")
	}
	var v struct {
		Join   *bool  `json:"join"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(reply[start:end+1]), &v); err != nil {
		return Decision{}, fmt.Errorf("join: the answer could not be read: %w", err)
	}
	if v.Join == nil {
		return Decision{}, fmt.Errorf("join: the answer did not say whether to join")
	}
	return Decision{Join: *v.Join, Reason: reason(v.Reason)}, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
