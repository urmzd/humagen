package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/auth/authtest"
	"github.com/urmzd/humagen/pkg/state"
)

// flaky is a shared store that can be taken down, as a database can.
type flaky struct {
	*state.Memory
	down atomic.Bool
}

var errDown = errors.New("the database cannot be reached")

func (f *flaky) Lookup(ctx context.Context, ns, tenant, key string) (state.Record, error) {
	if f.down.Load() {
		return state.Record{}, errDown
	}
	return f.Memory.Lookup(ctx, ns, tenant, key)
}

func (f *flaky) Write(ctx context.Context, ns string, ops ...state.Op) error {
	if f.down.Load() {
		return errDown
	}
	return f.Memory.Write(ctx, ns, ops...)
}

// servers are two server processes on one shared store, as two replicas,
// or one process before a deploy and one after, are; ada is a person a
// sign-in at their issuer verified, as a session keeps her.
type servers struct {
	first, second *Authn
	st            *flaky
	iss           *authtest.Issuer
	ada           auth.Kept
}

func twoServers(t *testing.T, now *time.Time) servers {
	t.Helper()
	iss := authtest.New(t)
	v, err := auth.NewVerifier(context.Background(), auth.OIDCConfig{Issuer: iss.URL, ClientID: clientID, Audience: audience, TenantClaim: "org"})
	if err != nil {
		t.Fatal(err)
	}
	st := &flaky{Memory: state.NewMemory()}
	server := func() *Authn {
		a := &Authn{Verifier: v, now: func() time.Time { return *now },
			OAuth: &oauth2.Config{ClientID: clientID, ClientSecret: "secret", Endpoint: v.Provider().Endpoint(), RedirectURL: "http://127.0.0.1/auth/callback"}}
		a.KeepSignInsIn(st)
		return a
	}
	ada := auth.Kept{Subject: "ada", Claims: map[string]any{"iss": iss.URL, "aud": clientID, "org": "acme", "name": "Ada"}}
	return servers{first: server(), second: server(), st: st, iss: iss, ada: ada}
}

func browserAs(a *Authn, cookie string) (auth.Principal, error) {
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	r.AddCookie(&http.Cookie{Name: a.cookieName("humagen_session"), Value: cookie})
	return a.Authenticate(r)
}

func cookieOf(w *httptest.ResponseRecorder, name string) (*http.Cookie, bool) {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c, true
		}
	}
	return nil, false
}

func TestASessionOutlivesTheServerThatMadeIt(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	cookie, err := s.first.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}

	who, err := browserAs(s.second, cookie)
	if err != nil || who.Subject != "ada" || who.Tenant != "acme" || who.Name != "Ada" {
		t.Fatalf("another server read the session as %#v, %v; want Ada in acme", who, err)
	}

	r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	r.AddCookie(&http.Cookie{Name: s.second.cookieName("humagen_session"), Value: cookie})
	s.second.handleLogout(httptest.NewRecorder(), r)
	if _, err := browserAs(s.first, cookie); err == nil {
		t.Fatal("a session signed out on one server still signs in on another")
	}
}

func TestASignInStartedOnOneServerFinishesOnAnother(t *testing.T) {
	now := time.Now()
	s := twoServers(t, &now)
	w := httptest.NewRecorder()
	to, err := s.first.loginURL(w, login{ReturnTo: "/agents"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	st, ok := cookieOf(w, "humagen_login")
	if !ok || st.Value != u.Query().Get("state") {
		t.Fatalf("the sign-in's cookie %v does not hold its state %q", st, u.Query().Get("state"))
	}
	s.iss.OnToken = func(map[string]string) map[string]any {
		id := s.iss.Sign(t, "ada", clientID, map[string]any{"nonce": u.Query().Get("nonce"), "org": "acme"})
		return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": id}
	}
	callback := func(a *Authn) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/auth/callback?code=c&state="+url.QueryEscape(st.Value), nil)
		r.AddCookie(st)
		w := httptest.NewRecorder()
		a.handleCallback(w, r)
		return w
	}

	done := callback(s.second)
	session, ok := cookieOf(done, "humagen_session")
	if done.Code != http.StatusFound || done.Header().Get("Location") != "/agents" || !ok {
		t.Fatalf("the other server finished the sign-in with %d to %q, cookie %v", done.Code, done.Header().Get("Location"), ok)
	}
	if session.MaxAge != int(sessionMost.Seconds()) {
		t.Fatalf("the session cookie lasts %ds, want %s", session.MaxAge, sessionMost)
	}
	if who, err := browserAs(s.first, session.Value); err != nil || who.Subject != "ada" {
		t.Fatalf("the first server read the new session as %#v, %v", who, err)
	}
	if again := callback(s.first); again.Code == http.StatusFound {
		t.Fatal("a sign-in finished twice")
	}
}

func TestASessionInUseStaysAndAnIdleOneEnds(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := start
	s := twoServers(t, &now)
	cookie, err := s.first.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}

	now = start.Add(7 * time.Hour)
	if _, err := browserAs(s.first, cookie); err != nil {
		t.Fatalf("a session used within its idle time ended: %v", err)
	}
	now = start.Add(14 * time.Hour)
	if _, err := browserAs(s.second, cookie); err != nil {
		t.Fatalf("a session used 7 hours ago ended 14 hours after its sign-in: %v", err)
	}
	now = now.Add(sessionIdle)
	if _, err := browserAs(s.first, cookie); err == nil {
		t.Fatal("a session nobody used for 8 hours still signs in")
	}
}

func TestNoSessionOutlastsItsLongestLife(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := start
	s := twoServers(t, &now)
	cookie, err := s.first.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}
	for now = start; now.Before(start.Add(24 * time.Hour)); now = now.Add(time.Hour) {
		if _, err := browserAs(s.first, cookie); err != nil {
			t.Fatalf("a session used every hour ended at %s: %v", now.Sub(start), err)
		}
	}
	if _, err := browserAs(s.first, cookie); err == nil {
		t.Fatal("a session still signed in at the 24-hour limit")
	}
}

func TestASessionAnotherIssuerOrClientMadeSignsNobodyIn(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	for name, change := range map[string]func(map[string]any){
		"another issuer": func(c map[string]any) { c["iss"] = "https://idp.example" },
		"another client": func(c map[string]any) { c["aud"] = []any{"someone-else"} },
		"no issuer":      func(c map[string]any) { delete(c, "iss") },
	} {
		kept := auth.Kept{Subject: s.ada.Subject, Claims: map[string]any{}}
		for k, v := range s.ada.Claims {
			kept.Claims[k] = v
		}
		change(kept.Claims)
		cookie, err := s.first.signIns().start(kept, now)
		if err != nil {
			t.Fatal(err)
		}
		if who, err := browserAs(s.first, cookie); err == nil {
			t.Fatalf("a session from %s signed in as %#v", name, who)
		}
	}
}

func TestSignOutForgetsTheCookieEvenWhenTheStoreIsDown(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	cookie, err := s.first.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}
	s.st.down.Store(true)
	r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	r.AddCookie(&http.Cookie{Name: s.first.cookieName("humagen_session"), Value: cookie})
	w := httptest.NewRecorder()
	s.first.handleLogout(w, r)

	cleared, ok := cookieOf(w, "humagen_session")
	if w.Code != http.StatusServiceUnavailable || !ok || cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Fatalf("sign-out with the store down answered %d and cookie %v; want 503 and the cookie cleared", w.Code, cleared)
	}
}

func TestASignInTheStoreCannotKeepSaysSoOnTheCard(t *testing.T) {
	now := time.Now()
	s := twoServers(t, &now)
	s.first.console = true
	s.st.down.Store(true)
	r := httptest.NewRequest(http.MethodGet, "/auth/login?return_to=%2Fagents", nil)
	r.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	s.first.handleLogin(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?signin=unavailable" {
		t.Fatalf("sign-in with the store down answered %d to %q", w.Code, w.Header().Get("Location"))
	}
}

func TestALongReturnPageGoesHome(t *testing.T) {
	if got := safeReturn("/" + strings.Repeat("a", maxReturn)); got != "/" {
		t.Fatalf("a %d-byte return page was kept", len(got))
	}
	if p := "/" + strings.Repeat("a", maxReturn-1); safeReturn(p) != p {
		t.Fatal("a return page at the limit was refused")
	}
}

func TestTheStoreHoldsNoCookieAndNoTokenClaims(t *testing.T) {
	now := time.Now()
	s := twoServers(t, &now)
	w := httptest.NewRecorder()
	to, err := s.first.loginURL(w, login{ReturnTo: "/"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	st, _ := cookieOf(w, "humagen_login")
	s.iss.OnToken = func(map[string]string) map[string]any {
		id := s.iss.Sign(t, "ada", clientID, map[string]any{"nonce": u.Query().Get("nonce"), "org": "acme"})
		return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": id}
	}
	r := httptest.NewRequest(http.MethodGet, "/auth/callback?code=c&state="+url.QueryEscape(st.Value), nil)
	r.AddCookie(st)
	done := httptest.NewRecorder()
	s.first.handleCallback(done, r)
	session, ok := cookieOf(done, "humagen_session")
	if !ok {
		t.Fatalf("no session: %d %s", done.Code, done.Body)
	}

	_, secret, _ := strings.Cut(session.Value, ".")
	recs, err := s.st.Load(context.Background(), sessionsNamespace)
	if err != nil || len(recs) != 1 {
		t.Fatalf("records = %d, %v; want one", len(recs), err)
	}
	raw := string(recs[0].Value)
	if strings.Contains(recs[0].Key, secret) || strings.Contains(raw, secret) {
		t.Fatal("the store holds the session's cookie")
	}
	for _, claim := range []string{`"nonce"`, `"exp"`, `"iat"`} {
		if strings.Contains(raw, claim) {
			t.Fatalf("the session keeps the token's %s claim: %s", claim, raw)
		}
	}
}

func TestASweepTakesDeadRecordsByTheirKeys(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 900_000_000, time.UTC)
	now := start
	s := twoServers(t, &now)
	// Only this test's own sweeps run, so what they leave is all there is.
	s.first.signIns().swept.Store(start.Add(10 * sessionMost).Unix())
	for range 3 {
		if _, err := s.first.signIns().start(s.ada, now); err != nil {
			t.Fatal(err)
		}
		if _, err := s.first.signIns().begin(login{Started: now, Expires: now.Add(loginTTL)}); err != nil {
			t.Fatal(err)
		}
	}
	// A record nobody can read goes too.
	if err := s.st.Write(context.Background(), loginsNamespace, state.Put(signInTenant, "000000000001:unreadable", []byte("{"))); err != nil {
		t.Fatal(err)
	}
	later := start.Add(loginTTL + time.Minute)
	if _, err := s.first.signIns().begin(login{Started: later, Expires: later.Add(loginTTL)}); err != nil {
		t.Fatal(err)
	}
	s.first.signIns().sweep(later)
	count := func(ns string) int {
		recs, err := s.st.Load(context.Background(), ns)
		if err != nil {
			t.Fatal(err)
		}
		return len(recs)
	}
	if n := count(loginsNamespace); n != 1 {
		t.Fatalf("sign-ins in flight = %d after a sweep, want only the live one", n)
	}
	if n := count(sessionsNamespace); n != 3 {
		t.Fatalf("sessions = %d, want the 3 still within their longest life", n)
	}

	s.first.signIns().sweep(start.Add(sessionMost - 800*time.Millisecond))
	if n := count(sessionsNamespace); n != 3 {
		t.Fatalf("sessions just before expiry = %d, want all 3", n)
	}
	s.first.signIns().sweep(start.Add(sessionMost + time.Minute))
	if n := count(sessionsNamespace); n != 0 {
		t.Fatalf("sessions = %d past their longest life, want none", n)
	}
}

func TestACookieThisServerDidNotMakeSignsNobodyIn(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	for _, cookie := range []string{"", "x", "000000000001", ".abc", "12345.abc", "00000000000a.abc", "000000000001." + strings.Repeat("a", 65)} {
		if _, err := browserAs(s.first, cookie); err == nil {
			t.Fatalf("cookie %q signed in", cookie)
		}
	}
}
