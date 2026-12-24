package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	nextPage = regexp.MustCompile(`http-equiv="refresh" content="0;url=([^"]+)"`)
	codeOn   = regexp.MustCompile(`<code>([^<]+)</code>`)
)

// signInAs is a browser in which persona says yes to humagenctl and signs in
// with the development provider. It returns the page it ends on.
func signInAs(link, persona string) (string, error) {
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	var res *http.Response
	read := func(method, address string, form url.Values) (string, error) {
		req, err := http.NewRequest(method, address, strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if res, err = browser.Do(req); err != nil {
			return "", err
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		return string(raw), err
	}
	onward := func(page string) (string, error) {
		m := nextPage.FindStringSubmatch(page)
		if m == nil {
			return "", errors.New("the page goes nowhere: " + page)
		}
		return html.UnescapeString(m[1]), nil
	}
	if _, err := read("GET", link, nil); err != nil {
		return "", err
	}
	page, err := read("POST", link, nil)
	if err != nil {
		return "", err
	}
	provider, err := onward(page)
	if err != nil {
		return "", err
	}
	if _, err := read("GET", provider, nil); err != nil {
		return "", err
	}
	form := res.Request.URL.Query()
	form.Set("persona", persona)
	authorize := *res.Request.URL
	authorize.RawQuery = ""
	if page, err = read("POST", authorize.String(), form); err != nil || codeOn.MatchString(page) {
		return page, err
	}
	if link, err = onward(page); err != nil {
		return "", err
	}
	return read("GET", link, nil)
}

// kept is a keychain a test can look in.
type kept map[string]string

func (k kept) logins(t *testing.T, persona string) (*logins, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, say bytes.Buffer
	l := newLogins(strings.NewReader(""), &out, &say)
	l.desktop, l.wait = true, 20*time.Second
	l.keychain = func() error { return nil }
	l.keep = func(_ context.Context, service, account, value string) (string, error) {
		k[service+"/"+account] = value
		return "keychain:" + service + "/" + account, nil
	}
	l.forget = func(_ context.Context, service, account string) error {
		delete(k, service+"/"+account)
		return nil
	}
	l.read = func(_ context.Context, ref string) (string, error) {
		if v := k[strings.TrimPrefix(ref, "keychain:")]; v != "" {
			return v, nil
		}
		return "", errors.New("nothing there")
	}
	l.open = func(link string) error {
		go func() {
			if page, err := signInAs(link, persona); err != nil || !strings.Contains(page, "Return to the terminal") {
				t.Errorf("the browser ended on %q, %v", page, err)
			}
		}()
		return nil
	}
	return &l, &out, &say
}

func meAs(t *testing.T, address, token string) int {
	t.Helper()
	req, err := http.NewRequest("GET", address+"/api/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func hermeticLogins(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HUMAGEN_HOME", home)
	t.Setenv("HUMAGEN_TOKEN", "")
	t.Setenv("HUMAGEN_URL", "")
	return filepath.Join(home, "logins")
}

func TestLoginKeepsATokenInTheKeychainUntilLogout(t *testing.T) {
	dir := hermeticLogins(t)
	server := mockServer(t, "")
	keys := kept{}
	l, out, say := keys.logins(t, "mock-admin")
	if err := l.login([]string{"--server", server + "/"}); err != nil {
		t.Fatalf("login: %v\n%s", err, say)
	}
	if !strings.Contains(say.String(), "Signed in to "+server+" as Ada Admin (admin)") || out.Len() != 0 {
		t.Fatalf("login said %q and printed %q", say, out)
	}
	first := keys["humagen-login/"+loginAccount(server)]
	if len(keys) != 1 || meAs(t, server, first) != http.StatusOK {
		t.Fatalf("the keychain holds %d entries, or one the server refuses", len(keys))
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	raw, err := os.ReadFile(files[0])
	if err != nil || len(files) != 1 || strings.Contains(string(raw)+say.String(), first) {
		t.Fatalf("the token was written beside the keychain, or said: %v %v", files, err)
	}

	// Signing in again ends the sign-in it replaces.
	if err := l.login([]string{"--server", server}); err != nil {
		t.Fatal(err)
	}
	second, err := l.current(t.Context(), server)
	if err != nil || second == first || meAs(t, server, second) != http.StatusOK || meAs(t, server, first) != http.StatusUnauthorized {
		t.Fatalf("the sign-in replaced is still live, or the new one is not: %v", err)
	}

	if err := l.logout([]string{"--server", server}); err != nil {
		t.Fatal(err)
	}
	if files, _ = filepath.Glob(filepath.Join(dir, "*")); len(keys)+len(files) != 0 || meAs(t, server, second) != http.StatusUnauthorized {
		t.Fatalf("logout left %v and %v, or a live token", keys, files)
	}
}

func TestEveryCommandUsesTheSignIn(t *testing.T) {
	dir := hermeticLogins(t)
	server := mockServer(t, "")
	l, _, say := kept{}.logins(t, "mock-admin")
	if err := l.login([]string{"--server", server, "--store", "file"}); err != nil {
		t.Fatalf("login: %v\n%s", err, say)
	}
	info, err := os.Stat(l.path(server))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the token's file: %v, %v", info, err)
	}
	if info, err = os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("its directory: %v, %v", info, err)
	}

	var out bytes.Buffer
	if err := storeCmd([]string{"list", "--server", server}, &out); err != nil || !strings.Contains(out.String(), "The store has no packages") {
		t.Fatalf("store list: %v\n%s", err, &out)
	}
	out.Reset()
	if err := apiCmd([]string{"/api/v1/me", "--server", strings.ToUpper(server[:4]) + server[4:]}, nil, &out); err != nil || !strings.Contains(out.String(), "mock-admin") {
		t.Fatalf("api: %v\n%s", err, &out)
	}
	// A write, with its body from standard input, then an answer with no body.
	out.Reset()
	if err := apiCmd([]string{"--server", server, "POST", "/api/v1/projects", "--data", "@-"}, strings.NewReader(`{"name":"Launch"}`), &out); err != nil || !strings.Contains(out.String(), "Launch") {
		t.Fatalf("api POST: %v\n%s", err, &out)
	}
	out.Reset()
	if err := apiCmd([]string{"delete", "/api/v1/projects/Launch", "--server", server}, nil, &out); err != nil {
		t.Fatalf("api DELETE: %v", err)
	}
	out.Reset()
	if err := tokenCmd([]string{"--server", server}, &out, io.Discard); err != nil || meAs(t, server, strings.TrimSpace(out.String())) != http.StatusOK {
		t.Fatalf("token: %v", err)
	}

	// A token given for one command wins, and one turned off is not sent.
	t.Setenv("HUMAGEN_TOKEN", "not-a-token")
	if err := apiCmd([]string{"/api/v1/me", "--server", server}, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("HUMAGEN_TOKEN did not win over the sign-in: %v", err)
	}
	t.Setenv("HUMAGEN_TOKEN", "")
	if err := apiCmd([]string{"/api/v1/me", "--server", server, "--token", ""}, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "humagenctl login") {
		t.Fatalf("--token '' sent the sign-in, or did not say how to sign in: %v", err)
	}
	// Another server is never sent it.
	seen := "unset"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("{}"))
	}))
	defer other.Close()
	if err := apiCmd([]string{"/api/v1/me", "--server", other.URL}, nil, io.Discard); err != nil || seen != "" {
		t.Fatalf("another server was sent %q, %v", seen, err)
	}
	// One that has ended is said, not sent as nobody.
	later := *l
	later.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, err := later.current(t.Context(), server); err == nil || !strings.Contains(err.Error(), "has ended; run humagenctl login") {
		t.Fatalf("an ended sign-in: %v", err)
	}
}

func TestLoginWithTheBrowserOnAnotherComputer(t *testing.T) {
	dir := hermeticLogins(t)
	server := mockServer(t, "")
	l, out, _ := kept{}.logins(t, "")
	l.open = func(string) error { return errors.New("opened a browser") }
	l.desktop = false
	said, say := io.Pipe()
	typed, in := io.Pipe()
	l.say, l.in = say, bufio.NewReader(typed)
	rest := make(chan string, 1)
	go func() {
		// Read what the person reads, and type what the browser shows them.
		lines := bufio.NewReader(said)
		for {
			line, err := lines.ReadString('\n')
			if err != nil {
				return
			}
			if link := strings.TrimSpace(line); strings.HasPrefix(link, server+"/auth/cli?") {
				if strings.Contains(link, "port=") {
					t.Errorf("a link for another computer names a port: %s", link)
				}
				page, err := signInAs(link, "mock-viewer")
				m := codeOn.FindStringSubmatch(page)
				if err != nil || m == nil {
					t.Errorf("no code: %v %s", err, page)
					_ = in.Close()
					return
				}
				go func() { _, _ = io.WriteString(in, m[1]+"\n") }()
				break
			}
		}
		raw, _ := io.ReadAll(lines)
		rest <- string(raw)
	}()
	if err := l.login([]string{"--server", server, "--store", "print"}); err != nil {
		t.Fatal(err)
	}
	_ = say.Close()
	token := strings.TrimSpace(out.String())
	if meAs(t, server, token) != http.StatusOK {
		t.Fatalf("printed %q, which the server refuses", out)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*")); len(files) != 0 || strings.Contains(<-rest, token) {
		t.Fatalf("--store print kept %v, or said the token", files)
	}
}

func TestLoginSaysWhyItCannotSignIn(t *testing.T) {
	hermeticLogins(t)
	answer := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	unauthorized := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/me" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	noKeychain := func(l *logins) { l.keychain = func() error { return errors.New("no keychain") } }
	for name, tt := range map[string]struct {
		server string
		change func(*logins)
		want   string
	}{
		"in the clear": {server: "http://humagen.example.com", want: "must be https"},
		"no keychain":  {server: "https://humagen.example.com", change: noKeychain, want: "--store file"},
		"behind a proxy": {server: answer(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://accounts.example.com/", http.StatusFound)
		}), want: "a proxy in front of it"},
		"an older server": {server: answer(unauthorized(http.NotFound)), want: "upgrade the server"},
		"an older server's console": {server: answer(unauthorized(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<!doctype html>"))
		})), want: "upgrade the server"},
		"a proxy's sign-in": {server: answer(unauthorized(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"detail":"Tailscale signs people in to this server"}`))
		})), want: "Tailscale signs people in"},
	} {
		t.Run(name, func(t *testing.T) {
			l, _, _ := kept{}.logins(t, "")
			l.open = func(string) error { t.Error("opened a browser"); return nil }
			if tt.change != nil {
				tt.change(l)
			}
			if err := l.login([]string{"--server", tt.server}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
		})
	}
	// A server that takes everyone has nothing to sign in to, and a sign-in
	// kept from when it asked is in the way.
	l, _, say := kept{}.logins(t, "")
	open := answer(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"principal":{"subject":"dev","name":"Developer"}}`))
	})
	if _, err := l.save(t.Context(), open, storeFile, "ended", time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.current(t.Context(), open); err == nil {
		t.Fatal("a sign-in that has ended was used")
	}
	if err := l.login([]string{"--server", open}); err != nil || !strings.Contains(say.String(), "takes you as Developer with no token") {
		t.Fatalf("%v: %s", err, say)
	}
	if token, err := l.current(t.Context(), open); err != nil || token != "" {
		t.Fatalf("the ended sign-in is still in the way: %q, %v", token, err)
	}
}

func TestATokenThatCannotBeKeptIsRevoked(t *testing.T) {
	hermeticLogins(t)
	server := mockServer(t, "")
	l, _, _ := kept{}.logins(t, "mock-admin")
	token := ""
	l.keep = func(_ context.Context, _, _, value string) (string, error) {
		token = value
		return "", errors.New("the keychain could not be written")
	}
	if err := l.login([]string{"--server", server}); err == nil || !strings.Contains(err.Error(), "--store file") {
		t.Fatalf("got %v", err)
	}
	if meAs(t, server, token) != http.StatusUnauthorized {
		t.Fatal("a token nobody holds is still live")
	}
}

func TestLogoutForgetsATokenTheServerWasNotToldOf(t *testing.T) {
	dir := hermeticLogins(t)
	keys := kept{}
	l, _, _ := keys.logins(t, "")
	const server = "http://127.0.0.1:1"
	if _, err := l.save(t.Context(), server, storeKeychain, "a-token", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := l.logout([]string{"--server", server}); err == nil || !strings.Contains(err.Error(), "forgotten here, but the server was not told") {
		t.Fatalf("got %v", err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*")); len(files)+len(keys) != 0 {
		t.Fatalf("left %v and %v", files, keys)
	}
}

func TestASignInIsFoundHoweverItsServerIsWritten(t *testing.T) {
	for _, same := range []string{"https://humagen.example.com", "HTTPS://Humagen.Example.com/", "https://humagen.example.com:443"} {
		if got, err := apiServer(same); err != nil || got != "https://humagen.example.com" {
			t.Errorf("%s is %q, %v", same, got, err)
		}
	}
	seen := map[string]string{}
	for _, server := range []string{"https://a.example.com", "http://a.example.com", "https://a.example.com:8443", "https://a.example.com/8443", "https://[::1]:8443", "https://" + strings.Repeat("a", 300)} {
		account := loginAccount(server)
		if other, taken := seen[account]; taken || len(account) > 128 || !keychainSafe.MatchString(account) {
			t.Errorf("%s is kept as %q, as is %q", server, account, other)
		}
		seen[account] = server
	}
}

func TestAPIRefusesWhatItWouldNotSend(t *testing.T) {
	hermeticLogins(t)
	for want, args := range map[string][]string{
		"needs a path":     {},
		"the method is":    {"TRACE", "/api/v1/me"},
		"starts with /api": {"https://humagen.example.com/api/v1/me"},
		"is not JSON":      {"/api/v1/me", "--data", "{"},
		"--token must be":  {"/api/v1/me", "--token", "raw-secret"},
	} {
		if err := apiCmd(args, strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", args, err, want)
		}
	}
}
