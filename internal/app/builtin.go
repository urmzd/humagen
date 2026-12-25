package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/urmzd/humagen/pkg/credref"
)

const builtinUsage = `usage: humagenctl builtin list [flags]
       humagenctl builtin install [AGENT...] [flags]
       humagenctl builtin remove AGENT... | --all [--force] [flags]

The built-in agents of a running server, through its API. A workspace needs
one agent, the coordinator (humagen); the others help it and are added by
name. Install with no name adds every one the workspace lacks.

Flags: --server URL (HUMAGEN_URL), --token REF (env:HUMAGEN_TOKEN), --json
Run humagenctl builtin VERB --help for a verb's flags.`

// builtinPackage is the package the API holds the built-in agents in, and
// builtinPackages every name it answers to, its own and those of the packages
// it took in, without their humagen/. A script written for one installs it.
const builtinPackage = "built-in"

var builtinPackages = []string{builtinPackage, "builtin", "core", "review", "code"}

type builtinOptions struct {
	verb, server, token string
	// name is the package, and agents those of it asked for: none is all.
	name                            string
	agents                          []string
	all, force, json, explicitToken bool
}

// builtinListing is the part of the API's StorePackage the text output shows.
// Every value is printed as the server answered it: nothing about an agent is
// worked out here.
type builtinListing struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Agents []struct {
		Name            string `json:"name"`
		Description     string `json:"description"`
		Part            string `json:"part"`
		Installed       bool   `json:"installed"`
		UpdateAvailable bool   `json:"update_available"`
		Taken           bool   `json:"taken"`
	} `json:"agents"`
}

func parseBuiltin(args []string, out io.Writer) (builtinOptions, error) {
	var c builtinOptions
	if len(args) == 0 {
		if _, err := fmt.Fprintln(out, builtinUsage); err != nil {
			return c, err
		}
		return c, errors.New("humagenctl builtin needs a verb: list, install or remove")
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		if _, err := fmt.Fprintln(out, builtinUsage); err != nil {
			return c, err
		}
		return c, flag.ErrHelp
	case "list", "install", "remove":
		c.verb = args[0]
	case "update":
		return c, errors.New("the API has no call that takes an update; humagenctl builtin list shows where one is offered")
	default:
		return c, errors.New("unknown builtin verb; choose list, install or remove")
	}
	fs := flag.NewFlagSet("builtin "+c.verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&c.server, "server", or(os.Getenv("HUMAGEN_URL"), "http://localhost:8080"), "Humagen API URL (HUMAGEN_URL)")
	fs.StringVar(&c.token, "token", defaultToken, tokenUsage)
	fs.BoolVar(&c.json, "json", false, "print the API response as JSON")
	if c.verb == "remove" {
		fs.BoolVar(&c.force, "force", false, "retire agents changed in the workspace too")
		fs.BoolVar(&c.all, "all", false, "remove every built-in agent, the coordinator included")
	}
	fs.Usage = func() {
		fs.SetOutput(out)
		names := map[string]string{"install": " [AGENT...]", "remove": " AGENT... | --all"}[c.verb]
		fmt.Fprintf(out, "usage: humagenctl builtin %s%s [flags]\n", c.verb, names)
		fs.PrintDefaults()
	}
	// Flags are read on either side of the names.
	var names []string
	for rest := args[1:]; ; {
		if err := fs.Parse(rest); err != nil {
			return c, err
		}
		if fs.NArg() == 0 {
			break
		}
		names = append(names, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "token" {
			c.explicitToken = true
		}
	})
	c.name = builtinPackage
	for _, name := range names {
		name = strings.TrimSpace(name)
		switch {
		case name == "":
			return c, errors.New("an agent's name is empty; humagenctl builtin list shows them")
		case !slices.Contains(builtinPackages, strings.TrimPrefix(name, "humagen/")):
			c.agents = append(c.agents, name)
		case len(names) > 1:
			return c, fmt.Errorf("%s is the whole package, not one of its agents; name it alone, or the agents you want", name)
		default:
			c.name, c.all = name, true
		}
	}
	switch {
	case c.verb == "list" && len(names) != 0:
		return c, errors.New("unexpected arguments; use humagenctl builtin list --help")
	case c.verb == "remove" && len(c.agents) == 0 && !c.all:
		return c, errors.New("humagenctl builtin remove needs an agent's name, or --all; humagenctl builtin list shows them")
	case c.all && len(c.agents) != 0:
		return c, errors.New("--all removes every built-in agent; leave the names out, or leave out --all")
	}
	if c.token != "" {
		ref, err := credref.Parse(c.token)
		if err != nil {
			return c, errors.New("--token must be a credential reference; use env:NAME, keychain:SERVICE/ACCOUNT or op://VAULT/ITEM/FIELD")
		}
		c.token = ref.Raw
	}
	if strings.TrimSpace(c.server) == "" {
		return c, errors.New("no server address; set --server URL or HUMAGEN_URL")
	}
	u, err := url.Parse(c.server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return c, errors.New("--server (or HUMAGEN_URL) must be an http or https URL without credentials, query or fragment")
	}
	c.server = strings.TrimRight(c.server, "/")
	return c, nil
}

// builtinCmd sends one request to the running server and prints its
// answer. The server decides everything: what is installed, what an install
// adds and what a removal retires.
func builtinCmd(args []string, out io.Writer) error {
	c, err := parseBuiltin(args, out)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token, err := apiToken(ctx, c.server, c.token, c.explicitToken)
	if err != nil {
		return err
	}
	method, path := http.MethodGet, "/api/v1/store/packages"
	query := url.Values{}
	for _, name := range c.agents {
		query.Add("agent", name)
	}
	switch c.verb {
	case "install":
		method, path = http.MethodPost, path+"/"+url.PathEscape(c.name)+"/install"
	case "remove":
		method, path = http.MethodDelete, path+"/"+url.PathEscape(c.name)
		if c.force {
			query.Set("force", "true")
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	raw, err := c.request(ctx, token, method, path)
	if err != nil {
		return err
	}
	if c.json {
		_, err = fmt.Fprintln(out, string(raw))
		return err
	}
	switch c.verb {
	case "install":
		var res struct {
			Added []string `json:"added"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("decode install: %w", err)
		}
		_, err = fmt.Fprintf(out, "Installed: %s\n", agentNames(res.Added))
	case "remove":
		var res struct {
			Retired []string `json:"retired"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("decode removal: %w", err)
		}
		_, err = fmt.Fprintf(out, "Removed: %s\n", agentNames(res.Retired))
	default:
		var res struct {
			Packages []builtinListing `json:"packages"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("decode packages: %w", err)
		}
		if len(res.Packages) == 0 {
			_, err = fmt.Fprintln(out, "This server ships no built-in agents.")
			return err
		}
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "AGENT\tPART\tINSTALLED\tDESCRIPTION")
		for _, p := range res.Packages {
			for _, a := range p.Agents {
				state := "no"
				switch {
				case a.Installed && a.UpdateAvailable:
					state = "yes, update available"
				case a.Installed:
					state = "yes"
				case a.Taken:
					state = "name taken"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", a.Name, a.Part, state, a.Description)
			}
		}
		err = w.Flush()
	}
	return err
}

// agentNames is a list of agent names as one clause.
func agentNames(names []string) string {
	if len(names) == 0 {
		return "nothing"
	}
	return strings.Join(names, ", ")
}

// request sends one call and returns the server's JSON unchanged. A refusal
// is returned with its status, the server's own words and what to do next.
// The token is only ever sent, never printed.
func (c builtinOptions) request(ctx context.Context, token, method, path string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.server+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		// The transport's error repeats the method and the address.
		return nil, fmt.Errorf("%w; is the server running? Set its address with --server URL or HUMAGEN_URL", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 1<<20 {
		return nil, errors.New("API response exceeds 1 MiB")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		hint := ""
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			hint = signInHint
		case http.StatusForbidden:
			need := "agents:write"
			if c.verb == "list" {
				need = "agents:read"
			}
			hint = "; this token lacks " + need + ", use one that has it with --token REF or HUMAGEN_TOKEN"
		case http.StatusNotFound:
			hint = "; this server has no built-in agents, check --server or HUMAGEN_URL"
			if c.verb != "list" {
				hint = "; humagenctl builtin list shows the agents this server has"
			}
		case http.StatusConflict:
			if c.verb == "remove" && !c.force {
				hint = "; pass --force to retire agents changed in the workspace too"
			}
		}
		return nil, fmt.Errorf("%s %s: HTTP %d: %s%s", method, path, resp.StatusCode, strings.Join(strings.Fields(problemText(string(data))), " "), hint)
	}
	if !json.Valid(data) {
		return nil, errors.New("the API returned invalid JSON; check that --server or HUMAGEN_URL is a Humagen server")
	}
	return json.RawMessage(data), nil
}
