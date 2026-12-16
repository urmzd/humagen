package dataguard

import (
	"bytes"
	"encoding/json"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
)

// The guard reads a chat request as separate text fields and refuses one
// with more than MAX_CHAT_TEXTS of them (collect in chat_document,
// deploy/data-guard/chat.py). It counts each object key, each string and
// each number, and again the keys, strings and numbers of a string that
// holds a JSON document, such as a tool result. It does not count a fixed
// role ("role": "user"), a provider token (a thinking signature, redacted
// thinking, encrypted reasoning), a boolean or a null. It adds two when the
// text is split into fragments.

// fieldRoles are the role values the guard does not count, with their key.
var fieldRoles = map[string]bool{"user": true, "assistant": true, "system": true, "developer": true, "tool": true, "model": true}

// chatFields counts the text fields of a chat request's body as the guard
// does. It may count a few more, never fewer: the guard leaves the model of
// a public Anthropic model and output_config uncounted, and reads a tool
// call's arguments in place of the string that holds them, and those are
// counted here.
func chatFields(body []byte) int {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return 0
	}
	return jsonFields(root, 0) + 2
}

// maxFieldDepth is as deep as the guard reads.
const maxFieldDepth = 24

func jsonFields(v any, depth int) int {
	if depth > maxFieldDepth {
		return 0
	}
	switch x := v.(type) {
	case map[string]any:
		n := 0
		for k, item := range x {
			if s, ok := item.(string); ok && k == "role" && fieldRoles[s] {
				continue
			}
			n++
			if providerToken(x, k) {
				continue
			}
			n += jsonFields(item, depth+1)
		}
		return n
	case []any:
		n := 0
		for _, item := range x {
			n += jsonFields(item, depth+1)
		}
		return n
	case string:
		return 1 + embeddedFields(x, depth)
	case json.Number, float64:
		return 1
	}
	return 0
}

// providerToken reports whether key holds a token only its provider can
// read: the guard checks it as ciphertext and does not count it.
func providerToken(obj map[string]any, key string) bool {
	switch obj["type"] {
	case "thinking":
		return key == "signature"
	case "redacted_thinking":
		return key == "data"
	case "reasoning":
		return key == "encrypted_content"
	}
	return false
}

// embeddedFields counts the fields of a JSON document held in a string,
// which the guard reads too.
func embeddedFields(s string, depth int) int {
	t := strings.TrimSpace(s)
	if t == "" || (t[0] != '{' && t[0] != '[') {
		return 0
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil || dec.More() {
		return 0
	}
	return jsonFields(v, depth+1)
}

// Fields a request takes beyond its messages, as the most field-heavy
// provider format (Anthropic Messages) writes them: the model, the output
// cap, the thinking and output settings, the message, system and tool
// keys, the cache markers, and the guard's two for fragments.
const requestFieldBase = 32

// requestFields is how many text fields msgs, req's tools and req's
// schema take as the most field-heavy provider format writes them: close
// to, and rather over, what chatFields counts on the wire.
func requestFields(msgs []sdktypes.Message, req sdktypes.Request) int {
	n := requestFieldBase
	for _, m := range msgs {
		n += messageFields(m)
	}
	for _, t := range req.Tools {
		// name, its value, description, its value, input_schema.
		n += 5 + valueFields(t.Parameters)
	}
	if req.Schema != nil {
		n += 8 + valueFields(req.Schema)
	}
	return n
}

// messageFields is a message's fields: its content key and its blocks.
func messageFields(m sdktypes.Message) int {
	n := 1
	for _, p := range partsOf(m) {
		n += partFields(p)
	}
	return n
}

// partFields is one block's fields as Anthropic writes it.
func partFields(p sdktypes.Part) int {
	switch v := p.(type) {
	case sdktypes.TextPart:
		// type, "text", text, its value.
		return 4 + embeddedFields(v.Text, 0)
	case sdktypes.JSONPart:
		return 4 + embeddedFields(string(v.JSON), 0)
	case sdktypes.ThinkingPart:
		if v.Redacted {
			// type, "redacted_thinking", data.
			return 3
		}
		// type, "thinking", thinking, its value, signature.
		return 5
	case sdktypes.ToolCallPart:
		// type, "tool_use", id, its value, name, its value, input.
		return 7 + valueFields(v.Arguments)
	case sdktypes.ToolResultPart:
		// type, "tool_result", tool_use_id, its value, content.
		n := 5
		if v.IsError {
			n++
		}
		for _, o := range v.Parts {
			n += partFields(o)
		}
		return n
	}
	// Any other block: as its JSON.
	return valueFields(p)
}

// valueFields counts v's fields as the guard would read its JSON.
func valueFields(v any) int {
	raw, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var decoded any
	if dec.Decode(&decoded) != nil {
		return 0
	}
	return jsonFields(decoded, 0)
}
