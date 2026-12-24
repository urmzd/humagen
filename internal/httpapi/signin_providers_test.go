package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/auth/authtest"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

// waysIn is a server with GitHub and Slack beside its own issuer, where Ada
// is an operator by her person ID.
type waysIn struct {
	*fixture
	github *authtest.GitHub
	slack  *authtest.Issuer
	st     state.Store
	ada    string
}

func newWaysIn(t *testing.T) *waysIn {
	t.Helper()
	st := state.NewMemory()
	f := newFixtureWith(t, platform.Config{Backends: platform.Backends{Shared: st}, RequirePrimaryPerson: true})
	w := &waysIn{fixture: f, github: authtest.NewGitHub(t), slack: authtest.New(t), st: st}
	var err error
	if w.ada, err = f.p.People.SignIn(t.Context(), "acme", f.iss.URL, "00u-ada"); err != nil {
		t.Fatal(err)
	}
	pol, err := auth.ParsePolicy("test", fixtureRoles+fmt.Sprintf("grant operator to subject %q", w.ada))
	if err != nil {
		t.Fatal(err)
	}
	if f.authn.Verifier, err = auth.NewVerifier(t.Context(), auth.OIDCConfig{Issuer: f.iss.URL, ClientID: clientID, Audience: audience, Tenant: "acme", Policy: pol}); err != nil {
		t.Fatal(err)
	}
	f.authn.UsePrimarySignIn(f.p.People)
	f.authn.NameMainSignIn("Okta")
	gh, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "Iv1.humagen", ClientSecret: "s", Organizations: []string{"acme"}, URL: w.github.URL})
	if err != nil {
		t.Fatal(err)
	}
	sl, err := auth.NewSlack(t.Context(), auth.SlackConfig{ClientID: "1.2", ClientSecret: "s", Teams: []string{"T0ACME"}, Issuer: w.slack.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*auth.Provider{gh, sl} {
		if err := f.authn.OfferSignIn(p, "s"); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// visit gets a page as a browser does, and returns its status, where it goes
// on to and what it says.
func (w *waysIn) visit(t *testing.T, c *http.Client, address string) (int, string, string) {
	t.Helper()
	if strings.HasPrefix(address, "/") {
		address = w.srv.URL + address
	}
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/html")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Get("Location"), string(body)
}

// from starts a sign-in at the address a page gave, and checks it is one a
// provider would take.
func from(t *testing.T, address, prefix string) url.Values {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil || !strings.HasPrefix(address, prefix) {
		t.Fatalf("sent to %q, want %s", address, prefix)
	}
	q := u.Query()
	if q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("the sign-in has no state or PKCE: %v", q)
	}
	return q
}

func (w *waysIn) viaGitHub(t *testing.T, c *http.Client) (int, string, string) {
	t.Helper()
	_, to, _ := w.visit(t, c, "/auth/login?provider=github&return_to=/runs")
	q := from(t, to, w.github.URL+"/login/oauth/authorize")
	if q.Get("redirect_uri") != w.srv.URL+"/auth/callback/github" {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	return w.visit(t, c, "/auth/callback/github?code=the-code&state="+url.QueryEscape(q.Get("state")))
}

// issuerSigns has the server's own issuer sign in subject next, as of now.
func (w *waysIn) issuerSigns(t *testing.T, subject, nonce string) {
	w.iss.OnToken = func(map[string]string) map[string]any {
		return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": w.iss.Sign(t, subject, clientID, map[string]any{
			"nonce": nonce, "name": "Ada", "auth_time": time.Now().Unix(),
		})}
	}
}

func (w *waysIn) viaMain(t *testing.T, c *http.Client, subject string) {
	t.Helper()
	_, to, _ := w.visit(t, c, "/auth/login?provider=sso&return_to=/runs")
	q := from(t, to, w.iss.URL+"/authorize")
	if q.Has("max_age") || q.Has("prompt") {
		t.Fatalf("a plain sign-in asks for a fresh one: %v", q)
	}
	w.issuerSigns(t, subject, q.Get("nonce"))
	if status, to, _ := w.visit(t, c, "/auth/callback?code=c&state="+url.QueryEscape(q.Get("state"))); status != http.StatusFound || to != "/runs" {
		t.Fatalf("callback = %d to %q", status, to)
	}
}

func (w *waysIn) me(t *testing.T, c *http.Client) (int, string, int) {
	t.Helper()
	res, me := w.do(t, c, "GET", "/api/v1/me", "", "")
	who, _ := me["principal"].(map[string]any)
	subject, _ := who["subject"].(string)
	held, _ := me["permissions"].([]any)
	return res.StatusCode, subject, len(held)
}

// add goes through adding GitHub from Ada's settings, and returns where it
// ends.
func (w *waysIn) add(t *testing.T, c *http.Client, fresh string) string {
	t.Helper()
	res, out := w.do(t, c, "POST", "/api/v1/me/sign-ins/github", "", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("add = %d %v", res.StatusCode, out)
	}
	q := from(t, out["url"].(string), w.iss.URL+"/authorize")
	if q.Get("max_age") != "0" || q.Get("prompt") != "login" {
		t.Fatalf("adding a sign-in took the provider's old one: %v", q)
	}
	w.issuerSigns(t, fresh, q.Get("nonce"))
	status, to, page := w.visit(t, c, "/auth/callback?code=c&state="+url.QueryEscape(q.Get("state")))
	if status != http.StatusOK {
		return to
	}
	q = from(t, onward(t, page).String(), w.github.URL+"/login/oauth/authorize")
	if q.Get("prompt") != "select_account" {
		t.Fatalf("GitHub picks the account: %v", q)
	}
	_, to, _ = w.visit(t, c, "/auth/callback/github?code=the-code&state="+url.QueryEscape(q.Get("state")))
	return to
}

func TestAPersonChoosesHowToSignIn(t *testing.T) {
	w := newWaysIn(t)
	c := browser(t)
	res, out := w.do(t, nil, "GET", "/auth/providers", "", "")
	if got := fmt.Sprint(out["providers"]); res.StatusCode != 200 || got != "[map[id:sso name:Okta] map[id:github name:GitHub] map[id:slack name:Slack]]" {
		t.Fatalf("providers = %d %s", res.StatusCode, got)
	}
	// A link that sends a signed-out person to sign in asks, and keeps where
	// they were going.
	status, _, page := w.visit(t, c, "/auth/login?return_to=/go/session/abc")
	if status != 200 || strings.Count(page, "Continue with") != 3 || !strings.Contains(page, `href="/auth/login?provider=github&amp;return_to=%2Fgo%2Fsession%2Fabc"`) {
		t.Fatalf("%d %s", status, page)
	}
	if status, _, _ := w.visit(t, c, "/auth/login?provider=gitlab"); status != http.StatusBadRequest {
		t.Fatalf("a provider nobody configured: %d", status)
	}

	if status, to, _ := w.viaGitHub(t, c); status != http.StatusFound || to != "/runs" {
		t.Fatalf("GitHub = %d to %q", status, to)
	}
	status, octocat, held := w.me(t, c)
	if status != 200 || !people.ValidPersonID(octocat) || octocat == w.ada || held != 0 {
		t.Fatalf("GitHub signed in %q with %d permissions, %d", octocat, held, status)
	}

	// Slack.
	c = browser(t)
	_, to, _ := w.visit(t, c, "/auth/login?provider=slack")
	q := from(t, to, w.slack.URL+"/authorize")
	w.slack.OnToken = func(map[string]string) map[string]any {
		return map[string]any{"access_token": "xoxp", "token_type": "Bearer", "id_token": w.slack.Sign(t, "U0ADA", "1.2", map[string]any{"nonce": q.Get("nonce"), "https://slack.com/team_id": "T0ACME", "name": "Ada"})}
	}
	if status, _, _ := w.visit(t, c, "/auth/callback/slack?code=c&state="+url.QueryEscape(q.Get("state"))); status != http.StatusFound {
		t.Fatalf("Slack = %d", status)
	}
	if status, id, _ := w.me(t, c); status != 200 || id == octocat || id == w.ada {
		t.Fatalf("Slack signed in %q, %d", id, status)
	}
}

func TestOneWayToSignInIsNotAChoice(t *testing.T) {
	f := newFixture(t)
	if _, out := f.do(t, nil, "GET", "/auth/providers", "", ""); fmt.Sprint(out["providers"]) != "[]" {
		t.Fatalf("providers = %v", out)
	}
	res, _ := f.do(t, browser(t), "GET", "/auth/login", "", "", "Accept", "text/html")
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Location"), f.iss.URL) {
		t.Fatalf("login = %d", res.StatusCode)
	}
	if res, _ := f.do(t, f.signIn(t, "humagen-admins"), "POST", "/api/v1/me/sign-ins/github", "", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("add = %d", res.StatusCode)
	}
	// GitHub cannot say which tenant a person is in.
	gh, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "a", ClientSecret: "b", Organizations: []string{"acme"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.authn.OfferSignIn(gh, "b"); err == nil || !strings.Contains(err.Error(), "tenant claim") {
		t.Fatalf("a tenant claim: %v", err)
	}
}

func TestAnAnswerIsRedeemedOnlyWhereItWasAsked(t *testing.T) {
	w := newWaysIn(t)
	for name, at := range map[string]string{"the main callback": "/auth/callback", "another provider's": "/auth/callback/slack"} {
		t.Run(name, func(t *testing.T) {
			c := browser(t)
			_, to, _ := w.visit(t, c, "/auth/login?provider=github")
			q := from(t, to, w.github.URL)
			status, _, _ := w.visit(t, c, at+"?code=the-code&state="+url.QueryEscape(q.Get("state")))
			if status != http.StatusForbidden || len(w.github.Exchanged) != 0 {
				t.Fatalf("status %d, %d codes redeemed", status, len(w.github.Exchanged))
			}
			if status, _, _ := w.me(t, c); status != http.StatusUnauthorized {
				t.Fatalf("signed in: %d", status)
			}
		})
	}
	// Someone in no organization named is told they may not sign in, and has no ID.
	w.github.Set(func(g *authtest.GitHub) { g.Memberships = nil })
	c := browser(t)
	status, _, said := w.viaGitHub(t, c)
	if status != http.StatusForbidden || !strings.Contains(said, "that account may not sign in here") {
		t.Fatalf("outsider = %d %s", status, said)
	}
	if status, _, _ := w.me(t, c); status != http.StatusUnauthorized {
		t.Fatalf("an outsider is signed in: %d", status)
	}
}

func TestAPersonAddsGitHubToTheirOwnSignIn(t *testing.T) {
	w := newWaysIn(t)
	// Ada tried GitHub before she added it, and was somebody new with no role.
	before := browser(t)
	w.viaGitHub(t, before)
	_, stranger, _ := w.me(t, before)

	c := browser(t)
	w.viaMain(t, c, "00u-ada")
	_, id, held := w.me(t, c)
	if id != w.ada || held == 0 {
		t.Fatalf("Ada is %q with %d permissions", id, held)
	}
	w.authn.console = true // The test server serves none, and says how it ended in its address.
	if to := w.add(t, c, "00u-ada"); to != "/settings/profile?sign_in=added" {
		t.Fatalf("ended at %q", to)
	}
	_, out := w.do(t, c, "GET", "/api/v1/me/sign-ins", "", "")
	ways := out["sign_ins"].([]any)
	gh := ways[1].(map[string]any)
	if len(ways) != 3 || ways[0].(map[string]any)["current"] != true || gh["added"] != true || gh["account"] != "octocat" || ways[2].(map[string]any)["added"] != false {
		t.Fatalf("sign-ins = %v", ways)
	}
	// GitHub now signs in Ada, with her role, in the browser that was
	// signed in with it before too.
	after := browser(t)
	w.viaGitHub(t, after)
	for name, c := range map[string]*http.Client{"a new session": after, "an older one": before} {
		if _, got, n := w.me(t, c); got != w.ada || n != held || got == stranger {
			t.Fatalf("%s is %q with %d permissions", name, got, n)
		}
	}
	// She keeps the name the workspace knows her by, not GitHub's.
	_, me := w.do(t, after, "GET", "/api/v1/me", "", "")
	if name := me["principal"].(map[string]any)["name"]; name != "Ada" {
		t.Fatalf("signed in with GitHub, Ada is called %v", name)
	}
	if known, err := w.p.People.Get("acme", w.ada); err != nil || known.Name != "Ada" {
		t.Fatalf("the workspace knows Ada as %+v, %v", known, err)
	}
	records, err := w.p.Audit.List("acme", audit.Query{Resource: "sign_in", From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Limit: 10}, nil)
	if err != nil || len(records) != 1 || records[0].Action != "sign_in.add" || records[0].Actor != w.ada {
		t.Fatalf("audit = %+v, %v", records, err)
	}

	// Signed in with GitHub, she adds and removes nothing: GitHub cannot
	// say she authenticated just now.
	if res, out := w.do(t, after, "POST", "/api/v1/me/sign-ins/slack", "", ""); res.StatusCode != http.StatusForbidden || out["code"] != "main_sign_in_required" {
		t.Fatalf("add from GitHub = %d %v", res.StatusCode, out)
	}
	if res, out := w.do(t, after, "POST", "/api/v1/connections/drive/authorize", "", "{}"); res.StatusCode != http.StatusForbidden || out["code"] != "main_sign_in_required" {
		t.Fatalf("add a credential from GitHub = %d %v", res.StatusCode, out)
	}
	if res, _ := w.do(t, after, "DELETE", "/api/v1/me/sign-ins/github", "", ""); res.StatusCode != http.StatusConflict {
		t.Fatalf("remove the one in use = %d", res.StatusCode)
	}

	// Removed, GitHub signs in nobody Ada is, at once.
	if res, _ := w.do(t, c, "DELETE", "/api/v1/me/sign-ins/github", "", ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("remove = %d", res.StatusCode)
	}
	if _, got, n := w.me(t, after); got == w.ada || n != 0 {
		t.Fatalf("a removed sign-in is still %q with %d permissions", got, n)
	}
	if res, _ := w.do(t, c, "DELETE", "/api/v1/me/sign-ins/github", "", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("remove again = %d", res.StatusCode)
	}
}

func TestADisabledPersonIsRefusedByEveryWay(t *testing.T) {
	w := newWaysIn(t)
	c, gh := browser(t), browser(t)
	w.viaMain(t, c, "00u-ada")
	w.authn.console = true
	w.add(t, c, "00u-ada")
	w.viaGitHub(t, gh)
	if err := people.DisableSignIn(t.Context(), w.st, "acme", w.ada); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := w.me(t, gh); status != http.StatusUnauthorized {
		t.Fatalf("a GitHub session of a disabled person: %d", status)
	}
	again := browser(t)
	w.viaGitHub(t, again)
	if status, _, _ := w.me(t, again); status != http.StatusUnauthorized {
		t.Fatalf("a disabled person signed in with GitHub: %d", status)
	}
}

func TestASignInIsAddedOnlyByWhoItBelongsTo(t *testing.T) {
	w := newWaysIn(t)
	w.authn.console = true
	c := browser(t)
	w.viaMain(t, c, "00u-ada")

	// Someone else signs in afresh at Ada's browser.
	if to := w.add(t, c, "00u-mallory"); to != "/settings/profile?sign_in=account" {
		t.Fatalf("another account: %q", to)
	}
	// An outsider's GitHub.
	w.github.Set(func(g *authtest.GitHub) { g.Memberships = nil })
	if to := w.add(t, c, "00u-ada"); to != "/settings/profile?sign_in=outsider" {
		t.Fatalf("an outsider's: %q", to)
	}
	w.github.Set(func(g *authtest.GitHub) { g.Memberships = map[string]string{"acme": "active"} })

	// Bo has it already.
	bo := browser(t)
	w.viaMain(t, bo, "00u-bo")
	if to := w.add(t, bo, "00u-bo"); to != "/settings/profile?sign_in=added" {
		t.Fatalf("Bo: %q", to)
	}
	if to := w.add(t, c, "00u-ada"); to != "/settings/profile?sign_in=taken" {
		t.Fatalf("Bo's: %q", to)
	}

	// The fresh sign-in comes back after Ada signed out: the session it
	// started from is gone.
	res, out := w.do(t, c, "POST", "/api/v1/me/sign-ins/slack", "", "")
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	q := from(t, out["url"].(string), w.iss.URL)
	w.do(t, c, "POST", "/auth/logout", "", "")
	w.issuerSigns(t, "00u-ada", q.Get("nonce"))
	if _, to, _ := w.visit(t, c, "/auth/callback?code=c&state="+url.QueryEscape(q.Get("state"))); to != "/settings/profile?sign_in=elsewhere" {
		t.Fatalf("signed out: %q", to)
	}

	// Not by a command's token, nor another site.
	kept := auth.Kept{Subject: "00u-ada", Claims: map[string]any{"iss": w.iss.URL, "aud": clientID}}
	secret, err := w.authn.signIns().startCLI(kept, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := w.do(t, nil, "POST", "/api/v1/me/sign-ins/github", cliTokenPrefix+secret, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a command's token: %d", res.StatusCode)
	}
	if res, _ := w.do(t, bo, "POST", "/api/v1/me/sign-ins/slack", "", "", "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("another site: %d", res.StatusCode)
	}
}

func TestACommandSignsInAnyWayTheServerOffers(t *testing.T) {
	w := newWaysIn(t)
	c := browser(t)
	link := w.srv.URL + "/auth/cli?" + cliQuery("43210").Encode()
	if _, body := w.page(t, c, "GET", link); strings.Count(body, `name="provider"`) != 3 || !strings.Contains(body, `value="github">Continue with GitHub`) {
		t.Fatalf("the question offers %s", body)
	}
	say := func(provider string) (int, string) {
		req, err := http.NewRequest("POST", link, strings.NewReader("provider="+provider))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	if status, _ := say("gitlab"); status != http.StatusBadRequest {
		t.Fatalf("a provider nobody configured: %d", status)
	}
	_, body := say("github")
	q := from(t, onward(t, body).String(), w.github.URL+"/login/oauth/authorize")
	_, body = w.page(t, c, "GET", w.srv.URL+"/auth/callback/github?code=the-code&state="+url.QueryEscape(q.Get("state")))
	code := onward(t, body).Query().Get("code")
	res, out := w.do(t, nil, "POST", "/auth/cli/token", "", fmt.Sprintf(`{"code":%q,"code_verifier":%q}`, code, cliVerifier))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("token = %d %v", res.StatusCode, out)
	}
	res, me := w.do(t, nil, "GET", "/api/v1/me", out["token"].(string), "")
	if res.StatusCode != http.StatusOK || !people.ValidPersonID(me["principal"].(map[string]any)["subject"].(string)) {
		t.Fatalf("me = %d %v", res.StatusCode, me)
	}

	// An outsider's command is told why, and stops waiting.
	w.github.Set(func(g *authtest.GitHub) { g.Memberships = nil })
	_, body = say("github")
	q = from(t, onward(t, body).String(), w.github.URL)
	_, body = w.page(t, c, "GET", w.srv.URL+"/auth/callback/github?code=the-code&state="+url.QueryEscape(q.Get("state")))
	if got := onward(t, body).Query().Get("error"); got != "outsider" {
		t.Fatalf("error = %q", got)
	}
}

func TestAServerThatLeavesGoogleKeepsItsPeople(t *testing.T) {
	w := newWaysIn(t)
	google := authtest.New(t)
	// They signed in while Google was this server's own issuer.
	before, err := w.p.People.SignIn(t.Context(), "acme", google.URL, "1057")
	if err != nil {
		t.Fatal(err)
	}
	p, err := auth.NewGoogle(t.Context(), auth.GoogleConfig{ClientID: "web", ClientSecret: "s", Domains: []string{"acme.com"}, Issuer: google.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.authn.OfferSignIn(p, "s"); err != nil {
		t.Fatal(err)
	}
	enter := func(claims map[string]any) (*http.Client, string) {
		c := browser(t)
		_, to, _ := w.visit(t, c, "/auth/login?provider=google&return_to=/runs")
		q := from(t, to, google.URL+"/authorize")
		if q.Get("hd") != "acme.com" || q.Get("redirect_uri") != w.srv.URL+"/auth/callback/google" {
			t.Fatalf("asked Google for %v", q)
		}
		claims["nonce"], claims["email_verified"] = q.Get("nonce"), true
		google.OnToken = func(map[string]string) map[string]any {
			return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": google.Sign(t, "1057", "web", claims)}
		}
		status, to, _ := w.visit(t, c, "/auth/callback/google?code=c&state="+url.QueryEscape(q.Get("state")))
		return c, fmt.Sprint(status, " ", to)
	}
	c, ended := enter(map[string]any{"hd": "acme.com", "email": "ada@acme.com"})
	if ended != "302 /runs" {
		t.Fatalf("Google = %s", ended)
	}
	if _, who, _ := w.me(t, c); who != before {
		t.Fatalf("Google signs in %s, who was %s", who, before)
	}
	// The hint asks for the domain. An answer without it is refused.
	if _, ended := enter(map[string]any{"email": "ada@acme.com"}); !strings.HasPrefix(ended, "403") {
		t.Fatalf("an account made on the address: %s", ended)
	}
}

// exerciseSignInContract adds and removes a way to sign in, against the spec.
func exerciseSignInContract(t *testing.T, c *contract) {
	t.Helper()
	w := newWaysIn(t)
	w.authn.console = true
	on := &contract{t: t, f: w.fixture, spec: c.spec, seen: c.seen}
	cookies := func(b *http.Client) string {
		at, err := url.Parse(w.srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range b.Jar.Cookies(at) {
			out = append(out, c.Name+"="+c.Value)
		}
		return strings.Join(out, "; ")
	}
	const list, one, github = "/api/v1/me/sign-ins", "/api/v1/me/sign-ins/{provider}", "/api/v1/me/sign-ins/github"
	ada, gh := browser(t), browser(t)
	w.viaMain(t, ada, "00u-ada")
	own := cookies(ada)
	on.call("", "POST", one, github, "", http.StatusOK, "Cookie", own)
	on.call("", "POST", one, "/api/v1/me/sign-ins/gitlab", "", http.StatusNotFound, "Cookie", own)
	on.call("", "DELETE", one, github, "", http.StatusNotFound, "Cookie", own)
	if to := w.add(t, ada, "00u-ada"); to != "/settings/profile?sign_in=added" {
		t.Fatalf("add ended at %q", to)
	}
	if ways := sliceOf(on.call("", "GET", list, list, "", http.StatusOK, "Cookie", own).field("sign_ins")); len(ways) != 3 {
		t.Fatalf("sign-ins = %v", ways)
	}
	w.viaGitHub(t, gh)
	on.call("", "POST", one, "/api/v1/me/sign-ins/slack", "", http.StatusForbidden, "Cookie", cookies(gh))
	on.call("", "DELETE", one, github, "", http.StatusConflict, "Cookie", cookies(gh))
	on.call("", "DELETE", one, github, "", http.StatusForbidden, "Cookie", own, "Sec-Fetch-Site", "cross-site")
	on.call("", "DELETE", one, github, "", http.StatusNoContent, "Cookie", own)
}
