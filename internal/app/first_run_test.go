package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// startFor runs humagenctl start with args and stdin until the test ends, and
// returns where it listens.
func startFor(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	return startWith(t, stdin, io.Discard, args...)
}

// startWith is startFor with what start says written to out.
func startWith(t *testing.T, stdin string, out io.Writer, args ...string) string {
	t.Helper()
	t.Setenv(envWebDir, "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	addrs, done := make(chan string, 1), make(chan error, 1)
	o := Options{ctx: ctx, ready: func(a string) { addrs <- a }}
	go func() {
		done <- start(o, append(args, "-addr", "127.0.0.1:0", "-sandbox", "unisolated"), strings.NewReader(stdin), out)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("start: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("start did not stop")
		}
	})
	select {
	case addr := <-addrs:
		return addr
	case err := <-done:
		t.Fatalf("start returned before listening: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("start did not listen")
	}
	return ""
}

// getJSON reads one of the API's answers as the developer start signs in.
func getJSON(t *testing.T, addr, path string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + path)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var out map[string]any
				if err := json.Unmarshal(body, &out); err != nil {
					t.Fatalf("GET %s: %v: %s", path, err, body)
				}
				return out
			}
			if time.Now().After(deadline) {
				t.Fatalf("GET %s: %d %s", path, resp.StatusCode, body)
			}
		} else if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// start reads model keys from its environment as references and declares
// every one set, so a new workspace answers: never a value, only where
// it is. With none set, it says so before anyone sends a message.
func TestStartTakesAModelKeyFromItsEnvironment(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GOOGLE_API_KEY"} {
		t.Setenv(name, "")
	}
	t.Run("none set", func(t *testing.T) {
		t.Setenv("HUMAGEN_HOME", t.TempDir())
		addr := startFor(t, "", "-yes")
		ready, _ := getJSON(t, addr, "/api/v1/me")["ready"].(map[string]any)
		if ready["ok"] != false || ready["cause"] != "no_provider" {
			t.Fatalf("ready = %v", ready)
		}
		if refs := getJSON(t, addr, "/api/v1/model-providers")["key_refs"]; len(refs.([]any)) != 0 {
			t.Fatalf("key_refs with none set = %v", refs)
		}
	})
	t.Run("two set", func(t *testing.T) {
		t.Setenv("HUMAGEN_HOME", t.TempDir())
		t.Setenv("OPENAI_API_KEY", "sk-openai-test")
		t.Setenv("GOOGLE_API_KEY", "google-test")
		var said lockedBuffer
		addr := startWith(t, "", &said, "-yes")
		// Agents answer on the first key read, in the built-in chain's
		// order, and the others are named once each, never a key.
		for _, line := range []string{
			"Model  openai, on the key in $OPENAI_API_KEY.",
			"google too, on the key in $GOOGLE_API_KEY, when the first cannot answer.\n",
		} {
			if !strings.Contains(said.String(), line) {
				t.Errorf("start did not say %q:\n%s", line, said.String())
			}
		}
		if s := said.String(); strings.Count(s, "on the key in") != 2 || strings.Contains(s, "sk-openai-test") || strings.Contains(s, "google-test") {
			t.Errorf("start's notes:\n%s", s)
		}
		ready, _ := getJSON(t, addr, "/api/v1/me")["ready"].(map[string]any)
		// A provider is set up, and the workspace has yet to choose an agent.
		if ready["ok"] != false || ready["cause"] != "no_agents" {
			t.Fatalf("ready = %v", ready)
		}
		providers := getJSON(t, addr, "/api/v1/model-providers")
		var declared []string
		for _, p := range providers["providers"].([]any) {
			if m := p.(map[string]any); m["source"] == "deployment" {
				declared = append(declared, m["name"].(string))
			}
		}
		// Model providers lists names sorted (ModelProviderChoices), not
		// in the order the keys were read.
		if !slices.Equal(declared, []string{"google", "openai"}) {
			t.Fatalf("declared = %v, want every key set", declared)
		}
		refs, _ := json.Marshal(providers["key_refs"])
		if string(refs) != `["env:OPENAI_API_KEY","env:GOOGLE_API_KEY"]` {
			t.Fatalf("key_refs = %s", refs)
		}
	})
}

// A spec that declares its own model keeps it: the environment adds none.
func TestAModelTheSpecDeclaresIsKept(t *testing.T) {
	cfg := spec.Config{Platforms: []spec.Platform{{Metadata: spec.Metadata{Name: "default"}, Spec: spec.PlatformSpec{Models: []spec.Model{envModel("ANTHROPIC_API_KEY")}}}}}
	if !declaresModels(cfg) || declaresModels(spec.Config{}) {
		t.Fatal("declaresModels")
	}
	added := withModels(spec.Config{Platforms: []spec.Platform{{Metadata: spec.Metadata{Name: "default"}}}}, "default", []spec.Model{envModel("GOOGLE_API_KEY")})
	if !declaresModels(added) || len(added.Platforms) != 2 || added.Platforms[1].Spec.Models[0].Name != "google" {
		t.Fatalf("withModels = %+v", added.Platforms)
	}
	b, err := spec.Block[spec.ModelBlock](added.Platforms[1].Spec.Models[0].Slot)
	if err != nil || b.Key.Ref != "env:GOOGLE_API_KEY" || added.Platforms[1].Spec.Models[0].Kind != "google" {
		t.Fatalf("the model start declares = %+v, %v", b, err)
	}
	// What is declared builds a provider and a key check that reads the
	// variable and keeps nothing.
	var set bool
	keys := credref.Resolver{LookupEnv: func(name string) (string, bool) {
		return "k", set && name == "GOOGLE_API_KEY"
	}}
	ext, err := fileExtensions(t.Context(), Options{}, added, keys, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := ext.Keys["google"]
	if ext.Providers["google"] == nil || check == nil {
		t.Fatalf("providers %v, keys %v", ext.ProviderNames(), ext.Keys)
	}
	if err := check(t.Context()); err == nil {
		t.Fatal("an unset key reads")
	}
	set = true
	if err := check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if modelKeyCheck(spec.ModelBlock{Vertex: &spec.Vertex{Project: "p", Location: "us-central1"}}, keys) != nil {
		t.Fatal("Vertex, on the environment's credentials, has a key check")
	}
}

// Every first run is seeded the same, the questions asked or not: the one
// alert rule, and no demo project. -seed=false seeds nothing.
func TestEveryFirstRunSeedsTheSameAndNoProject(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GOOGLE_API_KEY"} {
		t.Setenv(name, "")
	}
	seeded := func(t *testing.T, addr string) (rules, projects []string) {
		t.Helper()
		for _, r := range getJSON(t, addr, "/api/v1/alert-rules")["rules"].([]any) {
			rules = append(rules, r.(map[string]any)["name"].(string))
		}
		for _, p := range getJSON(t, addr, "/api/v1/projects")["projects"].([]any) {
			projects = append(projects, p.(map[string]any)["name"].(string))
		}
		return rules, projects
	}
	setupDocker = func(context.Context) error { return nil }
	t.Cleanup(func() { setupDocker = dockerDaemon("", "") })
	for name, run := range map[string]struct {
		stdin string
		args  []string
		rules string
	}{
		"-yes":          {"", []string{"-yes"}, "[any-run-fails]"},
		"the questions": {"\n\nn\nn\nn\n", []string{"-setup"}, "[any-run-fails]"},
		"-seed=false":   {"", []string{"-yes", "-seed=false"}, "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HUMAGEN_HOME", t.TempDir())
			rules, projects := seeded(t, startFor(t, run.stdin, run.args...))
			if got := "[" + strings.Join(rules, " ") + "]"; got != run.rules {
				t.Errorf("rules = %s, want %s", got, run.rules)
			}
			if slices.Contains(projects, "Launch") {
				t.Errorf("a demo project was seeded: %v", projects)
			}
		})
	}
}

// Setup says what start will find before its first question: whether Docker
// answers, and which model key the environment holds.
func TestSetupChecksDockerAndTheKeyFirst(t *testing.T) {
	env := func(set ...string) func(string) string {
		return func(name string) string {
			if slices.Contains(set, name) {
				return "k"
			}
			return ""
		}
	}
	var out bytes.Buffer
	setupChecks(&out, env("GOOGLE_API_KEY", "OPENAI_API_KEY"), func(context.Context) error { return nil })
	if s := out.String(); !strings.Contains(s, "Docker: answers") || !strings.Contains(s, "Model keys set: $OPENAI_API_KEY, $GOOGLE_API_KEY.\n") {
		t.Fatalf("all well:\n%s", s)
	}
	out.Reset()
	setupChecks(&out, env(), func(context.Context) error {
		return errors.New("the Docker daemon does not answer: connection refused")
	})
	if s := out.String(); !strings.Contains(s, "connection refused") || !strings.Contains(s, "-sandbox=local") || !strings.Contains(s, "none of $ANTHROPIC_API_KEY, $OPENAI_API_KEY, $GOOGLE_API_KEY is set") {
		t.Fatalf("nothing found:\n%s", s)
	}
	// The checks come before the first question.
	setupDocker = func(context.Context) error { return errors.New("not running") }
	t.Cleanup(func() { setupDocker = dockerDaemon("", "") })
	out.Reset()
	if err := runSetup(bufio.NewReader(strings.NewReader("")), &out, t.TempDir()+"/humagen.yaml"); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if docker, question := strings.Index(s, "Docker: not running"), strings.Index(s, "What should people see it called?"); docker < 0 || question < docker {
		t.Fatalf("the checks did not come first:\n%s", s)
	}
}

// A sandbox that could not be built, or whose daemon does not answer, says
// why when it is checked.
func TestASandboxThatCannotStartSaysWhy(t *testing.T) {
	why := errors.New("sandbox docker/runc is unavailable: docker not found")
	if err := (unavailable{err: why}).Check(t.Context()); !errors.Is(err, why) {
		t.Fatalf("unavailable = %v", err)
	}
	if err := (&imageLeaser{}).Check(t.Context()); err != nil {
		t.Fatalf("a leaser with no check = %v", err)
	}
	// Nothing listens there, whether or not this machine has a docker CLI.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := dockerDaemon("tcp://127.0.0.1:1", "")(ctx); err == nil {
		t.Fatal("a daemon nobody runs answers")
	}
}

// lockedBuffer is a buffer a running command writes to while a test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestSetupOmitsOptInFireworks(t *testing.T) {
	for _, preset := range modelPresets {
		if preset.kind == "fireworks" {
			t.Fatal("Fireworks alone cannot start the built-in agent")
		}
	}
	if slices.Contains(modelKeysSet(func(string) string { return "set" }), "FIREWORKS_API_KEY") {
		t.Fatal("first run must not enable Fireworks automatically")
	}
}

// said runs start as the person at a terminal would, args and all, and
// returns what it said and the pages it opened.
func said(t *testing.T, args ...string) (string, []string) {
	t.Helper()
	var opened []string
	startBrowser = func(page string) error { opened = append(opened, page); return nil }
	t.Cleanup(func() { startBrowser = openBrowser })
	web := t.TempDir()
	if err := os.WriteFile(web+"/index.html", []byte("<!doctype html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out lockedBuffer
	addr := startWith(t, "", &out, append(args, "-web", web)...)
	for i, page := range opened {
		opened[i] = strings.TrimPrefix(page, "http://"+addr)
	}
	if !strings.Contains(out.String(), "Humagen is running at http://"+addr+"\n") {
		t.Errorf("start did not say where it is:\n%s", out.String())
	}
	return out.String(), opened
}

// A first run asks nothing, says what it found, and opens the console on the
// next thing to do: the provider step with no key, and choosing the
// workspace's agent with one. A deployment that starts every workspace with
// the coordinator opens on a first question.
func TestAFirstStartOpensTheNextThingToDo(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GOOGLE_API_KEY"} {
		t.Setenv(name, "")
	}
	t.Run("no key", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HUMAGEN_HOME", home)
		out, opened := said(t, "-open")
		if !slices.Equal(opened, []string{"/get-started/provider"}) {
			t.Errorf("opened %v", opened)
		}
		if !strings.Contains(out, "Model  none yet") || !strings.Contains(out, "$OPENAI_API_KEY or $GOOGLE_API_KEY") {
			t.Errorf("said:\n%s", out)
		}
		if _, err := os.Stat(home + "/humagen.yaml"); !os.IsNotExist(err) {
			t.Errorf("start wrote humagen.yaml: %v", err)
		}
	})
	t.Run("a key", func(t *testing.T) {
		t.Setenv("HUMAGEN_HOME", t.TempDir())
		t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
		out, opened := said(t, "-open")
		if !slices.Equal(opened, []string{"/get-started/agents"}) {
			t.Errorf("opened %v", opened)
		}
		if !strings.Contains(out, "Model  anthropic, on the key in $ANTHROPIC_API_KEY") || strings.Contains(out, "sk-secret") {
			t.Errorf("said:\n%s", out)
		}
	})
	t.Run("a key and an agent", func(t *testing.T) {
		t.Setenv("HUMAGEN_HOME", t.TempDir())
		t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
		if _, opened := said(t, "-open", "-preinstall-builtins"); !slices.Equal(opened, []string{"/?ask=What+can+you+do+here%3F"}) {
			t.Errorf("opened %v", opened)
		}
	})
	// A run nobody watches at a desktop opens nothing.
	for _, args := range [][]string{{"-yes"}, {"-open=false"}, nil} {
		t.Run(strings.Join(args, " ")+" opens nothing", func(t *testing.T) {
			t.Setenv("HUMAGEN_HOME", t.TempDir())
			if _, opened := said(t, args...); len(opened) != 0 {
				t.Errorf("opened %v", opened)
			}
		})
	}
	// A later run says where it is, and none of what a first one found.
	t.Run("a later run", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HUMAGEN_HOME", home)
		if err := runSetup(bufio.NewReader(strings.NewReader("\n\nn\nn\nn\n")), io.Discard, home+"/humagen.yaml"); err != nil {
			t.Fatal(err)
		}
		if out, opened := said(t); len(opened) != 0 || strings.Contains(out, "Model  ") {
			t.Errorf("opened %v, said:\n%s", opened, out)
		}
	})
}

// What is missing is said with what to do about it, and a browser that does
// not open leaves the address to open by hand.
func TestTheWelcomeSaysWhatIsMissing(t *testing.T) {
	var out bytes.Buffer
	l := listening{
		base: "http://127.0.0.1:8080", console: true, inMemory: true, keyed: []string{"OPENAI_API_KEY", "GOOGLE_API_KEY"},
		ready:   func(context.Context) platform.Readiness { return platform.Readiness{Cause: platform.ReadySandboxDown} },
		sandbox: func(context.Context) error { return errors.New("the Docker daemon does not answer") },
	}
	welcome{out: &out, first: true, browse: func(string) error { return errors.New("no browser") }}.say(t.Context(), l)
	for _, want := range []string{
		"Model  openai, on the key in $OPENAI_API_KEY", "google too, on the key in $GOOGLE_API_KEY",
		"Tools  off: the Docker daemon does not answer", "-sandbox=local", "$" + postgresURLEnv,
		"Open http://127.0.0.1:8080/?ask=",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("did not say %q:\n%s", want, out.String())
		}
	}
	// A run on a file checks no key: that may ask to unlock a keychain.
	l.ready = func(context.Context) platform.Readiness {
		t.Error("a later run read its keys")
		return platform.Readiness{}
	}
	welcome{out: io.Discard}.say(t.Context(), l)
}

// A browser is opened only where the person would see it.
func TestABrowserOpensOnlyAtADesktop(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		want bool
	}{
		{"darwin", nil, true},
		{"darwin", map[string]string{"SSH_CONNECTION": "x"}, false},
		{"darwin", map[string]string{"CI": "true"}, false},
		{"linux", nil, false},
		{"linux", map[string]string{"DISPLAY": ":0"}, true},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true},
		{"linux", map[string]string{"DISPLAY": ":10", "SSH_TTY": "/dev/pts/1"}, false},
	} {
		if got := atDesktop(func(k string) string { return c.env[k] }, c.goos); got != c.want {
			t.Errorf("%s %v = %v", c.goos, c.env, got)
		}
	}
}

// An address in use says what to do: open the Humagen there, or take a port.
func TestAnAddressInUseSaysWhatToDo(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	err = start(Options{ctx: t.Context()}, []string{"-addr", addr, "-sandbox", "unisolated"}, strings.NewReader(""), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "open http://"+addr) || !strings.Contains(err.Error(), "humagenctl start -addr 127.0.0.1:8090") {
		t.Fatalf("err = %v", err)
	}
}
