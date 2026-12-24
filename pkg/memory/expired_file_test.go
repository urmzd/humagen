package memory

import (
	"testing"
	"time"
)

func TestExpiredFile(t *testing.T) {
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	file := func(expires time.Time) string { return string(render(Note{Text: "A fact.", ExpiresAt: expires})) }
	for _, c := range []struct {
		name, path, data string
		want             bool
	}{
		{"past", NotePath("a"), file(at.Add(-time.Second)), true},
		{"at its expiry", NotePath("a"), file(at), true},
		{"future", NotePath("a"), file(at.Add(time.Second)), false},
		{"no expiry", NotePath("a"), file(time.Time{}), false},
		{"no header", NotePath("a"), "expires_at: 2020-01-01T00:00:00Z", false},
		{"not a note", "guide.md", file(at.Add(-time.Hour)), false},
	} {
		if got := ExpiredFile(c.path, c.data, at); got != c.want {
			t.Errorf("%s: expired = %v, want %v", c.name, got, c.want)
		}
	}
}
