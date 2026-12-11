package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/connectionauth"
)

func TestGoogleCredentialSignInRequestsAuthenticationTime(t *testing.T) {
	cfg := oauth2.Config{Endpoint: oauth2.Endpoint{AuthURL: googleOIDCIssuer + "/o/oauth2/v2/auth"}}
	u, err := url.Parse(cfg.AuthCodeURL("state", credentialLoginOptions(googleOIDCIssuer)...))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("prompt") != "select_account" || q.Has("max_age") {
		t.Fatal("Google sign-in must use the supported account chooser")
	}
	var claims struct {
		IDToken map[string]struct {
			Essential bool
		} `json:"id_token"`
	}
	if err := json.Unmarshal([]byte(q.Get("claims")), &claims); err != nil || !claims.IDToken["auth_time"].Essential {
		t.Fatal("Google sign-in must require the authentication time claim")
	}
}

func TestOAuthEnrollmentRequiresFreshPrimarySignIn(t *testing.T) {
	var exchanges atomic.Int32
	drive := platform.NativeConnectionProvider("drive")
	drive.ClientID, drive.ClientSecret = "drive-app", "drive-secret"
	f := newFixtureWith(t, platform.Config{RequirePrimaryPerson: true, ConnectionAuth: &connectionauth.Config{
		Key: []byte(strings.Repeat("a", 32)), RedirectURL: "https://humagen.test/connections/callback",
		Providers: []connectionauth.Provider{drive}, HTTP: &http.Client{Transport: accountLinkTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != drive.TokenURL {
				return nil, fmt.Errorf("unexpected request to %s", r.URL.Host)
			}
			exchanges.Add(1)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic","token_type":"Bearer","expires_in":3600}`))}, nil
		})},
	}})
	id, err := f.p.People.SignIn(t.Context(), "acme", f.iss.URL, "00u-ada")
	if err != nil {
		t.Fatal(err)
	}
	pol, err := auth.ParsePolicy("test", fixtureRoles+fmt.Sprintf("grant operator to subject %q", id))
	if err != nil {
		t.Fatal(err)
	}
	f.authn.Verifier, err = auth.NewVerifier(t.Context(), auth.OIDCConfig{Issuer: f.iss.URL, ClientID: clientID, Audience: audience, TenantClaim: "org", Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	f.authn.UsePrimarySignIn(f.p.People)
	c := f.signIn(t)
	otherBrowser := f.signIn(t)
	begin := func() url.Values {
		t.Helper()
		res, out := f.do(t, c, "POST", "/api/connections/drive/authorize", "", `{"scope":"person"}`)
		u, err := url.Parse(fmt.Sprint(out["url"]))
		if res.StatusCode != 200 || err != nil || !strings.HasPrefix(u.String(), f.iss.URL+"/authorize?") || out["provider"] != "drive" {
			t.Fatalf("authorize = %d, %v", res.StatusCode, out)
		}
		q := u.Query()
		if q.Get("max_age") != "0" || q.Get("prompt") != "login" || q.Get("nonce") == "" || q.Get("code_challenge_method") != "S256" {
			t.Fatal("fresh authentication, nonce or PKCE missing")
		}
		return q
	}
	finish := func(q url.Values, subject, tenant string, authTime any) *http.Response {
		t.Helper()
		f.iss.OnToken = func(form map[string]string) map[string]any {
			claims := map[string]any{"nonce": q.Get("nonce"), "org": tenant}
			if authTime != nil {
				claims["auth_time"] = authTime
			}
			return map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": f.iss.Sign(t, subject, clientID, claims)}
		}
		res, err := c.Get(f.srv.URL + "/auth/callback?code=test&state=" + url.QueryEscape(q.Get("state")))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	for _, tc := range []struct {
		name, subject, tenant string
		authTime              any
	}{
		{"missing", "00u-ada", "acme", nil}, {"stale", "00u-ada", "acme", time.Now().Add(-time.Minute).Unix()},
		{"future", "00u-ada", "acme", time.Now().Add(time.Minute).Unix()}, {"malformed", "00u-ada", "acme", "today"},
		{"different account", "someone-else", "acme", nil}, {"different tenant", "00u-ada", "other", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := begin()
			when := tc.authTime
			if tc.subject != "00u-ada" || tc.tenant != "acme" {
				when = time.Now().Unix()
			}
			res := finish(q, tc.subject, tc.tenant, when)
			if res.StatusCode != http.StatusForbidden || res.Header.Get("Location") != "" {
				t.Fatalf("challenge accepted: %d", res.StatusCode)
			}
		})
	}
	complete := func(browser *http.Client, provider, state string) int {
		t.Helper()
		raw, err := json.Marshal(ConnectionCallback{State: state, Code: "fake"})
		if err != nil {
			t.Fatal(err)
		}
		res, _ := f.do(t, browser, "POST", "/api/connections/"+provider+"/callback", "", string(raw))
		return res.StatusCode
	}
	if code := complete(c, "drive", "unverified"); code != http.StatusForbidden {
		t.Fatal(code)
	}
	q := begin()
	res := finish(q, "00u-ada", "acme", time.Now().Unix())
	dest, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != http.StatusFound || !strings.HasPrefix(dest.String(), drive.AuthorizationURL+"?") {
		t.Fatalf("provider consent redirect = %d, %v", res.StatusCode, dest)
	}
	state := dest.Query().Get("state")
	if state == "" || state == q.Get("state") {
		t.Fatal("downstream consent needs independent state")
	}
	if code := complete(otherBrowser, "drive", state); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code := complete(c, "onedrive", state); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code := complete(c, "drive", "wrong"); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if exchanges.Load() != 0 {
		t.Fatal("provider received a token exchange before consent")
	}
	if code := complete(c, "drive", state); code != http.StatusNoContent {
		t.Fatalf("approved callback = %d", code)
	}
	if code := complete(c, "drive", state); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if exchanges.Load() != 1 {
		t.Fatalf("token exchanges = %d", exchanges.Load())
	}
}

func TestIAPSessionAloneCannotEnrollCredential(t *testing.T) {
	f := newFixture(t)
	signer := newIAPStandIn(t)
	a := newIAP(t, signer, "urmzd.com", nil)
	a.UsePrimarySignIn(f.p.People)
	req := iapRequest(signer.sign(t, nil))
	who, err := a.Authenticate(req)
	if err != nil {
		t.Fatal(err)
	}
	req.SetPathValue("provider", "drive")
	w := httptest.NewRecorder()
	(&Server{Authn: a}).authorizeConnection(w, req, who)
	if w.Code != http.StatusForbidden {
		t.Fatalf("IAP session alone started consent: %d", w.Code)
	}
}

func TestExpiredCredentialConsentCannotComplete(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	a := s.first
	cookie, err := a.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.signIns().grant(cookie, "drive", credentialConsent{State: "test-state", Expires: now.Add(time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	r := httptest.NewRequest("POST", "/api/connections/drive/callback", nil)
	r.AddCookie(&http.Cookie{Name: "humagen_session", Value: cookie})
	if a.spendCredentialConsent(r, "drive", "test-state") {
		t.Fatal("expired consent accepted")
	}
}

func TestACredentialConsentIsSpentOnce(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := twoServers(t, &now)
	a, other := s.first, s.second
	cookie, err := a.signIns().start(s.ada, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.signIns().grant(cookie, "drive", credentialConsent{State: "test-state", Expires: now.Add(time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/connections/drive/callback", nil)
	r.AddCookie(&http.Cookie{Name: "humagen_session", Value: cookie})
	if other.spendCredentialConsent(r, "drive", "wrong-state") {
		t.Fatal("a consent was spent with another state")
	}
	if !other.spendCredentialConsent(r, "drive", "test-state") {
		t.Fatal("a consent given on one server could not be spent on another")
	}
	if a.spendCredentialConsent(r, "drive", "test-state") {
		t.Fatal("a consent was spent twice")
	}
}
