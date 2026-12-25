package auth

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// googleIssuer and the addresses in NewGoogle are what Google publishes at
// https://accounts.google.com/.well-known/openid-configuration.
const googleIssuer = "https://accounts.google.com"

// GoogleConfig describes Sign in with Google beside another issuer. A server
// whose own issuer is Google needs none.
type GoogleConfig struct {
	ClientID, ClientSecret string
	// Domains are the Google Workspace domains whose accounts may sign in.
	Domains []string
	// Addresses are accounts that may sign in one by one, such as a
	// contractor's own at gmail.com.
	Addresses []string
	// Issuer is Google's, unless a test has its own.
	Issuer string
}

// GoogleAddress is the address of a Google account when Google says whose it
// is now, and "" otherwise: a Workspace account's, which carries its domain
// hd, or one at gmail.com. Google checked any other address once, and does not
// say who has it since.
func GoogleAddress(email, hd string, verified bool) string {
	address, ok := Mailbox(email)
	if !ok || !verified || hd == "" && !strings.HasSuffix(address, "@gmail.com") {
		return ""
	}
	return address
}

// NewGoogle returns Sign in with Google. There are three kinds of Google
// account, and an address tells them apart less well than it seems:
//
//   - A Workspace account carries its domain, hd, which Google signs. A domain
//     is matched against that alone.
//   - A gmail.com account has no domain. It is let in by its address.
//   - Anyone can make an account on an address held elsewhere, such as
//     ada@acme.com. Google checked it once and does not say who has it now, so
//     such an account is never let in, whatever is named.
//
// ctx carries the HTTP client Google's keys are read with, for as long as the
// server runs.
func NewGoogle(ctx context.Context, c GoogleConfig) (*Provider, error) {
	if c.ClientID == "" || c.ClientSecret == "" {
		return nil, errors.New("auth: Google sign-in needs a client id and a client secret")
	}
	if len(c.Domains) == 0 && len(c.Addresses) == 0 {
		return nil, errors.New("auth: Google sign-in needs the Workspace domains or the addresses that may sign in, or anyone with a Google account could")
	}
	in, err := newMailboxes("Google", c.Domains, c.Addresses)
	if err != nil {
		return nil, err
	}
	issuer, keys := googleIssuer, "https://www.googleapis.com/oauth2/v3/certs"
	endpoint := oauth2.Endpoint{AuthURL: issuer + "/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}
	if c.Issuer != "" && c.Issuer != googleIssuer {
		if !isLoopbackURL(c.Issuer) {
			return nil, errors.New("auth: Google sign-in: only a test names another issuer")
		}
		issuer = c.Issuer
		endpoint.AuthURL, endpoint.TokenURL, keys = issuer+"/authorize", issuer+"/token", issuer+"/keys"
	}
	verifier := oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, keys), &oidc.Config{ClientID: c.ClientID})
	p := &Provider{
		ID: "google", Name: "Google", Issuer: issuer, ClientID: c.ClientID, Endpoint: endpoint,
		Scopes: []string{"openid", "profile", "email"},
		Choose: map[string]string{"prompt": "select_account"},
		identify: func(ctx context.Context, tok *oauth2.Token, nonce string) (providerPerson, error) {
			var claims struct {
				Domain   string `json:"hd"`
				Name     string `json:"name"`
				Email    string `json:"email"`
				Verified bool   `json:"email_verified"`
			}
			subject, err := idToken(ctx, verifier, tok, nonce, &claims)
			if err != nil {
				return providerPerson{}, err
			}
			address := GoogleAddress(claims.Email, claims.Domain, claims.Verified)
			if !slices.Contains(in.domains, strings.ToLower(claims.Domain)) && !slices.Contains(in.addresses, address) {
				return providerPerson{}, ErrNotAdmitted
			}
			return providerPerson{Subject: subject, Name: claims.Name, Email: address, Account: claims.Email}, nil
		},
	}
	if len(in.domains) == 1 && len(in.addresses) == 0 {
		// Google offers that domain's accounts. It is a hint: a browser can
		// change it, so what comes back is checked all the same.
		p.Params = map[string]string{"hd": in.domains[0]}
	}
	return p, nil
}
