package dataguard

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/provider/fallback"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/durable/run"
)

// wireModel is a provider that measures each request as a provider would
// send it: as requestSize does, plus overhead bytes of wire markup. Like
// the guarded transport under an SDK adapter, it refuses a request over
// MaxBytes in its stream, before any output.
type wireModel struct {
	name     string
	overhead int
	mu       sync.Mutex
	sent     []sdktypes.Request
	sizes    []int
}

func (m *wireModel) Name() string { return m.name }

func (m *wireModel) Stream(_ context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	size := requestSize(req.Messages.All(), req) + m.overhead
	m.mu.Lock()
	m.sent = append(m.sent, req)
	m.sizes = append(m.sizes, size)
	m.mu.Unlock()
	out := make(chan sdktypes.Delta, 2)
	if size > MaxBytes {
		err := run.NonRetryable(&Refusal{Reason: ReasonSize, Size: size, Destination: "api.example.invalid"})
		out <- sdktypes.ErrorDelta{Error: &sdktypes.ProviderError{Provider: m.name, Model: "m", Kind: sdktypes.ErrorKindPermanent, Err: err}}
	} else {
		out <- sdktypes.DoneDelta{}
	}
	close(out)
	return out, nil
}

func (m *wireModel) calls() ([]sdktypes.Request, []int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sdktypes.Request(nil), m.sent...), append([]int(nil), m.sizes...)
}

// streamErr is what p's stream for req ends in: its first error, or nil.
func streamErr(t *testing.T, p sdktypes.Provider, req sdktypes.Request) error {
	t.Helper()
	out, err := p.Stream(t.Context(), req)
	if err != nil {
		return err
	}
	var failed error
	for d := range out {
		if e, ok := d.(sdktypes.ErrorDelta); ok && failed == nil {
			failed = e.Error
		}
	}
	return failed
}

func code(n int) string {
	const line = "func handler() { return \"ok\" }\n"
	return strings.Repeat(line, n/len(line)+1)[:n]
}

// review is a long pull request review: instructions, the ask, and a tool
// call per file, each read with a large result.
func review(results int, size int) sdktypes.Request {
	msgs := []sdktypes.Message{
		sdktypes.SystemMsg(sdktypes.Text("You review pull requests. " + strings.Repeat("Be precise. ", 300))),
		sdktypes.UserMsg(sdktypes.Text("Review pull request 73.")),
	}
	for i := range results {
		id := "call_" + string(rune('a'+i))
		msgs = append(msgs,
			sdktypes.AssistantMsg(sdktypes.ToolCallPart{ID: id, Name: "read_file", Arguments: map[string]any{"path": "file" + id + ".go"}}),
			sdktypes.ToolResults(sdktypes.ToolOK(id, sdktypes.Text(code(size)))))
	}
	return sdktypes.Request{
		Messages: sdktypes.ForModel(msgs),
		Tools:    []sdktypes.ToolDef{{Name: "read_file", Description: "Read one file.", Parameters: sdktypes.ParameterSchema{Type: "object", Properties: map[string]sdktypes.PropertyDef{"path": {Type: "string"}}}}},
	}
}

func TestFitKeepsALongRunUnderTheLimit(t *testing.T) {
	req := review(8, 20_000)
	if size := requestSize(req.Messages.All(), req); size <= MaxBytes {
		t.Fatalf("fixture is %d bytes, want it over the limit", size)
	}
	model := &wireModel{name: "anthropic", overhead: 2_000}
	if err := streamErr(t, Fit(model), req); err != nil {
		t.Fatalf("a long run failed instead of being cut: %v", err)
	}
	sent, sizes := model.calls()
	if len(sent) != 1 || sizes[0] > MaxBytes {
		t.Fatalf("sent %d requests of %v bytes, want one within %d", len(sent), sizes, MaxBytes)
	}
	msgs := sent[0].Messages.All()
	if len(msgs) != req.Messages.Len() {
		t.Fatalf("messages = %d, want %d: a cut removes content, never a message", len(msgs), req.Messages.Len())
	}
	if got := msgs[0].(sdktypes.SystemMessage).Parts[0]; got != req.Messages.All()[0].(sdktypes.SystemMessage).Parts[0] {
		t.Fatal("the system prompt was changed")
	}
	if got := msgs[1].(sdktypes.UserMessage).Parts[0].(sdktypes.TextPart).Text; got != "Review pull request 73." {
		t.Fatalf("the ask was changed to %q", got)
	}
	// The oldest result goes first, and the newest is kept whole.
	first := msgs[3].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart).Text()
	if !strings.HasPrefix(first, "[Tool result removed to keep the request under the data guard's 64 KiB limit") {
		t.Fatalf("oldest result = %.80q, want it removed with a note", first)
	}
	last := msgs[len(msgs)-1].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart)
	if last.CallID != "call_h" || last.Text() != code(20_000) {
		t.Fatalf("newest result was cut (%d bytes), want it whole", len(last.Text()))
	}
	// The request the agent loop holds is not changed.
	if req.Messages.All()[3].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart).Text() != code(20_000) {
		t.Fatal("fitting changed the caller's messages")
	}
}

func TestFitCutsFurtherWhenTheWireIsLarger(t *testing.T) {
	// The measured request fits the first budget, and the wire form,
	// heavier than the margin allows for, does not: the transport's
	// measurement decides, and the second try fits.
	req := review(3, 16_000)
	model := &wireModel{name: "anthropic", overhead: fitMargin + 4_000}
	if size := requestSize(req.Messages.All(), req); size > MaxBytes-fitMargin || size+model.overhead <= MaxBytes {
		t.Fatalf("fixture is %d bytes, want it within the first budget and over the limit on the wire", size)
	}
	if err := streamErr(t, Fit(model), req); err != nil {
		t.Fatal(err)
	}
	_, sizes := model.calls()
	if len(sizes) != 2 || sizes[0] <= MaxBytes || sizes[1] > MaxBytes {
		t.Fatalf("request sizes = %v, want one over the limit and then one within it", sizes)
	}
}

func TestFitCutsTheNewestResultLast(t *testing.T) {
	// One result larger than the limit on its own: it is cut, not
	// removed, and says where.
	req := review(1, 90_000)
	model := &wireModel{name: "anthropic", overhead: 2_000}
	if err := streamErr(t, Fit(model), req); err != nil {
		t.Fatal(err)
	}
	sent, sizes := model.calls()
	text := sent[len(sent)-1].Messages.All()[3].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart).Text()
	if sizes[len(sizes)-1] > MaxBytes || !strings.HasPrefix(text, code(1_000)) || !strings.Contains(text, "bytes cut here to keep the request under the data guard's 64 KiB limit") {
		t.Fatalf("newest result = %d bytes ending %.120q; request sizes %v", len(text), text[max(0, len(text)-120):], sizes)
	}
}

func TestFitCutsTheContentOfAnEarlierWrite(t *testing.T) {
	// A coding run wrote a large file in one call: the call's content is
	// cut, its path and shape kept, and the run goes on.
	req := sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{
		sdktypes.UserMsg(sdktypes.Text("Add the handlers.")),
		sdktypes.AssistantMsg(sdktypes.ToolCallPart{ID: "w1", Name: "write_file", Arguments: map[string]any{"path": "handlers.go", "content": code(80_000)}}),
		sdktypes.ToolResults(sdktypes.ToolOK("w1", sdktypes.Text("Wrote handlers.go."))),
	})}
	model := &wireModel{name: "anthropic", overhead: 2_000}
	if err := streamErr(t, Fit(model), req); err != nil {
		t.Fatal(err)
	}
	sent, sizes := model.calls()
	call := sent[len(sent)-1].Messages.All()[1].(sdktypes.AssistantMessage).Parts[0].(sdktypes.ToolCallPart)
	content, _ := call.Arguments["content"].(string)
	if sizes[len(sizes)-1] > MaxBytes || call.Arguments["path"] != "handlers.go" || !strings.HasPrefix(content, code(1_000)) || !strings.Contains(content, "bytes cut here") {
		t.Fatalf("call became path %v, content of %d bytes; request sizes %v", call.Arguments["path"], len(content), sizes)
	}
}

func TestFitSizeRefusalIsNotRetriedOnAnotherModel(t *testing.T) {
	// The ask alone is over the limit: nothing may be cut, so the run
	// fails with the reason, once, and the fallback model is not tried.
	req := sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{sdktypes.UserMsg(sdktypes.Text(code(80_000)))})}
	primary, secondary := &wireModel{name: "anthropic"}, &wireModel{name: "openai"}
	chain, err := fallback.Of(Fit(primary), Fit(secondary))
	if err != nil {
		t.Fatal(err)
	}
	err = streamErr(t, chain, req)
	if err == nil {
		t.Fatal("an ask over the limit was sent")
	}
	if sent, _ := primary.calls(); len(sent) != 1 {
		t.Fatalf("primary tried %d times, want 1: nothing could be cut", len(sent))
	}
	if sent, _ := secondary.calls(); len(sent) != 0 {
		t.Fatalf("the fallback model was sent the same refused request %d times", len(sent))
	}
	if !errors.Is(err, errDenied) || !IsSize(err) || !run.IsNonRetryable(err) || sdktypes.KindOf(err) != sdktypes.ErrorKindInvalidRequest {
		t.Fatalf("err = %v (kind %s), want a non-retryable size refusal of an invalid request", err, sdktypes.KindOf(err))
	}
	want := "data guard: request withheld by policy: chat request exceeds 65536 bytes"
	if msg := err.Error(); !strings.Contains(msg, want) || !strings.Contains(msg, "start a new conversation or ask for less at once") || strings.Contains(msg, "func handler") {
		t.Fatalf("err = %q, want the limit and what to do, without the request", msg)
	}
	if strings.Contains(err.Error(), "all 2 providers failed") {
		t.Fatalf("err = %q names a fallback that never ran", err)
	}
}

func TestFitReplacesMediaTheGuardCannotInspect(t *testing.T) {
	png := sdktypes.Bytes("image/png", []byte("\x89PNG\r\n\x1a\nsynthetic screenshot"))
	pdf := sdktypes.Bytes("application/pdf", []byte("%PDF-1.7 synthetic"))
	inline := "Logo: data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== end"
	jsonResult, err := sdktypes.JSON(map[string]string{"src": "data:image/gif;base64,R0lGODlhAQABAAAAACw="})
	if err != nil {
		t.Fatal(err)
	}
	req := sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{
		sdktypes.UserMsg(sdktypes.Text("What does the page show?"), sdktypes.Image(png), sdktypes.Document(pdf)),
		sdktypes.AssistantMsg(sdktypes.ToolCallPart{ID: "c1", Name: "browser_take_screenshot", Arguments: map[string]any{}}),
		sdktypes.ToolResults(sdktypes.ToolOK("c1", sdktypes.Text("Took a screenshot."), sdktypes.Image(png), sdktypes.Text(inline), jsonResult)),
	})}
	model := &wireModel{name: "anthropic"}
	if err := streamErr(t, Fit(model), req); err != nil {
		t.Fatal(err)
	}
	sent, _ := model.calls()
	msgs := sent[0].Messages.All()
	for _, m := range msgs {
		for _, p := range partsOf(m) {
			if sdktypes.IsMedia(p) {
				t.Fatalf("sent a %s part", p.Kind())
			}
			if r, ok := p.(sdktypes.ToolResultPart); ok && r.HasMedia() {
				t.Fatal("sent a tool result with media")
			}
		}
	}
	ask := msgs[0].(sdktypes.UserMessage).Parts
	if len(ask) != 3 || ask[1] != sdktypes.Text("[image omitted: the data guard cannot inspect images]") || ask[2] != sdktypes.Text("[document omitted: the data guard cannot inspect documents]") {
		t.Fatalf("attachments became %+v", ask)
	}
	result := msgs[2].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart)
	text := result.Text()
	if result.CallID != "c1" || !strings.Contains(text, "Took a screenshot.\n[image omitted: the data guard cannot inspect images]") ||
		!strings.Contains(text, "Logo: [data URL omitted: the data guard cannot inspect embedded media] end") || strings.Contains(text, "base64") {
		t.Fatalf("tool result became %q", text)
	}
	if !json.Valid(result.Parts[3].(sdktypes.JSONPart).JSON) {
		t.Fatal("a data URL note broke the JSON result")
	}
	// The caller's messages keep their media.
	if !req.Messages.All()[2].(sdktypes.SystemMessage).Parts[0].(sdktypes.ToolResultPart).HasMedia() {
		t.Fatal("fitting changed the caller's messages")
	}
}

func TestFitPassesOtherRefusalsOn(t *testing.T) {
	// A policy refusal is for one destination: another model may be
	// allowed, so the fallback chain still decides.
	policy := &Refusal{Reason: ReasonPolicy, Destination: "api.example.invalid"}
	inner := providerFunc(func(context.Context, sdktypes.Request) (<-chan sdktypes.Delta, error) { return nil, policy })
	_, err := Fit(inner).Stream(t.Context(), review(1, 10))
	if !errors.Is(err, policy) || sdktypes.KindOf(err) == sdktypes.ErrorKindInvalidRequest {
		t.Fatalf("err = %v, want the policy refusal as it was", err)
	}
}

type providerFunc func(context.Context, sdktypes.Request) (<-chan sdktypes.Delta, error)

func (f providerFunc) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	return f(ctx, req)
}
