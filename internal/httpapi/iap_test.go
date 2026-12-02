package httpapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/urmzd/humagen/pkg/auth"
)

const (
	iapOrigin   = "https://platform.example.com"
	iapAudience = "/projects/123/global/backendServices/456"
)

var iapNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// iapKeys is a stand-in for Google's IAP key endpoint: one ES256 key, served
// as a JWK set, and a second key it does not serve.
type iapKeys struct {
	key, stranger *ecdsa.PrivateKey
	url           string
}

func newIAPKeys(t *testing.T) iapKeys {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(srv.Close)
	return iapKeys{key: key, stranger: stranger, url: srv.URL}
}

// sign makes an assertion with IAP's claims, changed by edit.
func (k iapKeys) sign(t *testing.T, key *ecdsa.PrivateKey, edit func(map[string]any)) string {
	t.Helper()
	claims := map[string]any{
		"iss":   IAPIssuer,
		"aud":   iapAudience,
		"sub":   "accounts.google.com:1234",
		"email": "hello@urmzd.com",
		"hd":    "urmzd.com",
		"iat":   iapNow.Add(-time.Minute).Unix(),
		"exp":   iapNow.Add(9 * time.Minute).Unix(),
	}
	if edit != nil {
		edit(claims)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newIAP(t *testing.T, keys iapKeys, domain string, pol *auth.Policy) *Authn {
	t.Helper()
	a, err := NewIAPAuthn(t.Context(), IAPConfig{
		Addr: "127.0.0.1:8080", PublicURL: iapOrigin, Tenant: "acme", Policy: pol,
		Audience: iapAudience, Domain: domain, KeysURL: keys.url,
		Now: func() time.Time { return iapNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func iapRequest(assertions ...string) *http.Request {
	r := httptest.NewRequest("GET", iapOrigin+"/api/me", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	for _, a := range assertions {
		r.Header.Add("X-Goog-Iap-Jwt-Assertion", a)
	}
	return r
}

func TestIAPVerifiesTheAssertion(t *testing.T) {
	pol, err := auth.ParsePolicy("iap", `
role viewer { allow read on * }
grant viewer to subject "iap:hello@urmzd.com"
`)
	if err != nil {
		t.Fatal(err)
	}
	keys := newIAPKeys(t)
	a := newIAP(t, keys, "urmzd.com", pol)
	good := keys.sign(t, keys.key, nil)

	who, err := a.Authenticate(iapRequest(good))
	if err != nil || who.Subject != "iap:hello@urmzd.com" || who.Tenant != "acme" || who.Kind != auth.User || !who.Can(auth.RunsRead) || who.Can(auth.RunsWrite) {
		t.Fatalf("identity: %+v, %v", who, err)
	}

	edit := func(f func(map[string]any)) string { return keys.sign(t, keys.key, f) }
	notLoopback := iapRequest(good)
	notLoopback.RemoteAddr = "10.0.0.7:4444"
	otherHost := iapRequest(good)
	otherHost.Host = "evil.example.com"
	unsignedOnly := iapRequest()
	unsignedOnly.Header.Set("X-Goog-Authenticated-User-Email", "accounts.google.com:hello@urmzd.com")
	for name, r := range map[string]*http.Request{
		"no assertion":       iapRequest(),
		"empty assertion":    iapRequest(""),
		"two assertions":     iapRequest(good, good),
		"unsigned headers":   unsignedOnly,
		"not a jwt":          iapRequest("not.a.jwt"),
		"wrong key":          iapRequest(keys.sign(t, keys.stranger, nil)),
		"wrong audience":     iapRequest(edit(func(c map[string]any) { c["aud"] = "/projects/123/global/backendServices/999" })),
		"wrong issuer":       iapRequest(edit(func(c map[string]any) { c["iss"] = "https://accounts.google.com" })),
		"expired":            iapRequest(edit(func(c map[string]any) { c["exp"] = iapNow.Add(-time.Second).Unix() })),
		"issued in future":   iapRequest(edit(func(c map[string]any) { c["iat"] = iapNow.Add(5 * time.Minute).Unix() })),
		"no issued at":       iapRequest(edit(func(c map[string]any) { delete(c, "iat") })),
		"wrong domain":       iapRequest(edit(func(c map[string]any) { c["hd"] = "gmail.com" })),
		"no domain":          iapRequest(edit(func(c map[string]any) { delete(c, "hd") })),
		"no email":           iapRequest(edit(func(c map[string]any) { delete(c, "email") })),
		"no subject":         iapRequest(edit(func(c map[string]any) { delete(c, "sub") })),
		"email with a space": iapRequest(edit(func(c map[string]any) { c["email"] = "a b@urmzd.com" })),
		"not loopback":       notLoopback,
		"other host":         otherHost,
	} {
		if who, err := a.Authenticate(r); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: let in %+v, %v", name, who, err)
		}
	}
}

func TestIAPWithoutADomainLetsInWhomIAPLetsIn(t *testing.T) {
	keys := newIAPKeys(t)
	a := newIAP(t, keys, "", nil)
	who, err := a.Authenticate(iapRequest(keys.sign(t, keys.key, func(c map[string]any) {
		delete(c, "hd")
		c["email"] = "someone@gmail.com"
	})))
	if err != nil || who.Subject != "iap:someone@gmail.com" || len(who.Granted()) != 0 {
		t.Fatalf("identity: %+v, %v", who, err)
	}
}

func TestIAPFailsClosedWhenKeysCannotBeRead(t *testing.T) {
	keys := newIAPKeys(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	down.Close()
	keys.url = down.URL
	a := newIAP(t, keys, "urmzd.com", nil)
	if who, err := a.Authenticate(iapRequest(keys.sign(t, keys.key, nil))); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("let in %+v, %v", who, err)
	}
}

func TestIAPMintedMachine(t *testing.T) {
	pol, err := auth.ParsePolicy("iap", `
role admin { allow * on * }
grant admin to anyone
`)
	if err != nil {
		t.Fatal(err)
	}
	keys := newIAPKeys(t)
	a := newIAP(t, keys, "urmzd.com", pol)
	tok, err := a.MintMachine("acme", "slack-app:T1", "Slack app", []auth.Permission{auth.RunsRead})
	if err != nil {
		t.Fatal(err)
	}
	child := func() *http.Request {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/runs", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		r.Header.Set("Authorization", "Bearer "+tok)
		return r
	}
	who, err := a.Authenticate(child())
	if err != nil || who.Subject != "slack-app:T1" || who.Kind != auth.Machine || !who.Can(auth.RunsRead) || who.Can(auth.RunsWrite) {
		t.Fatalf("machine: %+v, %v", who, err)
	}

	throughIAP := child()
	throughIAP.Header.Set("X-Goog-Iap-Jwt-Assertion", keys.sign(t, keys.key, nil))
	authenticated := child()
	authenticated.Header.Set("X-Goog-Authenticated-User-Email", "accounts.google.com:hello@urmzd.com")
	publicHost := child()
	publicHost.Host = strings.TrimPrefix(iapOrigin, "https://")
	remote := child()
	remote.RemoteAddr = "10.0.0.7:4444"
	wrong := child()
	wrong.Header.Set("Authorization", "Bearer "+tok+"x")
	for name, r := range map[string]*http.Request{
		"through iap": throughIAP, "iap identity header": authenticated,
		"public host": publicHost, "not loopback": remote, "wrong token": wrong,
	} {
		if who, err := a.Authenticate(r); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: let in %+v, %v", name, who, err)
		}
	}
}

func TestIAPRoutes(t *testing.T) {
	keys := newIAPKeys(t)
	a := newIAP(t, keys, "urmzd.com", nil)

	w := httptest.NewRecorder()
	r := iapRequest(keys.sign(t, keys.key, nil))
	r.URL.Path, r.URL.RawQuery = "/auth/login", "return_to=/sessions/1"
	a.handleLogin(w, r)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/sessions/1" {
		t.Fatalf("signed-in login: %d %q", w.Code, w.Header().Get("Location"))
	}

	w = httptest.NewRecorder()
	a.handleLogin(w, iapRequest())
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Identity-Aware Proxy") {
		t.Fatalf("signed-out login: %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	a.handleCallback(w, iapRequest())
	if w.Code != http.StatusBadRequest {
		t.Fatalf("callback: %d", w.Code)
	}
}

func TestIAPConfiguration(t *testing.T) {
	keys := newIAPKeys(t)
	good := IAPConfig{Addr: "127.0.0.1:8080", PublicURL: iapOrigin, Tenant: "acme", Audience: iapAudience, KeysURL: keys.url}
	for name, edit := range map[string]func(*IAPConfig){
		"public listener": func(c *IAPConfig) { c.Addr = "0.0.0.0:8080" },
		"http origin":     func(c *IAPConfig) { c.PublicURL = "http://platform.example.com" },
		"origin path":     func(c *IAPConfig) { c.PublicURL = iapOrigin + "/app" },
		"no tenant":       func(c *IAPConfig) { c.Tenant = "" },
		"no audience":     func(c *IAPConfig) { c.Audience = "" },
		"bad audience":    func(c *IAPConfig) { c.Audience = "123456.apps.googleusercontent.com" },
	} {
		c := good
		edit(&c)
		if _, err := NewIAPAuthn(t.Context(), c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewIAPAuthn(t.Context(), good); err != nil {
		t.Fatal(err)
	}
}
