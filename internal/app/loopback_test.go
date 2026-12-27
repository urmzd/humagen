package app

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/client"
)

func TestOpenLoopback(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	flags := func(kind string) sandboxFlags {
		f := addSandboxFlags(flag.NewFlagSet("t", flag.ContinueOnError), "", false)
		*f.kind, *f.loopback = kind, true
		return f
	}
	for name, c := range map[string]struct {
		kind, mode, addr string
		all, slack       bool
		why              string
	}{
		"another sandbox": {"docker", "dev", "127.0.0.1:8080", true, false, "needs -sandbox=host"},
		"a worker apart":  {"host", "dev", "127.0.0.1:8080", false, false, "one process"},
		"a proxy sign-in": {"host", "tailscale", "127.0.0.1:8080", true, false, "trusts what reaches it"},
		"a mock sign-in":  {"host", "mock", "127.0.0.1:8080", true, false, "trusts what reaches it"},
		"a Slack app":     {"host", "dev", "127.0.0.1:8080", true, true, "Slack"},
		"no port":         {"host", "dev", "127.0.0.1:0", true, false, "with a port"},
	} {
		if _, _, err := openLoopback(flags(c.kind), c.mode, c.addr, c.all, c.slack); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: err = %v, want %q", name, err, c.why)
		}
	}
	first, stop, err := openLoopback(flags("host"), "dev", "127.0.0.1:8080", true, false)
	if err != nil || len(first) != 64 {
		t.Fatalf("token %q, %v", first, err)
	}
	path := client.DevTokenPath("8080")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v, %v", info, err)
	}
	second, _, err := openLoopback(flags("host"), "dev", "127.0.0.1:8080", true, false)
	if err != nil || second == first {
		t.Fatalf("a new start kept the token: %v", err)
	}
	stop()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the token file stayed: %v", err)
	}
}
