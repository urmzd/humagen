package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/auth/authtest"
	"github.com/urmzd/humagen/pkg/state"
)

// twoServers are two server processes on one shared store, as two replicas,
// or one process before a deploy and one after, are.
func twoServers(t *testing.T, now *time.Time) (*Authn, *Authn, state.Store) {
	t.Helper()
	iss := authtest.New(t)
	v, err := auth.NewVerifier(context.Background(), auth.OIDCConfig{Issuer: iss.URL, ClientID: clientID, Audience: audience, TenantClaim: "org"})
	if err != nil {
		t.Fatal(err)
	}
	st := state.NewMemory()
	server := func() *Authn {
		a := &Authn{Verifier: v, now: func() time.Time { return *now }}
		a.KeepSignInsIn(st)
		return a
	}
	return server(), server(), st
}

var stubOAuth = oauth2.Config{ClientID: clientID, Endpoint: oauth2.Endpoint{AuthURL: "https://idp.test/authorize"}}

var ada = auth.Kept{Subject: "ada", Claims: map[string]any{"org": "acme", "name": "Ada"}}

func browserAs(a *Authn, cookie string) (auth.Principal, error) {
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	r.AddCookie(&http.Cookie{Name: a.cookieName("humagen_session"), Value: cookie})
	return a.Authenticate(r)
}

func TestASessionOutlivesTheServerThatMadeIt(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	first, second, _ := twoServers(t, &now)
	cookie, err := first.signIns().start(ada, now)
	if err != nil {
		t.Fatal(err)
	}

	who, err := browserAs(second, cookie)
	if err != nil || who.Subject != "ada" || who.Tenant != "acme" || who.Name != "Ada" {
		t.Fatalf("another server read the session as %#v, %v; want Ada in acme", who, err)
	}

	r := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	r.AddCookie(&http.Cookie{Name: second.cookieName("humagen_session"), Value: cookie})
	second.handleLogout(httptest.NewRecorder(), r)
	if _, err := browserAs(first, cookie); err == nil {
		t.Fatal("a session signed out on one server still signs in on another")
	}
}

func TestASignInStartedOnOneServerFinishesOnAnotherOnce(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	first, second, _ := twoServers(t, &now)
	first.OAuth = &stubOAuth
	w := httptest.NewRecorder()
	if _, err := first.loginURL(w, login{ReturnTo: "/agents"}); err != nil {
		t.Fatal(err)
	}
	var st string
	for _, c := range w.Result().Cookies() {
		if c.Name == "humagen_login" {
			st = c.Value
		}
	}

	l, ok, err := second.signIns().finish(st)
	if err != nil || !ok || l.ReturnTo != "/agents" || l.Verifier == "" || l.Nonce == "" {
		t.Fatalf("the other server found %#v, %v, %v; want the sign-in to /agents", l, ok, err)
	}
	if _, again, _ := first.signIns().finish(st); again {
		t.Fatal("a sign-in finished twice")
	}
}

func TestASessionInUseStaysAndAnIdleOneEnds(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := start
	a, _, _ := twoServers(t, &now)
	cookie, err := a.signIns().start(ada, now)
	if err != nil {
		t.Fatal(err)
	}

	now = start.Add(7 * time.Hour)
	if _, err := browserAs(a, cookie); err != nil {
		t.Fatalf("a session used within its idle time ended: %v", err)
	}
	now = start.Add(14 * time.Hour)
	if _, err := browserAs(a, cookie); err != nil {
		t.Fatalf("a session used 7 hours ago ended 14 hours after its sign-in: %v", err)
	}
	now = now.Add(sessionIdle)
	if _, err := browserAs(a, cookie); err == nil {
		t.Fatal("a session nobody used for 8 hours still signs in")
	}
}

func TestNoSessionOutlastsItsLongestLife(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := start
	a, _, _ := twoServers(t, &now)
	cookie, err := a.signIns().start(ada, now)
	if err != nil {
		t.Fatal(err)
	}
	for now = start; now.Before(start.Add(sessionMost)); now = now.Add(time.Hour) {
		if _, err := browserAs(a, cookie); err != nil {
			t.Fatalf("a session used every hour ended at %s: %v", now.Sub(start), err)
		}
	}
	if _, err := browserAs(a, cookie); err == nil {
		t.Fatal("a session signed in past its 7 days")
	}
}

func TestTheStoreHoldsNoCookie(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	a, _, st := twoServers(t, &now)
	cookie, err := a.signIns().start(ada, now)
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(cookie, ".")
	recs, err := st.Load(context.Background(), "browser_sessions")
	if err != nil || len(recs) != 1 {
		t.Fatalf("records = %d, %v; want one", len(recs), err)
	}
	if strings.Contains(recs[0].Key, secret) || strings.Contains(string(recs[0].Value), secret) {
		t.Fatal("the store holds the session's cookie")
	}
}

func TestANewSessionSweepsDeadOnes(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now := start
	a, _, st := twoServers(t, &now)
	for range 3 {
		if _, err := a.signIns().start(ada, now); err != nil {
			t.Fatal(err)
		}
	}
	now = start.Add(sessionMost + time.Hour)
	if _, err := a.signIns().start(ada, now); err != nil {
		t.Fatal(err)
	}
	recs, err := st.Load(context.Background(), "browser_sessions")
	if err != nil || len(recs) != 1 {
		t.Fatalf("records = %d, %v; want only the new session", len(recs), err)
	}
}

func TestACookieThisServerDidNotMakeSignsNobodyIn(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	a, _, _ := twoServers(t, &now)
	for _, cookie := range []string{"", "x", "000000000001", ".abc", "12345.abc", "00000000000a.abc", "000000000001." + strings.Repeat("a", 65)} {
		if _, err := browserAs(a, cookie); err == nil {
			t.Fatalf("cookie %q signed in", cookie)
		}
	}
}
