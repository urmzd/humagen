package httpapi

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

// consoleOrigin is where the redirect tests say the console is served.
const consoleOrigin = "https://platform.example"

// browserOrigin is the origin a browser at consoleOrigin goes to when a
// response's Location is location, as the WHATWG URL Standard resolves it:
// leading and trailing C0 controls and spaces are dropped, every tab and
// newline is removed, and for these special schemes a backslash is a slash.
// Two slashes, however many more follow, start another host (the relative
// slash state), which Go's url package reads as a path. Only what a
// redirect test needs is here: http and https, userinfo, ports and
// non-special schemes, whose origin is "null"; ports are read as numbers.
func browserOrigin(location string) string {
	s := strings.TrimFunc(location, func(c rune) bool { return c <= 0x20 })
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	base := "https"
	if i := strings.IndexByte(s, ':'); i > 0 && isScheme(s[:i]) {
		scheme := strings.ToLower(s[:i])
		rest := s[i+1:]
		if scheme != "http" && scheme != "https" {
			return "null"
		}
		rest = strings.ReplaceAll(rest, "\\", "/")
		if scheme == base && !strings.HasPrefix(rest, "//") {
			return consoleOrigin // relative to the console, as "https:evil.test" is
		}
		return authority(scheme, strings.TrimLeft(rest, "/"))
	}
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.HasPrefix(s, "//") {
		return authority(base, strings.TrimLeft(s, "/"))
	}
	return consoleOrigin
}

func isScheme(s string) bool {
	for i, c := range s {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		other := c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'
		if !letter && (i == 0 || !other) {
			return false
		}
	}
	return s != ""
}

// authority is the origin of a host part that starts rest: up to its path,
// query or fragment, without userinfo, and without the scheme's own port.
func authority(scheme, rest string) string {
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		rest = rest[i+1:]
	}
	rest = strings.ToLower(rest)
	// The port as a number, as the port state reads it: "0443" is 443, and
	// the scheme's own port is no port at all.
	if i := strings.LastIndexByte(rest, ':'); i >= 0 && !strings.HasSuffix(rest, "]") {
		host, digits := rest[:i], rest[i+1:]
		port, err := strconv.Atoi(digits)
		switch {
		case digits == "":
			rest = host
		case err != nil || port > 65535:
			return "invalid"
		case port == map[string]int{"http": 80, "https": 443}[scheme]:
			rest = host
		default:
			rest = host + ":" + strconv.Itoa(port)
		}
	}
	return scheme + "://" + rest
}

// TestBrowserOriginIsTheBrowsers checks the helper against what a browser's
// own URL parser says: testdata/whatwg_locations.json was written by Node's
// WHATWG URL (`new URL(location, "https://platform.example/auth/login").origin`)
// for each location in it.
func TestBrowserOriginIsTheBrowsers(t *testing.T) {
	raw, err := os.ReadFile("testdata/whatwg_locations.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Location, Origin string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 30 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		if got := browserOrigin(c.Location); got != c.Origin {
			t.Errorf("browserOrigin(%q) = %q, a browser goes to %q", c.Location, got, c.Origin)
		}
	}
}

// assertStaysOnTheConsole fails when a browser following location would leave
// the console's origin.
func assertStaysOnTheConsole(t *testing.T, what, location string) {
	t.Helper()
	if got := browserOrigin(location); got != consoleOrigin {
		t.Errorf("%s: a browser follows Location %q to %s", what, location, got)
	}
}
