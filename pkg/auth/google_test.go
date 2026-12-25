package auth_test

import (
	"errors"
	"maps"
	"testing"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/auth/authtest"
)

func TestGoogleLetsInOnlyAccountsGoogleVouchesFor(t *testing.T) {
	iss := authtest.New(t)
	p, err := auth.NewGoogle(t.Context(), auth.GoogleConfig{
		ClientID: "web", ClientSecret: "s", Domains: []string{"Acme.com"},
		Addresses: []string{"contractor@gmail.com", "guest@partner.com"}, Issuer: iss.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	token := func(aud string, claims map[string]any) *oauth2.Token {
		all := map[string]any{"nonce": "n", "name": "Ada", "email_verified": true}
		maps.Copy(all, claims)
		return (&oauth2.Token{}).WithExtra(map[string]any{"id_token": iss.Sign(t, "1057", aud, all)})
	}
	for name, tt := range map[string]struct {
		claims map[string]any
		in     bool
	}{
		"a Workspace account":                          {map[string]any{"hd": "acme.com", "email": "ada@acme.com"}, true},
		"one at the domain's other name":               {map[string]any{"hd": "acme.com", "email": "ada@acme.dev"}, true},
		"another Workspace":                            {map[string]any{"hd": "evil.com", "email": "ada@evil.com"}, false},
		"another Workspace claiming an address here":   {map[string]any{"hd": "evil.com", "email": "ada@acme.com"}, false},
		"an account made on an address here":           {map[string]any{"email": "ada@acme.com"}, false},
		"a gmail.com account named":                    {map[string]any{"email": "Contractor@gmail.com"}, true},
		"a gmail.com account not named":                {map[string]any{"email": "other@gmail.com"}, false},
		"one Google has not verified":                  {map[string]any{"email": "contractor@gmail.com", "email_verified": false}, false},
		"a named guest from their Workspace":           {map[string]any{"hd": "partner.com", "email": "guest@partner.com"}, true},
		"another of theirs":                            {map[string]any{"hd": "partner.com", "email": "other@partner.com"}, false},
		"an account made on the named guest's address": {map[string]any{"email": "guest@partner.com"}, false},
		"no address and no domain":                     {map[string]any{}, false},
	} {
		kept, err := p.SignIn(t.Context(), token("web", tt.claims), "n")
		switch {
		case tt.in && (err != nil || kept.Subject != "1057"):
			t.Errorf("%s: %+v, %v", name, kept, err)
		case !tt.in && !errors.Is(err, auth.ErrNotAdmitted):
			t.Errorf("%s: %+v, %v", name, kept, err)
		}
	}
	good := map[string]any{"hd": "acme.com", "email": "ada@acme.com"}
	for name, tt := range map[string]struct {
		tok   *oauth2.Token
		nonce string
	}{
		"another app":   {token("other", good), "n"},
		"another nonce": {token("web", good), "m"},
		"no nonce":      {token("web", good), ""},
		"no id token":   {&oauth2.Token{AccessToken: "ya29"}, "n"},
		"forged":        {(&oauth2.Token{}).WithExtra(map[string]any{"id_token": iss.SignWith(t, "1057", "web")}), "n"},
	} {
		if _, err := p.SignIn(t.Context(), tt.tok, tt.nonce); !errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotAdmitted) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGoogleIsTheIssuerItsPeopleHadBefore(t *testing.T) {
	p, err := auth.NewGoogle(t.Context(), auth.GoogleConfig{ClientID: "web", ClientSecret: "s", Domains: []string{"acme.com"}})
	if err != nil {
		t.Fatal(err)
	}
	// A server that moves from Google to another main issuer, and offers
	// Google beside it, finds the same people by the same issuer and subject.
	if p.Issuer != "https://accounts.google.com" || p.Params["hd"] != "acme.com" {
		t.Fatalf("issuer %q, params %v", p.Issuer, p.Params)
	}
	two, err := auth.NewGoogle(t.Context(), auth.GoogleConfig{ClientID: "web", ClientSecret: "s", Domains: []string{"acme.com"}, Addresses: []string{"contractor@gmail.com"}})
	if err != nil || two.Params["hd"] != "" {
		t.Fatalf("a named gmail.com account is not offered: %v, %v", two.Params, err)
	}
	for _, c := range []auth.GoogleConfig{
		{ClientID: "web", ClientSecret: "s"},
		{ClientID: "web", ClientSecret: "s", Domains: []string{"gmail.com"}},
		{ClientID: "web", Domains: []string{"acme.com"}},
		{ClientID: "web", ClientSecret: "s", Domains: []string{"acme.com"}, Issuer: "https://evil.com"},
	} {
		if _, err := auth.NewGoogle(t.Context(), c); err == nil {
			t.Errorf("%+v is taken", c)
		}
	}
}
