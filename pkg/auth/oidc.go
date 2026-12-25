package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/urmzd/humagen/pkg/authz"
)

// ScopePrefix namespaces this platform's scopes at the identity provider, so a
// machine is issued "humagen:runs:write" rather than a bare "runs:write" that
// another API on the same authorization server might also define.
const ScopePrefix = "humagen:"

// OIDCConfig describes the identity provider. It works with any OpenID Connect
// provider. For Okta, Issuer is the authorization server, for example
// https://example.okta.com/oauth2/default.
type OIDCConfig struct {
	// Issuer is the provider's issuer URL. Discovery and keys come from it.
	Issuer string
	// ClientID is this platform's web client. ID tokens must be issued to it.
	ClientID string
	// Audience is what an access token must be issued for. Bearer tokens
	// with any other audience are rejected.
	Audience string
	// Tenant is the scope every caller is confined to, unless TenantClaim
	// names a claim that carries it.
	Tenant string
	// TenantClaim optionally names a claim holding the caller's tenant.
	TenantClaim string
	// GroupsClaim names the claim listing a person's groups. Empty means
	// "groups".
	GroupsClaim string
	// Policy decides which roles a person's claims earn and what each role
	// allows. Nil means DefaultPolicy, which grants no role by itself.
	Policy *Policy
	// GroupRoles maps a provider group to a role. Each entry becomes a
	// grant added to Policy when the verifier is made, so a role it names
	// must be declared there. A group not granted anything grants nothing.
	GroupRoles map[string]Role
}

// Identity is what a policy's grants are matched against, taken from a
// verified token's claims. The email is included only when the token says
// it is verified, so "email domain" cannot be met by an address nobody
// proved they own.
func (c OIDCConfig) Identity(subject string, claims map[string]any) (authz.Identity, error) {
	tenant, err := c.tenant(claims)
	if err != nil {
		return authz.Identity{}, err
	}
	groups := c.GroupsClaim
	if groups == "" {
		groups = "groups"
	}
	id := authz.Identity{Subject: subject, Tenant: tenant, Groups: strs(claims[groups]), Claims: claims}
	if verified, _ := claims["email_verified"].(bool); verified {
		id.Email = str(claims["email"])
	}
	return id, nil
}

func (c OIDCConfig) tenant(claims map[string]any) (string, error) {
	if c.TenantClaim == "" {
		return c.Tenant, nil
	}
	t := str(claims[c.TenantClaim])
	if t == "" {
		return "", fmt.Errorf("%w: token has no %q claim", ErrUnauthenticated, c.TenantClaim)
	}
	return t, nil
}

func (c OIDCConfig) validate() error {
	switch {
	case c.Issuer == "":
		return errors.New("auth: oidc needs an issuer")
	case !strings.HasPrefix(c.Issuer, "https://") && !isLoopbackURL(c.Issuer):
		return fmt.Errorf("auth: issuer %q must be https", c.Issuer)
	case c.ClientID == "":
		return errors.New("auth: oidc needs a client id")
	case c.Audience == "":
		return errors.New("auth: oidc needs an audience, or any token from the issuer would be accepted")
	case c.Tenant == "" && c.TenantClaim == "":
		return errors.New("auth: oidc needs a tenant or a tenant claim")
	}
	return nil
}

func isLoopbackURL(u string) bool {
	return strings.HasPrefix(u, "http://127.0.0.1:") || strings.HasPrefix(u, "http://localhost:")
}

// Verifier turns tokens from the identity provider into principals.
type Verifier struct {
	cfg OIDCConfig
	// policy is cfg.Policy with cfg.GroupRoles added as grants.
	policy   *Policy
	provider *oidc.Provider
	id       *oidc.IDTokenVerifier
	access   *oidc.IDTokenVerifier
}

// NewVerifier discovers the provider. It fails if the provider is unreachable,
// because a server that cannot verify tokens must not start.
func NewVerifier(ctx context.Context, cfg OIDCConfig) (*Verifier, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	policy := cfg.Policy
	if policy == nil {
		policy = DefaultPolicy()
	}
	// Before discovery, so a bad table fails without a network call.
	policy, err := policy.WithGroupRoles(cfg.GroupRoles)
	if err != nil {
		return nil, err
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("auth: discover %s: %w", cfg.Issuer, err)
	}
	return &Verifier{
		cfg:      cfg,
		policy:   policy,
		provider: provider,
		id:       provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		access:   provider.Verifier(&oidc.Config{ClientID: cfg.Audience}),
	}, nil
}

// Issuer identifies the authority used for discovery and token verification.
func (v *Verifier) Issuer() string { return v.cfg.Issuer }

// Tenant is the one every caller is in, or empty when a claim says which.
func (v *Verifier) Tenant() string {
	if v.cfg.TenantClaim != "" {
		return ""
	}
	return v.cfg.Tenant
}

// Policy is what the verifier assigns roles with: the configured policy plus
// the GroupRoles grants.
func (v *Verifier) Policy() *Policy { return v.policy }

// Provider exposes the discovered endpoints for the sign-in flow.
func (v *Verifier) Provider() *oidc.Provider { return v.provider }

// IDToken verifies a sign-in's ID token and returns the person. nonce must be
// the value this server sent with the authorization request.
func (v *Verifier) IDToken(ctx context.Context, raw, nonce string) (Principal, error) {
	p, _, err := v.SignIn(ctx, raw, nonce)
	return p, err
}

// Kept is what a browser session keeps of a person a sign-in verified: their
// subject and the ID token's claims, which is all a policy's grants match,
// without the claims that only make the token a token (tokenOnly). Any
// server process gives the person their roles again from it (Recall), under
// that process's policy, so a session outlives the process that made it.
// Only SignIn makes one; a server stores it and never reads one from a
// request.
type Kept struct {
	Subject string         `json:"subject"`
	Claims  map[string]any `json:"claims"`
}

// tokenOnly are the claims that say how a token was issued, not who it
// names. A session does not keep them. The issuer and audience are kept:
// Recall checks them.
var tokenOnly = []string{"nonce", "at_hash", "c_hash", "iat", "exp", "nbf", "auth_time", "jti"}

// SignIn verifies a sign-in's ID token as IDToken does, and returns as well
// what a browser session keeps of the person.
func (v *Verifier) SignIn(ctx context.Context, raw, nonce string) (Principal, Kept, error) {
	subject, claims, err := v.verifyIDToken(ctx, raw, nonce, time.Time{}, time.Time{})
	if err != nil {
		return Principal{}, Kept{}, err
	}
	p, err := v.person(subject, claims)
	if err != nil {
		return Principal{}, Kept{}, err
	}
	kept := make(map[string]any, len(claims))
	for k, c := range claims {
		if !slices.Contains(tokenOnly, k) {
			kept[k] = c
		}
	}
	return p, Kept{Subject: subject, Claims: kept}, nil
}

// Recall is the person a session kept, with the roles this process's policy
// gives them. A session whose sign-in another issuer or another client made,
// as after the deployment changed either, signs nobody in.
func (v *Verifier) Recall(k Kept) (Principal, error) {
	if k.Subject == "" || !v.issued(str(k.Claims["iss"])) || !slices.Contains(audiences(k.Claims["aud"]), v.cfg.ClientID) {
		return Principal{}, ErrUnauthenticated
	}
	return v.person(k.Subject, k.Claims)
}

// ProvenAddress is the address a session's sign-in verified as the person's,
// or "" when the issuer did not say it did. An address it only passes on is
// one anybody could have typed.
func (v *Verifier) ProvenAddress(k Kept) string {
	verified, _ := k.Claims["email_verified"].(bool)
	if v.cfg.Issuer == googleIssuer {
		return GoogleAddress(str(k.Claims["email"]), str(k.Claims["hd"]), verified)
	}
	address, ok := Mailbox(str(k.Claims["email"]))
	if !ok || !verified {
		return ""
	}
	return address
}

// issued reports whether iss names this verifier's issuer. Google writes its
// own without the scheme at times, which go-oidc accepts, and so does this.
func (v *Verifier) issued(iss string) bool {
	return iss == v.cfg.Issuer || (v.cfg.Issuer == "https://accounts.google.com" && iss == "accounts.google.com")
}

// audiences reads a token's "aud", which is one string or a list of them.
func audiences(aud any) []string {
	if s, ok := aud.(string); ok {
		return []string{s}
	}
	return strs(aud)
}

// FreshIDToken also requires the issuer to attest a new authentication for
// this challenge. Token issue time alone does not establish user presence.
func (v *Verifier) FreshIDToken(ctx context.Context, raw, nonce string, started, now time.Time) (Principal, error) {
	if started.IsZero() || now.Before(started) {
		return Principal{}, ErrUnauthenticated
	}
	subject, claims, err := v.verifyIDToken(ctx, raw, nonce, started, now)
	if err != nil {
		return Principal{}, err
	}
	return v.person(subject, claims)
}

// verifyIDToken checks an ID token and returns its subject and claims.
func (v *Verifier) verifyIDToken(ctx context.Context, raw, nonce string, started, now time.Time) (string, map[string]any, error) {
	tok, err := v.id.Verify(ctx, raw)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if nonce == "" || tok.Nonce != nonce {
		return "", nil, fmt.Errorf("%w: nonce mismatch", ErrUnauthenticated)
	}
	if !started.IsZero() {
		var fresh struct {
			AuthTime int64 `json:"auth_time"`
		}
		if err := tok.Claims(&fresh); err != nil || fresh.AuthTime < started.Unix() || fresh.AuthTime > now.Unix() {
			return "", nil, fmt.Errorf("%w: sign-in freshness could not be verified", ErrUnauthenticated)
		}
	}
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	return tok.Subject, claims, nil
}

// Bearer verifies an access token presented on an API request. A token with
// groups is a person. A token without is a machine, and gets only its scopes.
func (v *Verifier) Bearer(ctx context.Context, raw string) (Principal, error) {
	tok, err := v.access.Verify(ctx, raw)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return Principal{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if _, isPerson := claims[v.cfg.GroupsClaim]; isPerson {
		return v.person(tok.Subject, claims)
	}
	tenant, err := v.cfg.tenant(claims)
	if err != nil {
		return Principal{}, err
	}
	// A machine is never given roles, so the policy cannot widen it. It
	// gets exactly the scopes on its token. It still carries the policy, so
	// the people a client maps it to (act_as, a relayed click) are given
	// the roles the policy grants them, not the built-in policy's.
	p := Principal{Subject: tok.Subject, Tenant: tenant, Kind: Machine, Name: str(claims["cid"]), policy: v.policy}
	for _, s := range scopes(claims) {
		name, ok := strings.CutPrefix(s, ScopePrefix)
		if !ok {
			continue
		}
		for _, perm := range Permissions() {
			if string(perm) == name {
				p.Scopes = append(p.Scopes, perm)
			}
		}
	}
	return p, nil
}

func (v *Verifier) person(subject string, claims map[string]any) (Principal, error) {
	id, err := v.cfg.Identity(subject, claims)
	if err != nil {
		return Principal{}, err
	}
	// The grants that matched are kept with the roles, so a decision can
	// later say which grant gave a role. The claims themselves are not.
	held := v.policy.c.Held(id)
	var roles []Role
	for _, h := range held {
		roles = append(roles, Role(h.Role))
	}
	p := Principal{
		Subject: subject,
		Tenant:  id.Tenant,
		Kind:    User,
		Name:    str(claims["name"]),
		Email:   str(claims["email"]),
		Roles:   roles,
		policy:  v.policy,
		held:    held,
	}
	return p, nil
}

// scopes reads Okta's "scp" array or the standard space-separated "scope".
func scopes(claims map[string]any) []string {
	if s := strs(claims["scp"]); len(s) > 0 {
		return s
	}
	return strings.Fields(str(claims["scope"]))
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func strs(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{x}
	}
	return nil
}
