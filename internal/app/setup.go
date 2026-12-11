package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/spec"
)

// setupCmd is `humagenctl setup`: the first-run questions on their own.
func setupCmd(o Options, args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	missing := fs.Bool("if-missing", false, "keep an existing configuration when it is valid, and ask nothing")
	path := fs.String("o", "", "the spec file to write. Empty means humagen.yaml in HUMAGEN_HOME, else the user config directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" {
		p, err := specPath()
		if err != nil {
			return err
		}
		*path = p
	}
	if *missing {
		if _, err := os.Stat(*path); err == nil {
			cfg, err := loadSpec(o, *path)
			if err == nil {
				err = cfg.Check(o.kinds())
			}
			if err != nil {
				return fmt.Errorf("setup: the existing configuration %s is not valid: %w", *path, err)
			}
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return runSetup(bufio.NewReader(in), out, *path)
}

// modelPresets are the model providers setup offers by name.
var modelPresets = []struct {
	label, kind, name, baseURL, key string
}{
	{"Anthropic", "anthropic", "anthropic", "", "env:ANTHROPIC_API_KEY"},
	{"OpenAI", "openai", "openai", "", "env:OPENAI_API_KEY"},
	{"Google Gemini", "google", "google", "", "env:GOOGLE_API_KEY"},
	{"An OpenAI-compatible server, such as Ollama or vLLM", "openai", "local", "http://127.0.0.1:11434/v1", ""},
}

// runSetup asks for the deployment's choices and writes them to path as a
// System and a Platform document, keeping what is already there as each
// question's default. It never asks for a key, only where one is kept.
func runSetup(r *bufio.Reader, out io.Writer, path string) error {
	cfg, err := openSpec(path)
	if err != nil {
		return err
	}
	sys, plat := &cfg.System, &cfg.Platforms[0]
	q := asker{r: r, out: out}
	fmt.Fprintln(out, "Setting up Humagen. Press Enter to take the default in brackets. Nothing here asks for a key; you name where each one is kept.")
	setupChecks(out, setupEnv, setupDocker)

	if sys.Spec.Stores.Kind != "postgres" {
		fmt.Fprintln(out, "Memory storage loses runs and settings when the server stops. Configure Postgres to keep them across restarts.")
	}
	sys.Metadata.DisplayName = q.text("What should people see it called?", sys.Metadata.DisplayName, nonEmpty)
	// IAP is set up with its load balancer, whose backend service is its
	// audience, so setup does not offer it; a file that already uses it may
	// keep it, block and all.
	kinds, say := []string{"dev", "tailscale", "oidc"}, "dev (this machine only, no sign-in), tailscale or oidc"
	if sys.Spec.Auth.Kind == "iap" {
		kinds, say = append(kinds, "iap"), "dev (this machine only, no sign-in), tailscale, oidc or iap (as configured)"
	}
	kind := q.choose("Who may sign in? "+say, sys.Spec.Auth.Kind, kinds...)
	if kind != sys.Spec.Auth.Kind {
		sys.Spec.Auth.Slot = spec.Slot{Kind: kind}
	}
	if kind == "oidc" {
		b, _ := spec.Block[spec.OIDC](sys.Spec.Auth.Slot)
		b.Issuer = q.text("Issuer URL", b.Issuer, nonEmpty)
		b.ClientID = q.text("Client id", or(b.ClientID, "humagen"), nonEmpty)
		secret := ""
		if b.ClientSecret.Set() {
			secret = b.ClientSecret.Ref
		}
		b.ClientSecret = &spec.Ref{Ref: q.text("Where is the client secret?", or(secret, "env:HUMAGEN_OIDC_CLIENT_SECRET"), parseRef)}
		b.Audience = q.text("Audience of the API's access tokens", or(b.Audience, "humagen"), nonEmpty)
		sys.Spec.Auth.Block = spec.MustJSON(b)
	}

	have := map[string]bool{}
	for _, m := range plat.Spec.Models {
		have[m.Name] = true
	}
	if len(have) > 0 {
		fmt.Fprintf(out, "Model providers already declared: %d\n", len(have))
	}
	// Each model key the environment holds becomes a provider without a
	// question, as its preset would make it, unless the file already has a
	// provider of that name or one that reads that variable.
	for _, variable := range modelKeysSet(setupEnv) {
		m := envModel(variable)
		if have[m.Name] || readsKey(plat.Spec.Models, "env:"+variable) {
			continue
		}
		plat.Spec.Models = append(plat.Spec.Models, m)
		have[m.Name] = true
		fmt.Fprintf(out, "Added model provider %s, its key read from $%s when used.\n", m.Name, variable)
	}
	for q.yes("Add a model provider?", len(plat.Spec.Models) == 0) {
		for i, p := range modelPresets {
			fmt.Fprintf(out, "  %d. %s\n", i+1, p.label)
		}
		pr := modelPresets[q.number("Which one", 1, len(modelPresets))-1]
		name := q.text("Name agents will use for it", pr.name, func(v string) error {
			if have[v] {
				return fmt.Errorf("%q is already declared", v)
			}
			return nil
		})
		blk := spec.ModelBlock{}
		if pr.baseURL != "" {
			blk.BaseURL = q.text("Base URL", pr.baseURL, nil)
		}
		{
			ref := q.text("Where is its key? env:NAME, keychain:SERVICE[/ACCOUNT], op://VAULT/ITEM/FIELD, or blank for none", pr.key, func(v string) error {
				if v == "" {
					return nil
				}
				return parseRef(v)
			})
			if ref != "" {
				blk.Key = &spec.Ref{Ref: ref}
			}
		}
		plat.Spec.Models = append(plat.Spec.Models, spec.Model{
			Slot: spec.Slot{Kind: pr.kind, Block: spec.MustJSON(blk)}, ModelShared: spec.ModelShared{Name: name},
		})
		have[name] = true
	}

	for q.yes("Add an MCP tool provider?", false) {
		b := spec.MCP{Transport: q.choose("Transport", "http", "http", "stdio")}
		name := q.text("Name", "", nonEmpty)
		if b.Transport == "http" {
			b.Endpoint = q.text("URL", "", nonEmpty)
		} else {
			b.Endpoint = q.text("Command", "", nonEmpty)
			if a := q.text("Arguments, space separated", "", nil); a != "" {
				b.Args = strings.Fields(a)
			}
		}
		if ref := q.text("Where is its credential? (blank for none)", "", func(v string) error {
			if v == "" {
				return nil
			}
			return parseRef(v)
		}); ref != "" {
			b.Credential = &spec.Ref{Ref: ref}
			def := ""
			if b.Transport == "stdio" {
				def = "API_KEY"
			}
			b.CredentialAs = q.text("Sent as which variable or header (blank for a bearer token)", def, nil)
		}
		plat.Spec.Tools = append(plat.Spec.Tools, spec.Tool{Slot: spec.Slot{Kind: "mcp", Block: spec.MustJSON(b)}, ToolShared: spec.ToolShared{Name: name}})
		fmt.Fprintln(out, "  Its tools start pending. Humagen logs each one with its schema hash; add the ones you accept under accept.")
	}

	sl := plat.Spec.Surfaces.Slack
	switch {
	case q.yes("Answer in Slack too?", sl != nil && sl.Enabled):
		if sl == nil {
			sl = &spec.Slack{BotToken: &spec.Ref{Ref: "env:SLACK_BOT_TOKEN"}, AppToken: &spec.Ref{Ref: "env:SLACK_APP_TOKEN"}}
		}
		sl.Enabled = true
		fmt.Fprintln(out, "  `humagenctl install slack` does this for you. By hand: create the app from `humagenctl slack manifest`, install it, and make an app-level token with connections:write.")
		sl.Team = q.text("Slack team id (T...)", sl.Team, nonEmpty)
		sl.BotToken = &spec.Ref{Ref: q.text("Where is the bot token (xoxb-)?", sl.BotToken.Ref, parseRef)}
		sl.AppToken = &spec.Ref{Ref: q.text("Where is the app token (xapp-)?", sl.AppToken.Ref, parseRef)}
		if spec.ProxiedSignIn(kind) && (sl.HumagenClient != nil || sl.HumagenToken.Set()) {
			// The server gives the app it starts its own credential, and one
			// in the file would be refused.
			fmt.Fprintf(out, "  Under %s sign-in Humagen gives the Slack app its credential, so the one in the file is removed.\n", kind)
			sl.HumagenClient, sl.HumagenToken = nil, nil
		}
		if kind == "oidc" && !sl.UsesLocalMachine(kind) && !sl.HumagenToken.Set() {
			fmt.Fprintln(out, "  The app signs in to Humagen as a machine client of the identity provider, with client credentials.")
			c := sl.HumagenClient
			if c == nil {
				c = &spec.ClientCredentials{}
			}
			c.TokenURL = q.text("Its token URL", c.TokenURL, httpURL)
			c.ClientID = q.text("Its client id", or(c.ClientID, "humagen-slack"), nonEmpty)
			secret := "env:HUMAGEN_SLACK_CLIENT_SECRET"
			if c.ClientSecret.Set() {
				secret = c.ClientSecret.Ref
			}
			c.ClientSecret = &spec.Ref{Ref: q.text("Where is its client secret?", secret, parseRef)}
			sl.HumagenClient = c
		}
		plat.Spec.Surfaces.Slack = sl
	case sl != nil:
		sl.Enabled = false
	}
	if q.err != nil {
		return q.err
	}
	if err := cfg.Check(nil); err != nil {
		return err
	}
	if err := saveSpec(cfg, path); err != nil {
		return err
	}
	fmt.Fprintf(out, "Wrote %s. Edit it any time (docs/reference/spec.md); `humagenctl setup` asks again.\n", path)
	return nil
}

// setupDocker checks the Docker daemon the sandbox runs agents' tools in.
// A test may replace it.
var setupDocker = dockerDaemon("", "")

// setupEnv reads the environment setup looks for model keys in. A test may
// replace it.
var setupEnv = os.Getenv

// setupChecks say, before the first question, what humagenctl start finds on
// this machine: whether Docker answers, since agents' tools run in its
// sandbox, and which model key the environment holds (platform.ModelKeyEnv).
// They change nothing and ask nothing.
func setupChecks(out io.Writer, getenv func(string) string, docker func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := docker(ctx); err != nil {
		fmt.Fprintf(out, "  Docker: %v. Agents' tools refuse to run until it answers: start Docker Desktop or Colima, or start Humagen with -sandbox=local on this machine.\n", err)
	} else {
		fmt.Fprintln(out, "  Docker: answers. Agents' tools run in its sandbox.")
	}
	if found := modelKeysSet(getenv); len(found) > 0 {
		fmt.Fprintf(out, "  Model keys set: $%s. Setup adds a provider for each, and Humagen reads the key from it when used.\n", strings.Join(found, ", $"))
	} else {
		fmt.Fprintf(out, "  Model key: none of $%s is set. Export one before humagenctl start, or say below where yours is kept.\n", strings.Join(platform.ModelKeyEnv, ", $"))
	}
}

// readsKey reports whether any of models reads its key from ref.
func readsKey(models []spec.Model, ref string) bool {
	for _, m := range models {
		if b, err := spec.Block[spec.ModelBlock](m.Slot); err == nil && b.Key.Set() && b.Key.Ref == ref {
			return true
		}
	}
	return false
}

// openSpec reads the spec at path for a command that asks and writes it back,
// or starts one with a single workspace when there is no file yet.
func openSpec(path string) (spec.Config, error) {
	var cfg spec.Config
	if _, err := os.Stat(path); err == nil {
		if cfg, err = spec.Load(path); err != nil {
			return cfg, err
		}
	}
	cfg.System.Defaults()
	if len(cfg.Platforms) == 0 {
		cfg.Platforms = []spec.Platform{{Metadata: spec.Metadata{Name: cfg.System.Tenant()}}}
		if cfg.Platforms[0].Metadata.Name == "" {
			cfg.Platforms[0].Metadata.Name = "default"
		}
	}
	return cfg, nil
}

// saveSpec writes cfg to path, readable by its owner alone, replacing the file whole.
func saveSpec(cfg spec.Config, path string) error {
	b, err := spec.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return nil
}

func parseRef(v string) error { _, err := credref.Parse(v); return err }

func httpURL(v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("an http or https URL")
	}
	return nil
}

func nonEmpty(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("required")
	}
	return nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// asker reads answers one line at a time. At the end of input every question
// takes its default, so a script can pipe nothing and get the defaults.
type asker struct {
	r   *bufio.Reader
	out io.Writer
	eof bool
	err error
}

func (q *asker) line(prompt string) string {
	fmt.Fprint(q.out, prompt)
	if q.eof {
		fmt.Fprintln(q.out)
		return ""
	}
	s, err := q.r.ReadString('\n')
	if err == io.EOF {
		q.eof = true
		if s == "" {
			fmt.Fprintln(q.out)
		}
	} else if err != nil {
		q.eof, q.err = true, err
	}
	return strings.TrimSpace(s)
}

func (q *asker) text(prompt, def string, check func(string) error) string {
	for {
		v := q.line(fmt.Sprintf("%s [%s]: ", prompt, def))
		if v == "" {
			v = def
		}
		if check == nil {
			return v
		}
		err := check(v)
		if err == nil {
			return v
		}
		fmt.Fprintf(q.out, "  %v\n", err)
		if q.eof {
			q.err = fmt.Errorf("%s: %v", prompt, err)
			return v
		}
	}
}

func (q *asker) choose(prompt, def string, options ...string) string {
	return q.text(prompt, def, func(v string) error {
		for _, o := range options {
			if v == o {
				return nil
			}
		}
		return fmt.Errorf("one of %s", strings.Join(options, ", "))
	})
}

func (q *asker) yes(prompt string, def bool) bool {
	d := "y/N"
	if def {
		d = "Y/n"
	}
	for {
		switch strings.ToLower(q.line(fmt.Sprintf("%s [%s]: ", prompt, d))) {
		case "":
			return def
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
	}
}

func (q *asker) number(prompt string, lo, hi int) int {
	var n int
	q.text(prompt, fmt.Sprint(lo), func(v string) error {
		if _, err := fmt.Sscan(v, &n); err != nil || n < lo || n > hi {
			return fmt.Errorf("a number from %d to %d", lo, hi)
		}
		return nil
	})
	if n < lo || n > hi {
		n = lo
	}
	return n
}

func decodeStrict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
