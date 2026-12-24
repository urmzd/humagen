package auth_test

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/auth/authtest"
)

func gitHub(t *testing.T, g *authtest.GitHub) *auth.Provider {
	t.Helper()
	p, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "Iv1.humagen", ClientSecret: "s", Organizations: []string{"acme"}, URL: g.URL})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGitHubSignsInAMemberByTheirNumber(t *testing.T) {
	g := authtest.NewGitHub(t)
	g.Emails = `[{"email":"old@example.com","primary":false,"verified":true},{"email":"octo@example.com","primary":true,"verified":true}]`
	p := gitHub(t, g)
	kept, err := p.SignIn(t.Context(), &oauth2.Token{AccessToken: "ghu_1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if kept.Subject != "583231" || p.Account(kept) != "octocat" {
		t.Fatalf("kept = %+v", kept)
	}
	pol, err := auth.ParsePolicy("test", `role admin { allow * on * }
role viewer { allow read on * }
grant admin to subject "583231"
grant admin to email domain "example.com"
grant admin to claim account = "octocat"
grant viewer to subject "github:583231"`)
	if err != nil {
		t.Fatal(err)
	}
	who, err := p.Recall(kept, "acme", pol)
	if err != nil {
		t.Fatal(err)
	}
	// Only a grant that names GitHub's own person counts: not a subject of
	// the deployment's issuer that reads the same, an address or a claim.
	if who.Subject != "github:583231" || who.Email != "octo@example.com" || who.Name != "The Octocat" || len(who.Roles) != 1 || who.Roles[0] != auth.Viewer {
		t.Fatalf("who = %+v", who)
	}
	if len(g.Revoked) != 1 || g.Revoked[0] != "ghu_1" {
		t.Fatalf("the token was not ended after it was read: %v", g.Revoked)
	}
	// A renamed account is the same person, and one that took its old name is not.
	g.Set(func(g *authtest.GitHub) { g.Login = "octocat-2" })
	if again, err := p.SignIn(t.Context(), &oauth2.Token{AccessToken: "ghu_2"}, ""); err != nil || again.Subject != kept.Subject {
		t.Fatalf("renamed: %+v, %v", again, err)
	}
	if _, err := p.Recall(auth.Kept{Subject: "1", Claims: map[string]any{"iss": g.URL, "aud": "another-app"}}, "acme", pol); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("a session another app made: %v", err)
	}
}

func TestGitHubLetsInOnlyItsOrganizations(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*authtest.GitHub)
		want   error
	}{
		"no organization":      {func(g *authtest.GitHub) { g.Memberships = nil }, auth.ErrNotAdmitted},
		"another organization": {func(g *authtest.GitHub) { g.Memberships = map[string]string{"acme-fans": "active"} }, auth.ErrNotAdmitted},
		"only invited":         {func(g *authtest.GitHub) { g.Memberships = map[string]string{"acme": "pending"} }, auth.ErrNotAdmitted},
		"a bot":                {func(g *authtest.GitHub) { g.Type = "Bot" }, auth.ErrUnauthenticated},
		"nobody":               {func(g *authtest.GitHub) { g.ID = 0 }, auth.ErrUnauthenticated},
	} {
		t.Run(name, func(t *testing.T) {
			g := authtest.NewGitHub(t)
			tt.change(g)
			if _, err := gitHub(t, g).SignIn(t.Context(), &oauth2.Token{AccessToken: "ghu_1"}, ""); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
	// An address GitHub has not verified is no address.
	g := authtest.NewGitHub(t)
	g.Emails = `[{"email":"boss@example.com","primary":true,"verified":false}]`
	kept, err := gitHub(t, g).SignIn(t.Context(), &oauth2.Token{AccessToken: "ghu_1"}, "")
	if err != nil || kept.Claims["email"] != "" {
		t.Fatalf("%+v, %v", kept, err)
	}
}

func TestSlackSignsInAWorkspacesMember(t *testing.T) {
	iss := authtest.New(t)
	p, err := auth.NewSlack(t.Context(), auth.SlackConfig{ClientID: "1.2", ClientSecret: "s", Teams: []string{"T0ACME"}, Issuer: iss.URL})
	if err != nil {
		t.Fatal(err)
	}
	if p.Params["team"] != "T0ACME" {
		t.Fatalf("params = %v", p.Params)
	}
	token := func(aud string, claims map[string]any) *oauth2.Token {
		return (&oauth2.Token{}).WithExtra(map[string]any{"id_token": iss.Sign(t, "U0ADA", aud, claims)})
	}
	good := map[string]any{"nonce": "n", "https://slack.com/team_id": "T0ACME", "name": "Ada", "email": "ada@example.com", "email_verified": true}
	kept, err := p.SignIn(t.Context(), token("1.2", good), "n")
	if err != nil || kept.Subject != "T0ACME:U0ADA" || kept.Claims["email"] != "ada@example.com" {
		t.Fatalf("%+v, %v", kept, err)
	}
	with := func(k string, v any) map[string]any {
		out := map[string]any{}
		for name, value := range good {
			out[name] = value
		}
		out[k] = v
		return out
	}
	if _, err := p.SignIn(t.Context(), token("1.2", with("https://slack.com/team_id", "T0OTHER")), "n"); !errors.Is(err, auth.ErrNotAdmitted) {
		t.Fatalf("another workspace: %v", err)
	}
	for name, tok := range map[string]*oauth2.Token{
		"no workspace":  token("1.2", with("https://slack.com/team_id", "")),
		"another nonce": token("1.2", with("nonce", "m")),
		"another app":   token("3.4", good),
		"no id token":   {AccessToken: "xoxp"},
		"forged":        (&oauth2.Token{}).WithExtra(map[string]any{"id_token": iss.SignWith(t, "U0ADA", "1.2")}),
	} {
		if _, err := p.SignIn(t.Context(), tok, "n"); !errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotAdmitted) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if kept, err := p.SignIn(t.Context(), token("1.2", with("email_verified", false)), "n"); err != nil || kept.Claims["email"] != "" {
		t.Fatalf("an address Slack has not verified: %+v, %v", kept, err)
	}
}

func TestAProviderNamesWhoMaySignIn(t *testing.T) {
	for want, make := range map[string]func() error{
		"anyone with a GitHub account": func() error {
			_, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "a", ClientSecret: "b"})
			return err
		},
		"client secret": func() error {
			_, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "a", Organizations: []string{"acme"}})
			return err
		},
		"not an organization's login": func() error {
			_, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "a", ClientSecret: "b", Organizations: []string{"acme/core"}})
			return err
		},
		"not the https address": func() error {
			_, err := auth.NewGitHub(auth.GitHubConfig{ClientID: "a", ClientSecret: "b", Organizations: []string{"acme"}, URL: "http://github.example.com"})
			return err
		},
		"anyone with a Slack account": func() error {
			_, err := auth.NewSlack(t.Context(), auth.SlackConfig{ClientID: "a", ClientSecret: "b"})
			return err
		},
		"not a workspace ID": func() error {
			_, err := auth.NewSlack(t.Context(), auth.SlackConfig{ClientID: "a", ClientSecret: "b", Teams: []string{"acme.slack.com"}})
			return err
		},
	} {
		if err := make(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
