package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

const (
	cliVerifier  = "a-verifier-only-the-command-holds-0123456789"
	cliTestState = "a-state-the-command-made"
)

func cliQuery(port string) url.Values {
	sum := sha256.Sum256([]byte(cliVerifier))
	q := url.Values{"challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "state": {cliTestState}}
	switch port {
	case "":
	case "app":
		q.Set("app", "1")
	default:
		q.Set("port", port)
	}
	return q
}

var (
	onwardLink = regexp.MustCompile(`<meta http-equiv="refresh" content="0;url=([^"]+)">`)
	shownCode  = regexp.MustCompile(`<code>([^<]+)</code>`)
)

// page asks for a page as a browser does, and returns its body.
func (f *fixture) page(t *testing.T, c *http.Client, method, address string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(raw)
}

func onward(t *testing.T, body string) *url.URL {
	t.Helper()
	m := onwardLink.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page goes nowhere: %s", body)
	}
	u, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// cliSignIn has Ada say yes to a command and sign in, and returns the page
// the sign-in ends on. answer adds to the callback the provider sends.
func (f *fixture) cliSignIn(t *testing.T, port, answer string) (*http.Response, string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	link := f.srv.URL + "/auth/cli?" + cliQuery(port).Encode()
	res, body := f.page(t, c, "GET", link)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `<form method="post">`) || onwardLink.MatchString(body) || len(res.Cookies()) != 0 {
		t.Fatalf("the question = %d, and must start nothing by itself: %s", res.StatusCode, body)
	}
	res, body = f.page(t, c, "POST", link)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("saying yes = %d: %s", res.StatusCode, body)
	}
	to := onward(t, body)
	if !strings.HasPrefix(to.String(), f.iss.URL+"/authorize") {
		t.Fatalf("yes goes to %s, not the provider", to)
	}
	q := to.Query()
	f.iss.OnToken = func(map[string]string) map[string]any {
		return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": f.iss.Sign(t, "00u-ada", clientID, map[string]any{
			"nonce": q.Get("nonce"), "name": "Ada", "org": "acme", "groups": []string{"humagen-viewers"},
		})}
	}
	return f.page(t, c, "GET", f.srv.URL+"/auth/callback?"+answer+"&state="+url.QueryEscape(q.Get("state")))
}

// cliCode is the code of a finished sign-in, sent to the command at port.
func (f *fixture) cliCode(t *testing.T) string {
	t.Helper()
	res, body := f.cliSignIn(t, "43210", "code=c")
	back := onward(t, body)
	if res.StatusCode != http.StatusOK || back.Scheme != "http" || back.Host != "127.0.0.1:43210" || back.Path != "/callback" || back.Query().Get("state") != cliTestState {
		t.Fatalf("the sign-in ended with %d at %s", res.StatusCode, back)
	}
	return back.Query().Get("code")
}

func (f *fixture) trade(t *testing.T, code, verifier string) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": verifier})
	res, out := f.do(t, nil, "POST", "/auth/cli/token", "", string(body))
	return res.StatusCode, out
}

func (f *fixture) cliToken(t *testing.T) string {
	t.Helper()
	status, out := f.trade(t, f.cliCode(t), cliVerifier)
	token, _ := out["token"].(string)
	if status != http.StatusOK || !strings.HasPrefix(token, cliTokenPrefix) {
		t.Fatalf("trading the code = %d %v", status, out)
	}
	return token
}

func TestHumagenctlSignsInAsThePersonInTheBrowser(t *testing.T) {
	st := state.NewMemory()
	f := newFixtureWith(t, platform.Config{Backends: platform.Backends{Shared: st}, RequirePrimaryPerson: true})
	f.authn.UsePrimarySignIn(f.p.People)
	token := f.cliToken(t)

	_, browser := f.do(t, f.signIn(t), "GET", "/api/v1/me", "", "")
	res, me := f.do(t, nil, "GET", "/api/v1/me", token, "")
	who, _ := me["principal"].(map[string]any)
	if res.StatusCode != http.StatusOK || who["kind"] != "user" || who["subject"] != browser["principal"].(map[string]any)["subject"] {
		t.Fatalf("the command is %v (%d), the browser %v", who, res.StatusCode, browser["principal"])
	}
	// It is a person's token, and holds what the policy grants them: nothing yet.
	if res, _ := f.do(t, nil, "GET", "/api/v1/clients", token, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("an ungranted person read the clients: %d", res.StatusCode)
	}
	// It is no cookie, and a cookie is no token.
	r := httptest.NewRequest("GET", "/api/v1/me", nil)
	r.AddCookie(&http.Cookie{Name: "humagen_session", Value: strings.TrimPrefix(token, cliTokenPrefix)})
	if _, err := f.authn.Authenticate(r); err == nil {
		t.Fatal("a command's token signed a browser in")
	}
	// What only a browser may do stays the browser's.
	if res, _ := f.do(t, nil, "POST", "/api/v1/me/vault/lookup", token, `{}`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a command's token reached the vault: %d", res.StatusCode)
	}

	if err := people.DisableSignIn(t.Context(), st, "acme", who["subject"].(string)); err != nil {
		t.Fatal(err)
	}
	if res, _ := f.do(t, nil, "GET", "/api/v1/me", token, ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a disabled person's command still signs in: %d", res.StatusCode)
	}
}

func TestHumagenctlHoldsThePersonsRoles(t *testing.T) {
	f := newFixture(t)
	token := f.cliToken(t)
	if res, _ := f.do(t, nil, "GET", "/api/v1/clients", token, ""); res.StatusCode != http.StatusOK {
		t.Fatalf("a viewer's command could not read: %d", res.StatusCode)
	}
	if res, _ := f.do(t, nil, "POST", "/api/v1/agents", token, helperSpec); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a viewer's command wrote: %d", res.StatusCode)
	}
}

func TestACodeIsTradedOnceAndOnlyByTheCommandThatAsked(t *testing.T) {
	f := newFixture(t)
	code := f.cliCode(t)
	if status, out := f.trade(t, code, "another-verifier"); status != http.StatusBadRequest || out["code"] != "cli_code_invalid" {
		t.Fatalf("a stolen code = %d %v", status, out)
	}
	if status, _ := f.trade(t, code, cliVerifier); status != http.StatusBadRequest {
		t.Fatalf("a code tried with the wrong verifier was left to try again: %d", status)
	}
	code = f.cliCode(t)
	if status, _ := f.trade(t, code, cliVerifier); status != http.StatusOK {
		t.Fatalf("the command's own code = %d", status)
	}
	if status, _ := f.trade(t, code, cliVerifier); status != http.StatusBadRequest {
		t.Fatalf("a code was traded twice: %d", status)
	}
	code = f.cliCode(t)
	f.authn.now = func() time.Time { return time.Now().Add(cliCodeTTL + time.Second) }
	if status, _ := f.trade(t, code, cliVerifier); status != http.StatusBadRequest {
		t.Fatalf("an expired code = %d", status)
	}
}

func TestACommandElsewhereIsShownACode(t *testing.T) {
	f := newFixture(t)
	res, body := f.cliSignIn(t, "", "code=c")
	m := shownCode.FindStringSubmatch(body)
	if res.StatusCode != http.StatusOK || m == nil || onwardLink.MatchString(body) {
		t.Fatalf("no code is shown (%d): %s", res.StatusCode, body)
	}
	if status, _ := f.trade(t, m[1], cliVerifier); status != http.StatusOK {
		t.Fatalf("the shown code = %d", status)
	}
}

// The Humagen app listens on no port. It is opened at its own link, which is
// fixed here and never read from the address.
func TestTheAppIsOpenedAtItsOwnLink(t *testing.T) {
	f := newFixture(t)
	res, body := f.cliSignIn(t, "app", "code=c")
	back := onward(t, body)
	if res.StatusCode != http.StatusOK || back.Scheme != "humagen" || back.Host != "signed-in" || back.Query().Get("state") != cliTestState {
		t.Fatalf("the sign-in ended with %d at %s", res.StatusCode, back)
	}
	// What the app asks before it opens a browser, and no command is told.
	for port, want := range map[string]any{"app": "app", "43210": nil} {
		if _, out := f.do(t, nil, "GET", "/auth/cli?"+cliQuery(port).Encode(), "", "", "Accept", "application/json"); out["sign_in"] != "browser" || out["returns"] != want {
			t.Fatalf("the check with %s = %v", port, out)
		}
	}
	// The link a person presses when the page does not move on is the same.
	if want := `<a href="` + html.EscapeString(appLink) + `?`; !strings.Contains(body, want) {
		t.Fatalf("the page links nowhere: %s", body)
	}
	if status, out := f.trade(t, back.Query().Get("code"), cliVerifier); status != http.StatusOK || out["token"] == nil {
		t.Fatalf("the app's code = %d %v", status, out)
	}
	res, body = f.cliSignIn(t, "app", "error=access_denied")
	if back := onward(t, body); res.StatusCode != http.StatusForbidden || back.Scheme != "humagen" || back.Query().Get("error") != "refused" {
		t.Fatalf("a refusal = %d to %s", res.StatusCode, back)
	}
}

func TestACommandIsToldWhenItsSignInFails(t *testing.T) {
	f := newFixture(t)
	res, body := f.cliSignIn(t, "43210", "error=access_denied")
	if back := onward(t, body); res.StatusCode != http.StatusForbidden || back.Host != "127.0.0.1:43210" || back.Query().Get("error") != "refused" || back.Query().Get("state") != cliTestState {
		t.Fatalf("a refusal = %d to %s", res.StatusCode, back)
	}
}

func TestHumagenctlSignsOutOnTheServer(t *testing.T) {
	f := newFixture(t)
	token, other := f.cliToken(t), f.cliToken(t)
	if res, _ := f.do(t, nil, "POST", "/auth/logout", token, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d", res.StatusCode)
	}
	if res, _ := f.do(t, nil, "GET", "/api/v1/me", token, ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a signed-out token = %d", res.StatusCode)
	}
	if res, _ := f.do(t, nil, "GET", "/api/v1/me", other, ""); res.StatusCode != http.StatusOK {
		t.Fatalf("signing one command out ended another: %d", res.StatusCode)
	}
}

// A command's session ends as a browser's does, and the store keeps no token.
func TestACommandsSessionEnds(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	secret, err := s.first.signIns().startCLI(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}
	as := func(a *Authn) error {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		r.Header.Set("Authorization", "Bearer "+cliTokenPrefix+secret)
		_, err := a.Authenticate(r)
		return err
	}
	if err := as(s.second); err != nil {
		t.Fatalf("another replica refused the token: %v", err)
	}
	recs, err := s.st.Load(t.Context(), cliSessionsNamespace)
	if err != nil || len(recs) != 1 || strings.Contains(recs[0].Key+string(recs[0].Value), strings.SplitN(secret, ".", 2)[1]) {
		t.Fatalf("the store holds %v, %v", recs, err)
	}
	for range 4 {
		now = now.Add(7 * time.Hour)
		if err = as(s.first); err != nil {
			break
		}
	}
	if err == nil || now.Hour() != 13 {
		t.Fatalf("a session in use ended at %s (%v), want a day after sign-in", now, err)
	}
	if secret, err = s.first.signIns().startCLI(s.ada, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(sessionIdle)
	if as(s.first) == nil {
		t.Fatal("a session nobody used is still live")
	}
}

func TestOnlyACommandsOwnAddressStartsItsSignIn(t *testing.T) {
	f := newFixture(t)
	for name, change := range map[string]func(url.Values){
		"no challenge":    func(q url.Values) { q.Del("challenge") },
		"short challenge": func(q url.Values) { q.Set("challenge", "abc") },
		"no state":        func(q url.Values) { q.Del("state") },
		"a low port":      func(q url.Values) { q.Set("port", "80") },
		"an address":      func(q url.Values) { q.Set("port", "43210@evil.example") },
		"an empty port":   func(q url.Values) { q.Set("port", "") },
		"an app's link":   func(q url.Values) { q.Del("port"); q.Set("app", "evil://here") },
		"an app and port": func(q url.Values) { q.Set("app", "1") },
	} {
		q := cliQuery("43210")
		change(q)
		for _, method := range []string{"GET", "POST"} {
			if res, out := f.do(t, nil, method, "/auth/cli?"+q.Encode(), "", ""); res.StatusCode != http.StatusBadRequest || out["code"] != "cli_sign_in_invalid" {
				t.Errorf("%s: %s = %d %v", name, method, res.StatusCode, out)
			}
		}
	}
	link := "/auth/cli?" + cliQuery("43210").Encode()
	if res, _ := f.do(t, nil, "POST", link, "", "", "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
		t.Fatalf("another site said yes for the person: %d", res.StatusCode)
	}
	// What the command asks before it opens a browser.
	if res, out := f.do(t, nil, "GET", link, "", "", "Accept", "application/json"); res.StatusCode != http.StatusOK || out["sign_in"] != "browser" {
		t.Fatalf("the command's check = %d %v", res.StatusCode, out)
	}
	tailnet, err := NewTailscaleAuthn("127.0.0.1:8080", serveOrigin, "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	tailnet.handleCLI(w, tailnetRequest(link, "alice@example.com"))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "cli_sign_in_unsupported") {
		t.Fatalf("under Tailscale = %d %s", w.Code, w.Body)
	}
}
