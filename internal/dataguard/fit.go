package dataguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/provider/wrapper"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
)

// Fit returns p sending each request in a form the guard can inspect, and
// within its limit (MaxBytes), instead of failing the run on a refusal no
// model could pass:
//
//   - Media the guard cannot inspect (images, audio, video, documents,
//     files and data URLs) is replaced by a short note, wherever it is: a
//     tool's result, such as a browser screenshot, a person's attachment,
//     or a model's own output.
//   - A request that would be over the limit is cut before it is sent, the
//     way a compaction would shorten it, but without a model call: older
//     tool results first, then older messages and the arguments of earlier
//     tool calls, and the newest tool results last, each oldest first. The
//     system prompt, the tools, the newest message a person wrote and the
//     model's reasoning are never cut. Each cut leaves a note saying so.
//   - The request is measured as the Humagen SDK holds it, not as each
//     provider encodes it, so a margin is left. When the transport still
//     measures it over the limit, it is cut further by as much as it was
//     over and sent again, at most fitAttempts times in all.
//   - A request still over the limit fails with an error the fallback chain
//     does not pass on: every model meets the same limit.
//
// Nothing here weakens the guard: every request is still inspected whole.
// The cuts are a pure function of the request, so a replayed turn sends
// the same bytes.
func Fit(p sdktypes.Provider) sdktypes.Provider {
	f := &fitted{}
	f.Base = wrapper.NewBase(p, Fit)
	return f
}

type fitted struct{ wrapper.Base }

const (
	// fitMargin is the room left for what a provider's wire form adds to
	// the measured request: the model, its settings and each block's
	// markup.
	fitMargin = 6 << 10
	// fitSlack is how much further under the limit a request is cut after
	// the transport measured it over.
	fitSlack = 1 << 10
	// fitAttempts is how many times one request is fitted and sent.
	fitAttempts = 3
)

// Stream implements sdktypes.Provider.
func (f *fitted) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	budget := MaxBytes - fitMargin
	for attempt := 1; ; attempt++ {
		sent, cut := fitRequest(req, budget)
		out, err := f.Base.Stream(ctx, sent)
		if err == nil {
			var first sdktypes.Delta
			var open bool
			if first, open, err = firstDelta(ctx, out); err != nil {
				return nil, err
			}
			e, failed := first.(sdktypes.ErrorDelta)
			if !failed || !IsSize(e.Error) {
				return replay(ctx, first, open, out), nil
			}
			err = e.Error
		}
		if !IsSize(err) {
			return nil, err
		}
		var over *Refusal
		if attempt < fitAttempts && !cut.exhausted && errors.As(err, &over) && over.Size > MaxBytes {
			// The wire was over by as much as the measured request must
			// shrink.
			budget = cut.size - (over.Size - MaxBytes) - fitSlack
			if budget > 0 {
				continue
			}
		}
		return nil, &sizeStop{err: err, cut: cut.any}
	}
}

// firstDelta waits for the stream's first delta. open is false for a
// stream that closed without one.
func firstDelta(ctx context.Context, in <-chan sdktypes.Delta) (d sdktypes.Delta, open bool, err error) {
	select {
	case d, open = <-in:
		return d, open, nil
	case <-ctx.Done():
		go drain(in)
		return nil, false, ctx.Err()
	}
}

// replay is the stream that first came from: first, then the rest of in.
func replay(ctx context.Context, first sdktypes.Delta, open bool, in <-chan sdktypes.Delta) <-chan sdktypes.Delta {
	out := make(chan sdktypes.Delta)
	go func() {
		defer close(out)
		if !open {
			return
		}
		for d := first; ; {
			select {
			case out <- d:
			case <-ctx.Done():
				drain(in)
				return
			}
			var ok bool
			if d, ok = <-in; !ok {
				return
			}
		}
	}()
	return out
}

func drain(in <-chan sdktypes.Delta) {
	for range in {
	}
}

// sizeStop is a request still over the limit after it was cut. Its kind is
// an invalid request, which the Humagen SDK's fallback rule never passes to
// the next model (fallback.DefaultFallbackOn): that model would be refused
// the same. Its text is the refusal's, so the person reads the reason.
type sizeStop struct {
	err error
	cut bool
}

func (e *sizeStop) Error() string {
	if e.cut {
		return e.err.Error() + ", even with older tool results and messages shortened; start a new conversation or ask for less at once"
	}
	return e.err.Error() + "; start a new conversation or ask for less at once"
}

func (e *sizeStop) Unwrap() error { return e.err }

// ErrorKind implements sdktypes.KindReporter.
func (e *sizeStop) ErrorKind() sdktypes.ErrorKind { return sdktypes.ErrorKindInvalidRequest }

// fitResult says what fitRequest did.
type fitResult struct {
	// any is true when anything was cut.
	any bool
	// exhausted is true when the request is still over the budget with
	// everything that may be cut removed: a lower budget cuts nothing more.
	exhausted bool
	// size is the request's measured size as fitted.
	size int
}

// Spot ranks: the order in which parts of a request are cut.
const (
	rankOldResult = iota
	rankOldMessage
	rankNewResult
)

// spot is one part of the request that may be cut.
type spot struct {
	msg, part int
	rank      int
}

// fitRequest is req with its media replaced by notes and, when it measures
// over budget bytes, cut to fit it (see Fit).
func fitRequest(req sdktypes.Request, budget int) (sdktypes.Request, fitResult) {
	msgs := req.Messages.All()
	for i, m := range msgs {
		msgs[i] = withoutMedia(m)
	}
	var res fitResult
	need := requestSize(msgs, req) - budget
	if need > 0 {
		res.any = true
		for _, s := range spots(msgs) {
			if need <= 0 {
				break
			}
			need -= shrink(msgs, s, need)
		}
		res.exhausted = need > 0
	}
	res.size = budget + need
	req.Messages = sdktypes.ForModel(msgs)
	return req, res
}

// requestSize is how many bytes msgs, req's tools and req's schema take as
// JSON: close to, and a little under, what any provider sends for them.
func requestSize(msgs []sdktypes.Message, req sdktypes.Request) int {
	raw, err := json.Marshal(struct {
		Messages []sdktypes.Message
		Tools    []sdktypes.ToolDef
		Schema   *sdktypes.ParameterSchema
	}{msgs, req.Tools, req.Schema})
	if err == nil {
		return len(raw)
	}
	// Every part the SDK defines encodes. Should one not, count the text.
	n := 0
	for _, m := range msgs {
		for _, p := range partsOf(m) {
			n += partSize(p)
		}
	}
	return n
}

// spots lists what may be cut, in the order it is cut: tool results before
// the newest, then older messages a person or the model wrote and the
// arguments of tool calls, then the newest tool results; oldest first in
// each. The system prompt, the newest message with a person's words and
// the model's reasoning are never listed.
func spots(msgs []sdktypes.Message) []spot {
	newestResults, ask := -1, -1
	for i, m := range msgs {
		if slices.ContainsFunc(partsOf(m), isToolResult) {
			newestResults = i
		}
		if u, ok := m.(sdktypes.UserMessage); ok && slices.ContainsFunc(u.Parts, func(p sdktypes.UserPart) bool { _, ok := p.(sdktypes.TextPart); return ok }) {
			ask = i
		}
	}
	var out []spot
	for i, m := range msgs {
		_, system := m.(sdktypes.SystemMessage)
		for j, p := range partsOf(m) {
			switch v := p.(type) {
			case sdktypes.ToolResultPart:
				rank := rankOldResult
				if i == newestResults {
					rank = rankNewResult
				}
				out = append(out, spot{i, j, rank})
			case sdktypes.TextPart:
				if !system && i != ask {
					out = append(out, spot{i, j, rankOldMessage})
				}
			case sdktypes.ToolCallPart:
				if len(v.Arguments) > 0 {
					out = append(out, spot{i, j, rankOldMessage})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b spot) int { return a.rank - b.rank })
	return out
}

func isToolResult(p sdktypes.Part) bool { _, ok := p.(sdktypes.ToolResultPart); return ok }

// guardLimit names the limit in the notes a model reads.
var guardLimit = fmt.Sprintf("the data guard's %d KiB limit", MaxBytes>>10)

// minKept is the least of a part worth keeping when it is cut: below it the
// part is removed whole.
const minKept = 512

// shrink cuts the part at s by about need bytes, or removes it whole, and
// returns how many bytes it saved. A tool result before the newest is
// always removed whole.
func shrink(msgs []sdktypes.Message, s spot, need int) int {
	p := partsOf(msgs[s.msg])[s.part]
	size := partSize(p)
	var next sdktypes.Part
	switch v := p.(type) {
	case sdktypes.ToolResultPart:
		text := v.Text()
		note := fmt.Sprintf("[Tool result removed to keep the request under %s: it was %d bytes. Call the tool again if you need it.]", guardLimit, len(text))
		if s.rank == rankNewResult {
			note = fmt.Sprintf("[Tool result removed: at %d bytes it does not fit %s with the rest of the request. Ask the tool for a smaller part.]", len(text), guardLimit)
		}
		if s.rank != rankOldResult {
			note = cutText(text, size-need, note)
		}
		v.Parts = []sdktypes.ToolOutputPart{sdktypes.Text(note)}
		next = v
	case sdktypes.TextPart:
		next = sdktypes.Text(cutText(v.Text, size-need, "[Earlier message removed to keep the request under "+guardLimit+".]"))
	case sdktypes.ToolCallPart:
		v.Arguments = cutArguments(v.Arguments, need)
		next = v
	default:
		return 0
	}
	saved := size - partSize(next)
	if saved <= 0 {
		return 0
	}
	setPart(msgs, s.msg, s.part, next)
	return saved
}

// cutText is text kept to about keep bytes as JSON, with a note where it
// was cut, or removed for whole when too little of it would be left.
func cutText(text string, keep int, removed string) string {
	quoted := quotedLen(text)
	cut := fmt.Sprintf("\n[%%d bytes cut here to keep the request under %s.]", guardLimit)
	keep -= quotedLen(cut) + 8
	if keep < minKept || quoted == 0 {
		return removed
	}
	// Escapes make JSON longer than the text: keep the same share of both.
	n := len(text) * keep / quoted
	if n >= len(text) {
		return text
	}
	head := strings.ToValidUTF8(text[:n], "")
	return head + fmt.Sprintf(cut, len(text)-len(head))
}

// cutArguments is args with its longest string values cut, longest first,
// until about need bytes are saved. Other values are kept, so the call
// keeps its shape.
func cutArguments(args map[string]any, need int) map[string]any {
	keys := make([]string, 0, len(args))
	for k, v := range args {
		if _, ok := v.(string); ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		if d := len(args[b].(string)) - len(args[a].(string)); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	for _, k := range keys {
		if need <= 0 {
			break
		}
		s := args[k].(string)
		before := quotedLen(s)
		kept := cutText(s, before-need, fmt.Sprintf("[%d bytes removed to keep the request under %s.]", len(s), guardLimit))
		if after := quotedLen(kept); after < before {
			out[k] = kept
			need -= before - after
		}
	}
	return out
}

// partSize is how many bytes a part's content takes as JSON.
func partSize(p sdktypes.Part) int {
	switch v := p.(type) {
	case sdktypes.TextPart:
		return quotedLen(v.Text)
	case sdktypes.JSONPart:
		return quotedLen(string(v.JSON))
	case sdktypes.ToolResultPart:
		n := 0
		for _, o := range v.Parts {
			n += partSize(o)
		}
		return n
	case sdktypes.ToolCallPart:
		raw, _ := json.Marshal(v.Arguments)
		return len(raw)
	default:
		raw, _ := json.Marshal(p)
		return len(raw)
	}
}

func quotedLen(s string) int {
	raw, _ := json.Marshal(s)
	return len(raw)
}

// partsOf is a message's parts.
func partsOf(m sdktypes.Message) []sdktypes.Part {
	var out []sdktypes.Part
	switch v := m.(type) {
	case sdktypes.SystemMessage:
		for _, p := range v.Parts {
			out = append(out, p)
		}
	case sdktypes.UserMessage:
		for _, p := range v.Parts {
			out = append(out, p)
		}
	case sdktypes.AssistantMessage:
		for _, p := range v.Parts {
			out = append(out, p)
		}
	}
	return out
}

// setPart replaces part j of message i, on a copy of its parts.
func setPart(msgs []sdktypes.Message, i, j int, p sdktypes.Part) {
	switch v := msgs[i].(type) {
	case sdktypes.SystemMessage:
		v.Parts = slices.Clone(v.Parts)
		v.Parts[j] = p.(sdktypes.SystemPart)
		msgs[i] = v
	case sdktypes.UserMessage:
		v.Parts = slices.Clone(v.Parts)
		v.Parts[j] = p.(sdktypes.UserPart)
		msgs[i] = v
	case sdktypes.AssistantMessage:
		v.Parts = slices.Clone(v.Parts)
		v.Parts[j] = p.(sdktypes.AssistantPart)
		msgs[i] = v
	}
}

// dataURL is media written inline in text, with its encoded bytes, as the
// guard finds it (DATA_URL in deploy/data-guard/chat.py).
var dataURL = regexp.MustCompile(`(?i)data:[^\s,]{0,128};base64,[A-Za-z0-9+/_=-]*`)

// withoutMedia is m with each media part, and each data URL in text a
// person, a tool or the model wrote, replaced by a note. The guard refuses
// any request that holds one, so sending it would fail the run. The system
// prompt and the model's reasoning are not changed.
func withoutMedia(m sdktypes.Message) sdktypes.Message {
	switch v := m.(type) {
	case sdktypes.SystemMessage:
		v.Parts = mapParts(v.Parts, func(p sdktypes.SystemPart) sdktypes.SystemPart {
			if r, ok := p.(sdktypes.ToolResultPart); ok {
				return resultWithoutMedia(r)
			}
			return p
		})
		return v
	case sdktypes.UserMessage:
		v.Parts = mapParts(v.Parts, func(p sdktypes.UserPart) sdktypes.UserPart {
			switch x := p.(type) {
			case sdktypes.ToolResultPart:
				return resultWithoutMedia(x)
			case sdktypes.TextPart:
				return textWithoutMedia(x)
			}
			if sdktypes.IsMedia(p) {
				return mediaNote(p)
			}
			return p
		})
		return v
	case sdktypes.AssistantMessage:
		v.Parts = mapParts(v.Parts, func(p sdktypes.AssistantPart) sdktypes.AssistantPart {
			if t, ok := p.(sdktypes.TextPart); ok {
				return textWithoutMedia(t)
			}
			if sdktypes.IsMedia(p) {
				return mediaNote(p)
			}
			return p
		})
		return v
	}
	return m
}

func resultWithoutMedia(r sdktypes.ToolResultPart) sdktypes.ToolResultPart {
	r.Parts = mapParts(r.Parts, func(p sdktypes.ToolOutputPart) sdktypes.ToolOutputPart {
		switch x := p.(type) {
		case sdktypes.TextPart:
			return textWithoutMedia(x)
		case sdktypes.JSONPart:
			// A data URL sits in a JSON string, and the note has no quote
			// or backslash, so the JSON stays valid.
			if dataURL.Match(x.JSON) {
				x.JSON = dataURL.ReplaceAll(x.JSON, []byte(dataURLNote))
			}
			return x
		}
		if sdktypes.IsMedia(p) {
			return mediaNote(p)
		}
		return p
	})
	return r
}

const dataURLNote = "[data URL omitted: the data guard cannot inspect embedded media]"

func textWithoutMedia(t sdktypes.TextPart) sdktypes.TextPart {
	if dataURL.MatchString(t.Text) {
		t.Text = dataURL.ReplaceAllLiteralString(t.Text, dataURLNote)
	}
	return t
}

// mediaNote is the note that stands for a media part.
func mediaNote(p sdktypes.Part) sdktypes.TextPart {
	kind := "file"
	switch p.(type) {
	case sdktypes.ImagePart, sdktypes.ImageOutPart:
		kind = "image"
	case sdktypes.AudioPart, sdktypes.AudioOutPart:
		kind = "audio"
	case sdktypes.VideoPart, sdktypes.VideoOutPart:
		kind = "video"
	case sdktypes.DocumentPart:
		kind = "document"
	}
	plural := kind + "s"
	if kind == "audio" {
		plural = kind
	}
	return sdktypes.Text(fmt.Sprintf("[%s omitted: the data guard cannot inspect %s]", kind, plural))
}

// mapParts is a new slice of parts with f applied to each, so the
// request's own messages are never changed.
func mapParts[P any](parts []P, f func(P) P) []P {
	if parts == nil {
		return nil
	}
	out := make([]P, len(parts))
	for i, p := range parts {
		out[i] = f(p)
	}
	return out
}
