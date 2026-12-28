package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	goruntime "runtime"
	"strings"
	"syscall"
	"time"

	"github.com/urmzd/humagen/internal/platform"
)

// firstQuestion is written in the composer of the session a first run opens,
// for the person to send or change: the first one Get Started offers. The page
// never sends it.
const firstQuestion = "What can you do here?"

// welcomeTimeout bounds what a first run checks before it says where it is.
const welcomeTimeout = 5 * time.Second

// welcome is what start says once the server listens, and whether it then
// opens the console in the person's browser.
type welcome struct {
	out io.Writer
	// first is a first run: no spec was written before. Only then is the
	// person told what the server found on this machine.
	first bool
	// browse opens a URL in the person's browser. Nil opens nothing.
	browse func(string) error
}

// listening is what the server knows once it listens.
type listening struct {
	// base is where a browser on this machine reaches it.
	base string
	// signIn is the path that signs a browser in, when the server asks.
	signIn string
	// console is whether a console is served there.
	console bool
	// keyed are the model key variables the agents run on, in order. Empty
	// when a file declares the models, or there are none.
	keyed []string
	// inMemory is whether work is lost when the process stops.
	inMemory bool
	// ready is whether agents can answer now.
	ready func(context.Context) platform.Readiness
	// sandbox says why agents' tools cannot run. Nil is that they can.
	sandbox func(context.Context) error
}

// say tells the person where Humagen is, on a first run what it found and
// what is missing, and opens the console on the next thing to do.
func (w welcome) say(ctx context.Context, l listening) {
	var b strings.Builder
	defer func() { _, _ = io.WriteString(w.out, b.String()) }()
	fmt.Fprintf(&b, "\nHumagen is running at %s\n", l.base)
	if l.signIn != "" {
		fmt.Fprintf(&b, "  Open this link to sign in: %s%s\n", l.base, l.signIn)
	}
	// A run on a file checks nothing here: reading its keys may ask the
	// person to unlock a keychain.
	if !w.first && w.browse == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, welcomeTimeout)
	defer cancel()
	ready := l.ready(ctx)
	noModel := ready.Cause == platform.ReadyNoProvider || ready.Cause == platform.ReadyKeyUnreadable
	if w.first {
		b.WriteString("\n")
		switch {
		case ready.Cause == platform.ReadyKeyUnreadable:
			b.WriteString("  Model  its key cannot be read. Fix it in the browser under Get Started.\n")
		case noModel:
			fmt.Fprintf(&b, "  Model  none yet. Add a key in the browser, or set $%s and start again.\n", orList(platform.ModelKeyEnv))
		case len(l.keyed) > 0:
			fmt.Fprintf(&b, "  Model  %s, on the key in $%s. Humagen reads it when used and never stores it.\n", envModel(l.keyed[0]).Name, l.keyed[0])
			for _, v := range l.keyed[1:] {
				fmt.Fprintf(&b, "         %s too, on the key in $%s, when the first cannot answer.\n", envModel(v).Name, v)
			}
		default:
			b.WriteString("  Model  ready.\n")
		}
		if err := l.sandbox(ctx); err != nil {
			fmt.Fprintf(&b, "  Tools  off: %v.\n         Agents answer, but cannot run commands or use files until Docker does.\n         Start Docker Desktop or Colima, or start Humagen with -sandbox=local to run tools on this machine, unprotected.\n", err)
		} else {
			b.WriteString("  Tools  ready.\n")
		}
		if l.inMemory {
			fmt.Fprintf(&b, "  Work   kept in memory and lost when this stops. Set $%s to keep it.\n", postgresURLEnv)
		}
		b.WriteString("\nhumagenctl setup changes the name, sign-in, tools and Slack.\n")
	}
	if !l.console || w.browse == nil {
		return
	}
	page, on := l.base+"/?ask="+url.QueryEscape(firstQuestion), "a new session. Press Enter there to ask your first question"
	switch {
	case noModel:
		page, on = l.base+"/get-started/provider", "the next step, a model provider"
	case ready.Cause == platform.ReadyNoAgents:
		page, on = l.base+"/get-started/agents", "the last step: install the built-in agents, or set up your own"
	}
	// A server that asks for its token takes the browser through the sign-in
	// link, then on to the page.
	if l.signIn != "" {
		page = l.base + l.signIn + "&return_to=" + url.QueryEscape(strings.TrimPrefix(page, l.base))
	}
	if err := w.browse(page); err != nil {
		fmt.Fprintf(&b, "Open %s to go on.\n", page)
		return
	}
	fmt.Fprintf(&b, "Opening your browser on %s.\n", on)
}

// orList is names as "A, $B or $C", for a sentence that starts it with a $.
func orList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", $") + " or $" + names[len(names)-1]
}

// atDesktop reports whether the person at the terminal would see a browser
// this process opens: not over SSH, not in CI, and on Linux only with a
// display, since xdg-open without one may open a text browser in the
// terminal.
func atDesktop(getenv func(string) string, goos string) bool {
	for _, name := range []string{"SSH_CONNECTION", "SSH_TTY", "CI"} {
		if getenv(name) != "" {
			return false
		}
	}
	if goos == "darwin" || goos == "windows" {
		return true
	}
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// onDesktop is atDesktop for this process, answered at in and read at out.
func onDesktop(getenv func(string) string, in io.Reader, out io.Writer) bool {
	o, ok := out.(io.Reader)
	return ok && interactive(in) && interactive(o) && atDesktop(getenv, goruntime.GOOS)
}

// addressTaken adds what to do to the error of an address another program
// listens on, which is most often a Humagen already running.
func addressTaken(addr string, err error) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}
	host, _, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return err
	}
	return fmt.Errorf("%w. If Humagen is already running, open http://%s. To run another, choose a free port: humagenctl start -addr %s", err, addr, net.JoinHostPort(host, "8090"))
}
