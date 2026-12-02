package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/urmzd/humagen/pkg/auth"
)

const (
	// IAPIssuer is the issuer of every assertion Identity-Aware Proxy signs.
	IAPIssuer = "https://cloud.google.com/iap"
	// IAPKeysURL is where Google publishes the keys IAP signs with.
	IAPKeysURL = "https://www.gstatic.com/iap/verify/public_key-jwk"
	// iapAssertion is the header IAP puts its signed assertion in.
	iapAssertion = "X-Goog-Iap-Jwt-Assertion"
	// iapSkew is how far in the future an assertion may say it was issued.
	iapSkew = time.Minute
)

// IAPConfig is what -auth=iap needs.
type IAPConfig struct {
	// Addr is the listen address. It must be loopback: a proxy in the same
	// pod forwards what the load balancer sends.
	Addr string
	// PublicURL is the HTTPS origin people open, behind IAP.
	PublicURL string
	Tenant    string
	Policy    *auth.Policy
	// Audience is the backend service IAP guards, as IAP writes it in aud:
	// /projects/<number>/global/backendServices/<id>.
	Audience string
	// Domain, when set, is the only Google Workspace or Cloud Identity
	// domain (the hd claim) let in. IAP's own policy decides first.
	Domain string
	// KeysURL is where the signing keys are read; empty is IAPKeysURL.
	KeysURL string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// NewIAPAuthn authenticates by the assertion Google Cloud Identity-Aware
// Proxy signs for every request it lets through. The assertion is verified
// here, signature, issuer, audience and time, so nothing between IAP and this
// server is trusted to vouch for anyone. The unsigned
// X-Goog-Authenticated-User-* headers are never read.
func NewIAPAuthn(ctx context.Context, c IAPConfig) (*Authn, error) {
	p, err := newProxyAuth("iap", c.Addr, c.PublicURL, c.Tenant)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(c.Audience, "/projects/") {
		return nil, fmt.Errorf("-auth=iap requires -iap-audience, /projects/<number>/global/backendServices/<id>, not %q", c.Audience)
	}
	keys := c.KeysURL
	if keys == "" {
		keys = IAPKeysURL
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	v := oidc.NewVerifier(IAPIssuer, oidc.NewRemoteKeySet(ctx, keys), &oidc.Config{
		ClientID:             c.Audience,
		SupportedSigningAlgs: []string{oidc.ES256},
		Now:                  now,
	})
	p.name = "IAP"
	p.hint = "open Humagen at its public URL, where Google Cloud Identity-Aware Proxy signs you in"
	p.policy = c.Policy
	p.marks = []string{"x-goog-iap-", "x-goog-authenticated-"}
	p.person = func(r *http.Request) (auth.Principal, error) {
		email, err := iapEmail(r, v, c.Domain, now)
		if err != nil {
			return auth.Principal{}, err
		}
		return auth.IAPPrincipal(c.Tenant, email, c.Policy)
	}
	return &Authn{Secure: true, proxy: p}, nil
}

// iapEmail verifies the request's one assertion and returns the email it was
// signed for. Every failure is auth.ErrUnauthenticated.
func iapEmail(r *http.Request, v *oidc.IDTokenVerifier, domain string, now func() time.Time) (string, error) {
	values := r.Header.Values(iapAssertion)
	if len(values) != 1 || values[0] == "" {
		return "", auth.ErrUnauthenticated
	}
	tok, err := v.Verify(r.Context(), values[0])
	if err != nil {
		return "", fmt.Errorf("%w: %v", auth.ErrUnauthenticated, err)
	}
	if tok.IssuedAt.IsZero() || tok.IssuedAt.After(now().Add(iapSkew)) {
		return "", auth.ErrUnauthenticated
	}
	var claims struct {
		Email string `json:"email"`
		HD    string `json:"hd"`
	}
	if err := tok.Claims(&claims); err != nil {
		return "", auth.ErrUnauthenticated
	}
	if claims.Email == "" || tok.Subject == "" {
		return "", auth.ErrUnauthenticated
	}
	if domain != "" && claims.HD != domain {
		return "", auth.ErrUnauthenticated
	}
	return claims.Email, nil
}
