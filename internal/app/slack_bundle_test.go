package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// A Slack app bundled into one file, as release binaries and the image carry
// it, runs with node alone: no node_modules, no tsx.
func TestABundledSlackAppRunsWithNodeAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for node is a shell script")
	}
	appDir, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(appDir, "main.mjs"), []byte("// bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	node := "#!/bin/sh\necho \"$@\" > args.tmp && mv args.tmp args\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(node), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := map[string]string{"BOT": "xoxb-1", "APP": "xapp-1", "API_TOKEN": "tok-1"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	app := &slackApp{
		tenant: "acme", dir: appDir,
		keys: credref.Resolver{LookupEnv: lookup},
		choice: spec.Slack{
			Enabled: true, Team: "T1",
			BotToken: &spec.Ref{Ref: "env:BOT"}, AppToken: &spec.Ref{Ref: "env:APP"},
			HumagenToken: &spec.Ref{Ref: "env:API_TOKEN"},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app.run(ctx, "http://127.0.0.1:8080", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			t.Logf("run returned: %v", err)
		case <-time.After(10 * time.Second):
			t.Error("run did not return once cancelled")
		}
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(appDir, "args"))
		if err == nil {
			if got := strings.TrimSpace(string(b)); got != "main.mjs" {
				t.Fatalf("node was run with %q, want main.mjs", got)
			}
			return
		}
		select {
		case err := <-done:
			t.Fatalf("the bundled app did not start: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the bundled app was not started")
		}
	}
}

func TestIsBundleNeedsMainMJS(t *testing.T) {
	dir := t.TempDir()
	if isBundle(dir) {
		t.Fatal("an empty directory is not a bundle")
	}
	if err := os.WriteFile(filepath.Join(dir, "main.mjs"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !isBundle(dir) {
		t.Fatal("a directory with main.mjs is a bundle")
	}
}

// The tokens an administrator gives in the console stand in for the file's:
// the running app is restarted with them, no other setting changes, and the
// file's are used again once they are taken back. An app whose own tokens
// cannot be read waits for some instead of staying off.
func TestTheSlackAppRestartsWithTheTokensAnAdministratorGave(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for node is a shell script")
	}
	appDir, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(appDir, "main.mjs"), []byte("// bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	node := "#!/bin/sh\necho \"$SLACK_BOT_TOKEN $SLACK_APP_TOKEN $SLACK_BOT_TOKEN_FILE\" > said.tmp && mv said.tmp said\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(node), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SLACK_BOT_TOKEN_FILE_T1", "/run/slack/token")
	var mu sync.Mutex
	env, given := map[string]string{"API_TOKEN": "tok-1"}, platform.SlackAppTokens{}
	give := func(tokens platform.SlackAppTokens) { mu.Lock(); defer mu.Unlock(); given = tokens }
	app := &slackApp{
		tenant: "acme", dir: appDir,
		keys:  credref.Resolver{LookupEnv: func(k string) (string, bool) { mu.Lock(); defer mu.Unlock(); v, ok := env[k]; return v, ok }},
		given: func() platform.SlackAppTokens { mu.Lock(); defer mu.Unlock(); return given },
		choice: spec.Slack{
			Enabled: true, Team: "T1",
			BotToken: &spec.Ref{Ref: "env:BOT"}, AppToken: &spec.Ref{Ref: "env:APP"},
			HumagenToken: &spec.Ref{Ref: "env:API_TOKEN"},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.run(ctx, "http://127.0.0.1:8080", "", slog.New(slog.DiscardHandler)) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("run ended with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("run did not return once cancelled")
		}
	}()
	runs := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			b, _ := os.ReadFile(filepath.Join(appDir, "said"))
			if strings.TrimSpace(string(b)) == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the app runs with %q, want %q", strings.TrimSpace(string(b)), want)
			}
		}
	}
	// The file's tokens cannot be read, so the app waits for an administrator's.
	give(platform.SlackAppTokens{Bot: "xoxb-given", App: "xapp-given"})
	runs("xoxb-given xapp-given")
	mu.Lock()
	env["BOT"], env["APP"] = "xoxb-file", "xapp-file"
	mu.Unlock()
	give(platform.SlackAppTokens{App: "xapp-again"})
	runs("xoxb-file xapp-again /run/slack/token")
	give(platform.SlackAppTokens{})
	runs("xoxb-file xapp-file /run/slack/token")
}
