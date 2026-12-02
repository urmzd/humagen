// Package embedder is a registered kind for the knowledge.embedder slot:
//
//	knowledge:
//	  embedder: {kind: trigram, trigram: {dimensions: 128}}
//
// It is a stand-in for an embedding service of your own. Keep New and the
// three methods; replace what Embed does with a call to that service.
package embedder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
)

// Kind is the name a spec file selects this embedder by.
const Kind = "trigram"

// block is the kind's settings. An unknown field is an error, as it is for a
// built-in kind.
type block struct {
	// Dimensions is the width of every vector, 16 to 4096. Left out: 128.
	Dimensions int `json:"dimensions,omitempty"`
}

// New builds the embedder from its block in the spec file. Its signature is
// humagen.Factory's, and what it returns is a knowledge.Embedder.
func New(_ context.Context, raw json.RawMessage) (any, error) {
	b := block{Dimensions: 128}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil {
			return nil, fmt.Errorf("trigram: %w", err)
		}
	}
	if b.Dimensions < 16 || b.Dimensions > 4096 {
		return nil, fmt.Errorf("trigram: dimensions is %d, want 16 to 4096", b.Dimensions)
	}
	return Trigram{dimensions: b.Dimensions}, nil
}

// Trigram places a text by the three-letter pieces of its words. It needs no
// model and no network, and the same text always gets the same vector.
type Trigram struct{ dimensions int }

// Embed returns one vector per text, in order, each Dimensions wide and of
// length one.
func (t Trigram) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, t.dimensions)
		for _, word := range strings.Fields(strings.ToLower(text)) {
			padded := []rune(" " + word + " ")
			for j := 0; j+3 <= len(padded); j++ {
				h := fnv.New32a()
				_, _ = h.Write([]byte(string(padded[j : j+3])))
				v[h.Sum32()%uint32(t.dimensions)]++
			}
		}
		var sum float64
		for _, x := range v {
			sum += float64(x) * float64(x)
		}
		if sum > 0 {
			norm := float32(math.Sqrt(sum))
			for j := range v {
				v[j] /= norm
			}
		}
		out[i] = v
	}
	return out, nil
}

// Dimensions is the width of every vector Embed returns.
func (t Trigram) Dimensions() int { return t.dimensions }

// Model names the space the vectors are in. Vectors of another width are in
// another space, so the width is part of the name.
func (t Trigram) Model() string { return fmt.Sprintf("trigram-%d", t.dimensions) }
