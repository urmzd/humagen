package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
)

// The machine listener serves the routes the Slack app calls, so the calls
// are read from its sources (apps/slack/src) and the adapter's
// (packages/adapter/src), offline, and each is made through the machine
// listener: a call added there without adding its route to machineRoutes
// fails here.
func TestMachineRoutesCoverEveryCallTheSlackAppMakes(t *testing.T) {
	calls := slackAppCalls(t, "../../apps/slack/src", "../../packages/adapter/src")
	if len(calls) < 25 {
		t.Fatalf("found %d calls, fewer than the app makes: the reader no longer understands its sources\n%v", len(calls), calls)
	}

	s := newIAPStandIn(t)
	a := newIAP(t, s, "", nil)
	tok, err := a.MintMachine("acme", "slack-app:T1", "Slack app", []auth.Permission{auth.RunsRead, auth.RunsWrite, auth.AgentsRead, auth.ClientsRead, auth.ProjectsRead})
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	_, h := (&Server{P: f.p, Authn: a, Log: slog.New(slog.DiscardHandler)}).Handlers()
	for _, c := range calls {
		method, path, _ := strings.Cut(c, " ")
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:9999"+strings.ReplaceAll(path, "{x}", "x1"), strings.NewReader("{}"))
		r.RemoteAddr = "127.0.0.1:5555"
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cancel()
		if w.Body.String() == "404 page not found\n" || w.Code == http.StatusUnauthorized {
			t.Errorf("the Slack app calls %s, which the machine listener does not serve: add its pattern to machineRoutes", c)
		}
	}
}

// slackAppCalls reads every API call in the TypeScript sources under dirs:
// a call is a method literal as a call's first argument, http("POST", path),
// and the path is a string, a template, a helper that makes one (at(id),
// answerPath(r)) or a template that starts with such a helper or a local
// holding one (`${to}/read`). Each is "METHOD /api/path", every ${...} as
// {x} and without its query. A path it cannot read fails the test, so the
// reader is taught a new form rather than skipping it.
func slackAppCalls(t *testing.T, dirs ...string) []string {
	t.Helper()
	sources := map[string]string{}
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.ts"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no sources in %s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, ".test.ts") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			sources[f] = string(b)
		}
	}
	// Helpers that make a path: const at = (id: string) => `/api/inbox/${...}`.
	helperDef := regexp.MustCompile("(?m)(?:export )?const (\\w+) = \\([^)]*\\)(?:: \\w+)? =>\\s*`")
	helpers := map[string]string{}
	for _, src := range sources {
		for _, m := range helperDef.FindAllStringSubmatchIndex(src, -1) {
			if tpl, ok := template(src[m[1]-1:]); ok && strings.HasPrefix(tpl, "/api/") {
				helpers[src[m[2]:m[3]]] = tpl
			}
		}
	}
	local := regexp.MustCompile(`const (\w+) = (\w+)\(`)
	call := regexp.MustCompile(`\(\s*"(GET|POST|PUT|DELETE|PATCH)",\s*`)
	var out []string
	for file, src := range sources {
		locals := map[string]string{}
		for _, m := range local.FindAllStringSubmatch(src, -1) {
			if tpl, ok := helpers[m[2]]; ok {
				locals[m[1]] = tpl
			}
		}
		for _, m := range call.FindAllStringSubmatchIndex(src, -1) {
			method, rest := src[m[2]:m[3]], src[m[1]:]
			var path string
			switch {
			case strings.HasPrefix(rest, `"`):
				end := strings.IndexByte(rest[1:], '"')
				path = rest[1 : end+1]
			case strings.HasPrefix(rest, "`"):
				tpl, ok := template(rest)
				if !ok {
					t.Fatalf("%s: a template the reader cannot close: %.60q", file, rest)
				}
				path = expand(tpl, helpers, locals)
			default:
				fn, _, ok := strings.Cut(rest, "(")
				tpl, known := helpers[fn]
				if !ok || !known {
					t.Fatalf("%s: a %s call whose path the reader cannot read: %.60q", file, method, rest)
				}
				path = tpl
			}
			path = normalize(path)
			if !strings.HasPrefix(path, "/api/") {
				t.Fatalf("%s: a %s call to %q, not an API path", file, method, path)
			}
			if c := method + " " + path; !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	slices.Sort(out)
	return out
}

// template is the body of the template literal src starts with, its ${...}
// kept whole, however deep their braces go.
func template(src string) (string, bool) {
	if !strings.HasPrefix(src, "`") {
		return "", false
	}
	depth := 0
	for i := 1; i < len(src); i++ {
		switch {
		case depth == 0 && src[i] == '`':
			return src[1:i], true
		case strings.HasPrefix(src[i:], "${"):
			depth++
			i++
		case depth > 0 && src[i] == '{':
			depth++
		case depth > 0 && src[i] == '}':
			depth--
		}
	}
	return "", false
}

// expand puts in place a template's leading ${local} or ${helper(...)}.
func expand(tpl string, helpers, locals map[string]string) string {
	if !strings.HasPrefix(tpl, "${") {
		return tpl
	}
	end := closing(tpl)
	expr := tpl[2:end]
	if v, ok := locals[expr]; ok {
		return v + tpl[end+1:]
	}
	if fn, _, ok := strings.Cut(expr, "("); ok {
		if v, ok := helpers[fn]; ok {
			return v + tpl[end+1:]
		}
	}
	return tpl
}

// closing is the index of the } that closes the ${ s starts with.
func closing(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(s) - 1
}

// normalize writes every ${...} as {x} and drops the query.
func normalize(path string) string {
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		if strings.HasPrefix(path[i:], "${") {
			i += closing(path[i+1:]) + 1
			b.WriteString("{x}")
			continue
		}
		b.WriteByte(path[i])
	}
	p, _, _ := strings.Cut(b.String(), "?")
	return p
}
