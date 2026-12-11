package app

import (
	"strings"
	"testing"
)

// Sessions may name a directory of this host only on a server that
// listens on loopback: by default there, as asked there, and never
// elsewhere, where asking for it stops the start.
func TestHostWorkdirsAreForALoopbackServerOnly(t *testing.T) {
	for _, c := range []struct {
		addr         string
		asked, given bool
		want         bool
		refused      bool
	}{
		{addr: "127.0.0.1:8080", asked: true, want: true},
		{addr: "[::1]:8080", asked: true, want: true},
		{addr: "localhost:8080", asked: true, want: true},
		{addr: "127.0.0.1:8080", asked: false, given: true, want: false},
		{addr: "127.0.0.1:8080", asked: true, given: true, want: true},
		{addr: "0.0.0.0:8080", asked: true, want: false},
		{addr: ":8080", asked: true, want: false},
		{addr: "10.0.0.4:8080", asked: false, given: true, want: false},
		{addr: "0.0.0.0:8080", asked: true, given: true, refused: true},
		{addr: "192.168.1.2:8080", asked: true, given: true, refused: true},
	} {
		got, err := hostWorkdirsOf(c.addr, c.asked, c.given)
		if c.refused {
			if err == nil || !strings.Contains(err.Error(), "-host-workdirs needs a loopback -addr") {
				t.Errorf("%+v: err = %v, want a refusal", c, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%+v = %v, %v, want %v", c, got, err, c.want)
		}
	}
}
