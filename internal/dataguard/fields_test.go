package dataguard

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/durable/run"

	"github.com/urmzd/humagen/internal/egressscope"
)

func TestChatFieldsCountsAsTheGuardDoes(t *testing.T) {
	// Counted by hand as chat_document's collect counts: keys, strings and
	// numbers, the fields of a JSON document held in a string, not a fixed
	// role, a signature, a boolean or a null, and two for fragments.
	doc := `{"model":"claude-x","max_tokens":1024,"stream":true,"messages":[
	 {"role":"user","content":[{"type":"text","text":"Review it."}]},
	 {"role":"assistant","content":[{"type":"thinking","thinking":"Read first.","signature":"c2lnbmF0dXJl"},
	   {"type":"tool_use","id":"t1","name":"read","input":{"path":"a.go","lines":[1,2],"since":null}}]},
	 {"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":false,"content":"{\"ok\":true,\"n\":3}"}]}]}`
	// root 6, first message 5, second 1+5+13, third 11, fragments 2.
	if got := chatFields([]byte(doc)); got != 43 {
		t.Fatalf("chatFields = %d, want 43", got)
	}
}

func TestChatTransportSaysTheGuardRefusedForFields(t *testing.T) {
	body := `{"messages":[` + strings.TrimSuffix(strings.Repeat(`{"role":"user","content":"x"},`, 600), ",") + `]}`
	for _, tc := range []struct {
		name   string
		status int
		sent   bool
	}{
		// A project the guard inspects with its model: it refuses the
		// request unread, and the count says why.
		{"model", http.StatusBadRequest, false},
		// A project that inspects secrets alone: the guard reads any count.
		{"secrets", http.StatusNoContent, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := false
			transport := chatTransport{
				guard: &Client{endpoint: "https://guard.invalid", client: &http.Client{Transport: exchangeTransport(func(*http.Request) (*http.Response, error) {
					h := http.Header{}
					if tc.status == http.StatusNoContent {
						h.Set("Humagen-Guard-Decision", "chat-allow-v3")
					}
					return &http.Response{StatusCode: tc.status, Header: h, Body: http.NoBody}, nil
				})}},
				scope: func(context.Context) egressscope.Scope { return egressscope.Scope{Tenant: "a", Project: "p"} },
				next: exchangeTransport(func(*http.Request) (*http.Response, error) {
					sent = true
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
				}),
			}
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.invalid/v1/messages", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			resp, err := transport.RoundTrip(r)
			if resp != nil {
				resp.Body.Close()
			}
			if sent != tc.sent {
				t.Fatalf("sent = %v, want %v", sent, tc.sent)
			}
			if tc.sent {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var refusal *Refusal
			if !errors.As(err, &refusal) || refusal.Reason != ReasonFields || refusal.Fields != 1203 || !run.IsNonRetryable(err) || !errors.Is(err, errDenied) {
				t.Fatalf("err = %v; want a non-retryable refusal of 1203 fields", err)
			}
			if want := "data guard: request withheld by policy: chat request has 1203 separate text fields, more than the 1024 the guard reads at once"; err.Error() != want {
				t.Fatalf("err = %q, want %q", err, want)
			}
		})
	}
}
