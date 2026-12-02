package embedder

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/knowledge"
)

func TestNewReturnsWhatTheSlotTakes(t *testing.T) {
	v, err := New(context.Background(), json.RawMessage(`{"dimensions": 64}`))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := v.(knowledge.Embedder)
	if !ok {
		t.Fatalf("New returned %T, which the embedder slot does not take", v)
	}
	if e.Dimensions() != 64 || e.Model() != "trigram-64" {
		t.Fatalf("dimensions %d, model %q", e.Dimensions(), e.Model())
	}
}

func TestAnUnknownFieldIsRefused(t *testing.T) {
	_, err := New(context.Background(), json.RawMessage(`{"dimension": 64}`))
	if err == nil || !strings.Contains(err.Error(), "dimension") {
		t.Fatalf("err = %v, want the unknown field named", err)
	}
}

func TestTextsThatShareWordsAreNearer(t *testing.T) {
	v, err := New(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	vecs, err := v.(Trigram).Embed(context.Background(), []string{"rotating the signing keys", "key rotation", "lunch menu"})
	if err != nil {
		t.Fatal(err)
	}
	dot := func(a, b []float32) (s float32) {
		for i := range a {
			s += a[i] * b[i]
		}
		return s
	}
	if near, far := dot(vecs[0], vecs[1]), dot(vecs[0], vecs[2]); near <= far {
		t.Fatalf("related texts score %v, unrelated %v", near, far)
	}
}
