package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/authz"
)

// Provider is one more way for a person to sign in, beside the deployment's
// own issuer (Verifier). It says who a person is and nothing more: it issues
// no machine tokens, its token is read once and dropped, and what it says of
// a person's groups or address earns them no role.
//
// Anyone in the world can have an account at one of these, so a provider is
// made only with the organizations, workspaces, domains or addresses it lets in.
type Provider struct {
	// ID names the provider in addresses: "google", "github", "slack" or
	// "email".
	ID string
	// Name is what a person reads, such as "GitHub".
	Name string
	// Issuer is the authority a subject belongs to.
	Issuer   string
	ClientID string
	Endpoint oauth2.Endpoint
	Scopes   []string
	// Params are sent with each authorization request.
	Params map[string]string
	// Choose are sent as well when a person adds the provider to their own
	// sign-in, so they pick the account rather than have one picked.
	Choose map[string]string

	// identify asks the provider who a token was given for.
	identify func(ctx context.Context, tok *oauth2.Token, nonce string) (providerPerson, error)
	// still, when set, reports whether someone who signed in may stay signed
	// in, for what can be told without asking the provider.
	still func(Kept) bool
}

// providerPerson is who a provider says signed in.
type providerPerson struct {
	Subject, Name, Email, Account string
}

// ErrNotAdmitted reports a person the provider vouches for who is in none of
// the organizations or workspaces that may sign in.
var ErrNotAdmitted = fmt.Errorf("%w: not in an organization that may sign in", ErrUnauthenticated)

// SignIn is who a token was given for, as a session keeps them.
func (p *Provider) SignIn(ctx context.Context, tok *oauth2.Token, nonce string) (Kept, error) {
	who, err := p.identify(ctx, tok, nonce)
	if err != nil {
		return Kept{}, err
	}
	if who.Subject == "" {
		return Kept{}, ErrUnauthenticated
	}
	return p.keep(who), nil
}

func (p *Provider) keep(who providerPerson) Kept {
	return Kept{Subject: who.Subject, Claims: map[string]any{
		"iss": p.Issuer, "aud": p.ClientID, "name": who.Name, "email": who.Email, "account": who.Account,
	}}
}

// Made reports whether a session's sign-in was this provider's.
func (p *Provider) Made(k Kept) bool { return str(k.Claims["iss"]) == p.Issuer }

// Account is what a person this provider signed in is called there.
func (p *Provider) Account(k Kept) string { return str(k.Claims["account"]) }

// Recall is the person a session kept, in tenant and under policy. Their
// subject carries the provider's name, so it is never taken for a subject of
// the deployment's own issuer. Only a grant to that subject earns a role: a
// provider's word on a person's address or groups is not the deployment's.
func (p *Provider) Recall(k Kept, tenant string, policy *Policy) (Principal, error) {
	if !p.Made(k) || k.Subject == "" || tenant == "" || str(k.Claims["aud"]) != p.ClientID || p.still != nil && !p.still(k) {
		return Principal{}, ErrUnauthenticated
	}
	subject := p.ID + ":" + k.Subject
	return Principal{
		Subject: subject, Tenant: tenant, Kind: User,
		Name: str(k.Claims["name"]), Email: str(k.Claims["email"]),
		Roles: policy.Roles(authz.Identity{Tenant: tenant, Subject: subject}),
	}.WithPolicy(policy), nil
}

const (
	// maxProviderAnswer bounds one answer of a provider's API.
	maxProviderAnswer = 1 << 20
	// maxMembershipPages bounds how many organizations of a person are read,
	// at 100 a page.
	maxMembershipPages = 10
	githubURL          = "https://github.com"
)

// GitHubConfig describes Sign in with GitHub, through a GitHub App or an
// OAuth app.
type GitHubConfig struct {
	ClientID, ClientSecret string
	// Organizations are the logins of the organizations whose members may
	// sign in. At least one is required.
	Organizations []string
	// URL is a GitHub Enterprise Server's address. Empty is github.com.
	URL string
	// HTTP makes the calls. Nil is the default client.
	HTTP *http.Client
}

var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// NewGitHub returns Sign in with GitHub. GitHub is no OpenID provider for
// people: it gives an access token, and its API says whose.
func NewGitHub(c GitHubConfig) (*Provider, error) {
	if c.ClientID == "" || c.ClientSecret == "" {
		return nil, errors.New("auth: GitHub sign-in needs a client id and a client secret")
	}
	if len(c.Organizations) == 0 {
		return nil, errors.New("auth: GitHub sign-in needs the organizations whose members may sign in, or anyone with a GitHub account could")
	}
	for _, org := range c.Organizations {
		if !githubLogin.MatchString(org) {
			return nil, fmt.Errorf("auth: GitHub sign-in: %q is not an organization's login", org)
		}
	}
	base, api := githubURL, "https://api.github.com"
	if c.URL != "" && strings.TrimRight(c.URL, "/") != githubURL {
		u, err := url.Parse(strings.TrimRight(c.URL, "/"))
		if err != nil || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !isLoopbackURL(u.String())) {
			return nil, fmt.Errorf("auth: GitHub sign-in: %q is not the https address of a GitHub Enterprise Server", c.URL)
		}
		base, api = u.String(), u.String()+"/api/v3"
	}
	g := &gitHub{GitHubConfig: c, api: api}
	return &Provider{
		ID: "github", Name: "GitHub", Issuer: base, ClientID: c.ClientID,
		Endpoint: oauth2.Endpoint{AuthURL: base + "/login/oauth/authorize", TokenURL: base + "/login/oauth/access_token", AuthStyle: oauth2.AuthStyleInParams},
		// An OAuth app needs these. A GitHub App ignores them: what its
		// token may read is the app's permissions.
		Scopes:   []string{"read:org", "user:email"},
		Params:   map[string]string{"allow_signup": "false"},
		Choose:   map[string]string{"prompt": "select_account"},
		identify: g.identify,
	}, nil
}

type gitHub struct {
	GitHubConfig
	api string
}

func (g *gitHub) identify(ctx context.Context, tok *oauth2.Token, _ string) (providerPerson, error) {
	// The token is good for these reads and no more.
	defer g.revoke(ctx, tok.AccessToken)
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
		Type  string `json:"type"`
	}
	if err := g.get(ctx, tok, "/user", &user); err != nil {
		return providerPerson{}, err
	}
	if user.ID <= 0 || user.Login == "" || user.Type != "User" {
		return providerPerson{}, fmt.Errorf("%w: GitHub did not say who signed in", ErrUnauthenticated)
	}
	in, err := g.member(ctx, tok)
	if err != nil {
		return providerPerson{}, err
	}
	if !in {
		return providerPerson{}, ErrNotAdmitted
	}
	name := user.Name
	if name == "" {
		name = user.Login
	}
	// The numeric ID, for a login can be changed and then taken by another.
	return providerPerson{Subject: strconv.FormatInt(user.ID, 10), Name: name, Email: g.email(ctx, tok), Account: user.Login}, nil
}

// member reports whether the person is an active member of an organization
// that may sign in. An invitation they have not accepted is not membership.
func (g *gitHub) member(ctx context.Context, tok *oauth2.Token) (bool, error) {
	for page := 1; page <= maxMembershipPages; page++ {
		var memberships []struct {
			State        string `json:"state"`
			Organization struct {
				Login string `json:"login"`
			} `json:"organization"`
		}
		if err := g.get(ctx, tok, "/user/memberships/orgs?state=active&per_page=100&page="+strconv.Itoa(page), &memberships); err != nil {
			return false, err
		}
		for _, m := range memberships {
			if m.State == "active" && slices.ContainsFunc(g.Organizations, func(org string) bool { return strings.EqualFold(org, m.Organization.Login) }) {
				return true, nil
			}
		}
		if len(memberships) < 100 {
			return false, nil
		}
	}
	return false, nil
}

// email is the person's primary address when GitHub has verified it and lets
// the app read it, and empty otherwise: a sign-in does without.
func (g *gitHub) email(ctx context.Context, tok *oauth2.Token) string {
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if g.get(ctx, tok, "/user/emails?per_page=100", &emails) != nil {
		return ""
	}
	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email
		}
	}
	return ""
}

func (g *gitHub) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return http.DefaultClient
}

func (g *gitHub) get(ctx context.Context, tok *oauth2.Token, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.api+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.client().Do(req)
	if err != nil {
		return fmt.Errorf("auth: GitHub could not be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderAnswer+1))
	if err != nil || resp.StatusCode != http.StatusOK || len(raw) > maxProviderAnswer || json.Unmarshal(raw, v) != nil {
		path, _, _ = strings.Cut(path, "?")
		return fmt.Errorf("%w: GitHub answered %d to GET %s", ErrUnauthenticated, resp.StatusCode, path)
	}
	return nil
}

// revoke ends the token at GitHub, best effort: one that is not ended is
// kept nowhere, and expires where the app's tokens do.
func (g *gitHub) revoke(ctx context.Context, token string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"access_token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, g.api+"/applications/"+url.PathEscape(g.ClientID)+"/token", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.SetBasicAuth(g.ClientID, g.ClientSecret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	if resp, err := g.client().Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

// slackIssuer and the addresses below are what Slack publishes at
// https://slack.com/.well-known/openid-configuration. They are written here
// so a server starts, and other sign-ins work, while Slack does not answer.
const slackIssuer = "https://slack.com"

// SlackConfig describes Sign in with Slack.
type SlackConfig struct {
	ClientID, ClientSecret string
	// Teams are the IDs of the Slack workspaces whose members may sign in,
	// such as T0123ABCD. At least one is required.
	Teams []string
	// Issuer is Slack's, unless a test has its own.
	Issuer string
}

var slackTeam = regexp.MustCompile(`^T[A-Z0-9]{2,31}$`)

// NewSlack returns Sign in with Slack, which is OpenID Connect. ctx carries
// the HTTP client Slack's keys are read with, for as long as the server runs.
func NewSlack(ctx context.Context, c SlackConfig) (*Provider, error) {
	if c.ClientID == "" || c.ClientSecret == "" {
		return nil, errors.New("auth: Slack sign-in needs a client id and a client secret")
	}
	if len(c.Teams) == 0 {
		return nil, errors.New("auth: Slack sign-in needs the workspaces whose members may sign in, or anyone with a Slack account could")
	}
	for _, team := range c.Teams {
		if !slackTeam.MatchString(team) {
			return nil, fmt.Errorf("auth: Slack sign-in: %q is not a workspace ID, such as T0123ABCD", team)
		}
	}
	issuer := slackIssuer
	endpoint := oauth2.Endpoint{AuthURL: issuer + "/openid/connect/authorize", TokenURL: issuer + "/api/openid.connect.token", AuthStyle: oauth2.AuthStyleInParams}
	keys := issuer + "/openid/connect/keys"
	if c.Issuer != "" && c.Issuer != slackIssuer {
		if !isLoopbackURL(c.Issuer) {
			return nil, errors.New("auth: Slack sign-in: only a test names another issuer")
		}
		issuer = c.Issuer
		endpoint.AuthURL, endpoint.TokenURL, keys = issuer+"/authorize", issuer+"/token", issuer+"/keys"
	}
	verifier := oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, keys), &oidc.Config{ClientID: c.ClientID})
	p := &Provider{
		ID: "slack", Name: "Slack", Issuer: issuer, ClientID: c.ClientID, Endpoint: endpoint,
		Scopes: []string{"openid", "profile", "email"},
		identify: func(ctx context.Context, tok *oauth2.Token, nonce string) (providerPerson, error) {
			var claims struct {
				Team     string `json:"https://slack.com/team_id"`
				Name     string `json:"name"`
				Email    string `json:"email"`
				Verified bool   `json:"email_verified"`
			}
			subject, err := idToken(ctx, verifier, tok, nonce, &claims)
			if err != nil {
				return providerPerson{}, err
			}
			if claims.Team == "" {
				return providerPerson{}, fmt.Errorf("%w: Slack did not say who signed in", ErrUnauthenticated)
			}
			if !slices.Contains(c.Teams, claims.Team) {
				return providerPerson{}, ErrNotAdmitted
			}
			if !claims.Verified {
				claims.Email = ""
			}
			// Slack does not say its user IDs are unique across workspaces,
			// so a person is one of a workspace's.
			return providerPerson{Subject: claims.Team + ":" + subject, Name: claims.Name, Email: claims.Email, Account: claims.Name}, nil
		},
	}
	if len(c.Teams) == 1 {
		// Slack opens this workspace's sign-in rather than ask which.
		p.Params = map[string]string{"team": c.Teams[0]}
	}
	return p, nil
}

// idToken reads the claims of the ID token a sign-in with nonce ended with,
// and returns its subject.
func idToken(ctx context.Context, verifier *oidc.IDTokenVerifier, tok *oauth2.Token, nonce string, claims any) (string, error) {
	raw, _ := tok.Extra("id_token").(string)
	t, err := verifier.Verify(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if nonce == "" || t.Nonce != nonce {
		return "", fmt.Errorf("%w: nonce mismatch", ErrUnauthenticated)
	}
	if t.Subject == "" {
		return "", fmt.Errorf("%w: the token names nobody", ErrUnauthenticated)
	}
	if err := t.Claims(claims); err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	return t.Subject, nil
}
