package app

import (
	"context"
	"flag"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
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
	if err := serve(Options{}, []string{"-auth=dev", "-sandbox=host", "-sandbox-loopback", "-addr=" + taken.Addr().String()}, serveDefaults{hostSandbox: true}); err == nil {
		t.Fatal("a server started on a taken port")
	}
	if kept, err := os.ReadFile(client.DevTokenPath(port)); err != nil || strings.TrimSpace(string(kept)) != token {
		t.Fatalf("the running server's token was replaced or removed: %v", err)
	}
}

// The host sandbox is for the person whose machine it is: serve and worker
// refuse it, named by the flag or by a file, and start takes it.
func TestOnlyStartTakesTheHostSandbox(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "humagen.yaml")
	if err := os.WriteFile(path, []byte("api_version: humagen/v1\nkind: System\nmetadata: {name: humagen}\nspec:\n  sandbox: {kind: host}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"the flag": {"-auth=dev", "-addr=127.0.0.1:0", "-sandbox=host"},
		"a file":   {"-auth=dev", "-addr=127.0.0.1:0", "-f", path},
	} {
		for role, d := range map[string]serveDefaults{"serve": {}, "worker": {role: platform.RoleWorker}} {
			if err := serve(Options{}, args, d); err == nil || !strings.Contains(err.Error(), "only humagenctl start takes -sandbox=host") {
				t.Errorf("%s, %s: err = %v", role, name, err)
			}
		}
		// It gets past the sandbox and stops at the next thing wrong.
		err := start(Options{}, append(slices.Clone(args), "-schedule-catch-up=-1s"), strings.NewReader(""), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "-schedule-catch-up") {
			t.Errorf("start, %s: err = %v", name, err)
		}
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

// serve prints the sign-in link, since nobody gets in without it, and a
// relative HUMAGEN_HOME does not stop the host sandbox.
func TestServeSaysHowToSignIn(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HUMAGEN_HOME", "relative-home")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	_ = free.Close()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	listening := make(chan string, 1)
	var said lockedBuffer
	done := make(chan error, 1)
	go func() {
		done <- serve(Options{ctx: ctx, ready: func(a string) { listening <- a }}, []string{"-auth=dev", "-sandbox=host", "-sandbox-loopback", "-addr=" + addr}, serveDefaults{notes: &said, hostSandbox: true})
	}()
	select {
	case <-listening:
	case err := <-done:
		t.Fatalf("serve: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the server did not start")
	}
	_, port, _ := net.SplitHostPort(addr)
	token, err := os.ReadFile(client.DevTokenPath(port))
	if err != nil {
		t.Fatal(err)
	}
	want := "http://" + addr + "/auth/login?token=" + strings.TrimSpace(string(token))
	if !strings.Contains(said.String(), want) {
		t.Errorf("serve did not print the sign-in link:\n%s", said.String())
	}
	stop()
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// The browser start opens goes through the sign-in link, then to the page.
func TestTheWelcomeOpensTheBrowserSignedIn(t *testing.T) {
	var opened string
	l := listening{
		base: "http://127.0.0.1:8080", signIn: "/auth/login?token=abc", console: true,
		ready:   func(context.Context) platform.Readiness { return platform.Readiness{Cause: platform.ReadyNoProvider} },
		sandbox: func(context.Context) error { return nil },
	}
	welcome{out: io.Discard, browse: func(u string) error { opened = u; return nil }}.say(t.Context(), l)
	if want := "http://127.0.0.1:8080/auth/login?token=abc&return_to=%2Fget-started%2Fprovider"; opened != want {
		t.Errorf("opened %q, want %q", opened, want)
	}
}
