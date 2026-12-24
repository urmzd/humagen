package app

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	builtinListJSON    = `{"packages":[{"name":"built-in","title":"Built-in","description":"Humagen's own agents.","version":"sha256:1","installed":true,"agents":[{"name":"humagen","part":"coordinator","description":"Answers.","installed":true,"customized":false,"update_available":false,"taken":false},{"name":"housekeeper","part":"recommended","description":"Keeps order.","installed":true,"customized":true,"update_available":true,"taken":false},{"name":"writer","part":"optional","description":"Writes.","installed":false,"customized":false,"update_available":false,"taken":true},{"name":"coder","part":"optional","description":"Codes.","installed":false,"customized":false,"update_available":false,"taken":false}],"missing":["coder"],"extra":"kept"}]}`
	builtinInstallJSON = `{"package":{"name":"built-in","title":"Built-in","description":"","version":"sha256:1","installed":true,"agents":[],"missing":[]},"added":["coder","qa-reviewer"]}`
	builtinRemoveJSON  = `{"package":{"name":"built-in","title":"Built-in","description":"","version":"sha256:1","installed":true,"agents":[],"missing":["coder"]},"retired":["coder"],"customized":[]}`
)

// builtinAPI plays the routes of the API the command calls. The token
// "reader" may only list, the housekeeper was changed in the workspace, and
// there is no agent called poet.
func builtinAPI(t *testing.T, requests *[]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests = append(*requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		problem := func(status int, detail string) {
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"status":%d,"detail":%q}`, status, detail)
		}
		if r.Method != http.MethodGet && r.Header.Get("Authorization") == "Bearer reader" {
			problem(http.StatusForbidden, "agents:write is required")
			return
		}
		agents := r.URL.Query()["agent"]
		switch {
		case r.Method == http.MethodGet:
			fmt.Fprint(w, builtinListJSON)
		case slices.Contains(agents, "poet"):
			problem(http.StatusNotFound, `Built-in has no agent "poet"`)
		case r.Method == http.MethodPost:
			fmt.Fprint(w, builtinInstallJSON)
		case slices.Contains(agents, "housekeeper") && r.URL.Query().Get("force") != "true":
			problem(http.StatusConflict, "@housekeeper has changes made in this workspace")
		default:
			fmt.Fprint(w, builtinRemoveJSON)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestBuiltinAPI(t *testing.T) {
	const pkg = "/api/v1/store/packages"
	tests := []struct {
		name    string
		args    []string
		token   string
		request string
		output  string
		// fails holds what the error must say; empty is success.
		fails []string
	}{
		{name: "list text", args: []string{"list"}, request: "GET " + pkg + " ", output: "AGENT        PART         INSTALLED              DESCRIPTION\nhumagen      coordinator  yes                    Answers.\nhousekeeper  recommended  yes, update available  Keeps order.\nwriter       optional     name taken             Writes.\ncoder        optional     no                     Codes.\n"},
		{name: "list json", args: []string{"list", "--json"}, token: "secret-token", request: "GET " + pkg + " Bearer secret-token", output: builtinListJSON + "\n"},
		{name: "install one", args: []string{"install", "coder"}, request: "POST " + pkg + "/built-in/install?agent=coder ", output: "Installed: coder, qa-reviewer\n"},
		{name: "install two, flag last", args: []string{"install", "humagen", "housekeeper", "--json"}, request: "POST " + pkg + "/built-in/install?agent=humagen&agent=housekeeper ", output: builtinInstallJSON + "\n"},
		{name: "install all", args: []string{"install"}, request: "POST " + pkg + "/built-in/install ", output: "Installed: coder, qa-reviewer\n"},
		{name: "install by an old package's name", args: []string{"install", "humagen/core"}, request: "POST " + pkg + "/humagen%2Fcore/install ", output: "Installed: coder, qa-reviewer\n"},
		{name: "remove one", args: []string{"remove", "coder"}, request: "DELETE " + pkg + "/built-in?agent=coder ", output: "Removed: coder\n"},
		{name: "remove all", args: []string{"remove", "--all", "--json"}, request: "DELETE " + pkg + "/built-in ", output: builtinRemoveJSON + "\n"},
		{name: "remove customized", args: []string{"remove", "housekeeper"}, request: "DELETE " + pkg + "/built-in?agent=housekeeper ", fails: []string{"HTTP 409", "@housekeeper has changes", "pass --force"}},
		{name: "remove forced", args: []string{"remove", "housekeeper", "--force"}, request: "DELETE " + pkg + "/built-in?agent=housekeeper&force=true ", output: "Removed: coder\n"},
		{name: "forbidden", args: []string{"install", "coder"}, token: "reader", request: "POST " + pkg + "/built-in/install?agent=coder Bearer reader", fails: []string{"HTTP 403", "agents:write", "--token REF or HUMAGEN_TOKEN"}},
		{name: "unknown agent", args: []string{"install", "poet"}, request: "POST " + pkg + "/built-in/install?agent=poet ", fails: []string{"HTTP 404", "no agent", "humagenctl builtin list"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests []string
			server := builtinAPI(t, &requests)
			// HUMAGEN_URL also verifies that the environment default is used.
			t.Setenv("HUMAGEN_URL", server.URL)
			t.Setenv("HUMAGEN_TOKEN", tt.token)
			var out bytes.Buffer
			err := builtinCmd(tt.args, &out)
			if len(requests) != 1 || requests[0] != tt.request {
				t.Errorf("requests = %q; want %q", requests, tt.request)
			}
			if len(tt.fails) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				if out.String() != tt.output {
					t.Errorf("output = %q; want %q", out.String(), tt.output)
				}
				return
			}
			if err == nil {
				t.Fatalf("no error; output %q", out.String())
			}
			for _, want := range tt.fails {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not say %q", err, want)
				}
			}
			if tt.token != "" && strings.Contains(err.Error()+out.String(), tt.token) {
				t.Errorf("the token is printed: %q", err)
			}
			if out.Len() != 0 {
				t.Errorf("output on failure = %q", out.String())
			}
		})
	}
}

func TestBuiltinRefusedBeforeAnyRequest(t *testing.T) {
	tests := []struct {
		name string
		args []string
		url  string
		want string
	}{
		{name: "no server address", args: []string{"list", "--server", ""}, want: "no server address; set --server URL or HUMAGEN_URL"},
		{name: "server address not a URL", args: []string{"list"}, url: "localhost:8080", want: "--server (or HUMAGEN_URL) must be an http or https URL"},
		{name: "no verb", want: "needs a verb"},
		{name: "unknown verb", args: []string{"upgrade"}, want: "unknown builtin verb"},
		{name: "update", args: []string{"update", "core"}, want: "no call that takes an update"},
		{name: "nothing named to remove", args: []string{"remove"}, want: "needs an agent's name, or --all"},
		{name: "names and all", args: []string{"remove", "coder", "--all"}, want: "leave the names out"},
		{name: "a package among agents", args: []string{"install", "coder", "core"}, want: "core is the whole package"},
		{name: "list with a name", args: []string{"list", "core"}, want: "unexpected arguments"},
		{name: "force on install", args: []string{"install", "core", "--force"}, want: "flag provided but not defined"},
		{name: "raw token", args: []string{"list", "--token", "raw-secret-value"}, want: "--token must be a credential reference"},
		{name: "token unset", args: []string{"list", "--token", "env:HUMAGEN_STORE_TEST_UNSET"}, want: "resolve --token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests []string
			server := builtinAPI(t, &requests)
			t.Setenv("HUMAGEN_URL", or(tt.url, server.URL))
			t.Setenv("HUMAGEN_TOKEN", "")
			var out bytes.Buffer
			err := builtinCmd(tt.args, &out)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want %q", err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), "raw-secret-value") {
				t.Errorf("the token is printed: %q", err)
			}
			if len(requests) != 0 {
				t.Errorf("requests = %q; want none", requests)
			}
		})
	}
}

func TestBuiltinUnreachableServerSaysHowToSetIt(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	t.Setenv("HUMAGEN_TOKEN", "")
	err := builtinCmd([]string{"list", "--server", server.URL}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--server URL or HUMAGEN_URL") {
		t.Errorf("error = %v", err)
	}
}

func TestBuiltinHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"help"}, {"list", "--help"}, {"remove", "--help"}} {
		var out bytes.Buffer
		if err := builtinCmd(args, &out); !errors.Is(err, flag.ErrHelp) {
			t.Errorf("%v: error = %v; want flag.ErrHelp", args, err)
		}
		if !strings.Contains(out.String(), "usage: humagenctl builtin") {
			t.Errorf("%v: help = %q", args, out.String())
		}
	}
}
