package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOtherWaysToSignIn(t *testing.T) {
	const oidc = "kind: oidc\n    oidc: {issuer: https://login.example.com, client_id: humagen, audience: humagen, name: Acme ID}\n"
	const relay = "  notifications:\n    email: {address: 'smtp.example.com:587', from: humagen@example.com}\n"
	parse := func(auth string) (Config, error) {
		path := filepath.Join(t.TempDir(), "humagen.yaml")
		if err := os.WriteFile(path, []byte("api_version: humagen/v1\nkind: System\nmetadata: {name: acme}\nspec:\n  auth:\n    "+auth), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(path)
	}
	cfg, err := parse(oidc + "    github: {client_id: Iv1.x, client_secret: {ref: env:HUMAGEN_SIGNIN_GITHUB_CLIENT_SECRET}, organizations: [acme]}\n    slack: {client_id: '1.2', client_secret: {ref: env:HUMAGEN_SIGNIN_SLACK_CLIENT_SECRET}, teams: [T0ACME]}\n")
	if err != nil {
		t.Fatal(err)
	}
	if a := cfg.System.Spec.Auth; a.GitHub == nil || a.GitHub.Organizations[0] != "acme" || a.Slack == nil || a.Slack.Teams[0] != "T0ACME" {
		t.Fatalf("auth = %+v", a)
	}
	cfg, err = parse(oidc + "    email: {domains: [acme.com], addresses: [contractor@gmail.com]}\n" + relay)
	if err != nil {
		t.Fatal(err)
	}
	if e := cfg.System.Spec.Auth.Email; e == nil || e.Domains[0] != "acme.com" || e.Addresses[0] != "contractor@gmail.com" {
		t.Fatalf("auth.email = %+v", e)
	}
	for want, auth := range map[string]string{
		"anyone with a Google account":    oidc + "    google: {client_id: web, client_secret: {ref: env:X}}\n",
		"anyone with a mailbox could":     oidc + "    email: {}\n" + relay,
		"anyone can have a mailbox":       oidc + "    email: {domains: [gmail.com]}\n" + relay,
		"through notifications.email":     oidc + "    email: {domains: [acme.com]}\n",
		"email sign people in beside an ": "kind: iap\n    email: {domains: [acme.com]}\n" + relay,
		"anyone with a GitHub account":    oidc + "    github: {client_id: Iv1.x, client_secret: {ref: env:X}}\n",
		"anyone with a Slack account":     oidc + "    slack: {client_id: '1.2', client_secret: {ref: env:X}}\n",
		"auth.kind must be oidc":          "kind: iap\n    github: {client_id: Iv1.x, organizations: [acme]}\n",
		"auth.tenant must be fixed":       oidc + "    tenant: {claim: org}\n    github: {client_id: Iv1.x, organizations: [acme]}\n",
		"unknown field":                   oidc + "    github: {client_id: Iv1.x, orgs: [acme]}\n",
	} {
		if _, err := parse(auth); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
