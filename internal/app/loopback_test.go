package app

import (
	"flag"
	"net"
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
		if _, err := devTokenFile(flags(c.kind), c.mode, c.addr, c.all, c.slack); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: err = %v, want %q", name, err, c.why)
		}
	}
	path, err := devTokenFile(flags("host"), "dev", "127.0.0.1:8080", true, false)
	if err != nil || path != client.DevTokenPath("8080") {
		t.Fatalf("token file %q, %v", path, err)
	}
	first, stop, err := writeDevToken(path)
	if err != nil || len(first) != 64 {
		t.Fatalf("token %q, %v", first, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v, %v", info, err)
	}
	second, _, err := writeDevToken(path)
	if err != nil || second == first {
		t.Fatalf("a new start kept the token: %v", err)
	}
	stop()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the token file stayed: %v", err)
	}
}

// A second start on a port that is taken fails, and the server that has the
// port keeps its token: the file is all its command-line callers have.
func TestAFailedStartKeepsTheRunningServersToken(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	_, port, err := net.SplitHostPort(taken.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := writeDevToken(client.DevTokenPath(port))
	if err != nil {
		t.Fatal(err)
	}
	if err := serve(Options{}, []string{"-auth=dev", "-sandbox=host", "-sandbox-loopback", "-addr=" + taken.Addr().String()}, serveDefaults{}); err == nil {
		t.Fatal("a server started on a taken port")
	}
	if kept, err := os.ReadFile(client.DevTokenPath(port)); err != nil || strings.TrimSpace(string(kept)) != token {
		t.Fatalf("the running server's token was replaced or removed: %v", err)
	}
}

// A command such as humagenctl api signs in to a development server on this
// machine by itself: humagenctl login has nobody to sign in there.
func TestACommandSendsTheDevToken(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("HUMAGEN_TOKEN", "")
	token, remove, err := writeDevToken(client.DevTokenPath("8080"))
	if err != nil {
		t.Fatal(err)
	}
	for server, want := range map[string]string{
		"http://127.0.0.1:8080":    token,
		"http://localhost:8080":    token,
		"http://127.0.0.1:9000":    "",
		"http://192.0.2.1:8080":    "",
		"https://127.0.0.1:8080":   "",
		"http://humagen.test:8080": "",
	} {
		if got, err := apiToken(t.Context(), server, defaultToken, false); err != nil || got != want {
			t.Errorf("%s: %d characters, %v, want %d", server, len(got), err, len(want))
		}
	}
	remove()
	if got, err := apiToken(t.Context(), "http://127.0.0.1:8080", defaultToken, false); err != nil || got != "" {
		t.Errorf("a server with no token was sent one: %v", err)
	}
}

// Nothing else can answer on a server's port at the other loopback address.
func TestOtherLoopbackHoldsThePort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	other, err := otherLoopback(ln)
	if err != nil {
		t.Fatal(err)
	}
	if other == nil {
		t.Skip("this machine has no ::1")
	}
	defer func() { _ = other.Close() }()
	if squat, err := net.Listen("tcp", other.Addr().String()); err == nil {
		_ = squat.Close()
		t.Fatalf("something else listens on %s", other.Addr())
	}
	// Taken before the server starts, it stops the start.
	if _, err := otherLoopback(ln); err == nil || !strings.Contains(err.Error(), "needs the port") {
		t.Fatalf("a taken address: %v", err)
	}
}
