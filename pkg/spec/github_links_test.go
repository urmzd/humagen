package spec

import (
	"strings"
	"testing"
)

// GitHub posts link to the console only where a reader on GitHub could
// open it, unless the file says otherwise.
func TestGitHubLinksPublished(t *testing.T) {
	for _, c := range []struct {
		setting, auth, url string
		want               bool
	}{
		{"auto", "oidc", "https://humagen.example", true},
		{"", "oidc", "https://humagen.example", true},
		{"auto", "okta", "https://humagen.example", true},
		{"auto", "tailscale", "https://humagen.tail1234.ts.net", false},
		{"auto", "iap", "https://platform.example.com", true},
		{"auto", "iap", "https://humagen.tail1234.ts.net", false},
		{"auto", "dev", "http://localhost:8080", false},
		{"auto", "mock", "http://127.0.0.1:8080", false},
		{"auto", "oidc", "http://localhost:8080", false},
		{"auto", "oidc", "http://[::1]:8080", false},
		{"auto", "oidc", "", false},
		{"auto", "custom", "https://humagen.example", false},
		{"auto", "oidc", "https://10.0.0.5", false},
		{"auto", "oidc", "https://172.16.4.2:8443", false},
		{"auto", "oidc", "https://192.168.1.10", false},
		{"auto", "oidc", "https://100.101.102.103", false},
		{"auto", "oidc", "https://169.254.1.1", false},
		{"auto", "oidc", "https://[fe80::1]", false},
		{"auto", "oidc", "https://[fd00::1]", false},
		{"auto", "oidc", "https://0.0.0.0:8080", false},
		{"auto", "oidc", "https://[::]:8080", false},
		{"auto", "oidc", "https://humagen.tail1234.ts.net", false},
		{"auto", "oidc", "https://HUMAGEN.TAIL1234.TS.NET.", false},
		{"auto", "oidc", "https://humagen.local", false},
		{"auto", "oidc", "https://humagen.corp.internal", false},
		{"auto", "oidc", "https://app.localhost", false},
		{"auto", "oidc", "https://humagen", false},
		{"auto", "oidc", "https://humagen.home.arpa", false},
		{"auto", "oidc", "https://humagen.lan", false},
		{"auto", "oidc", "https://203.0.113.7", true},
		{"auto", "oidc", "https://humagen.example.com:8443", true},
		{"always", "tailscale", "https://humagen.tail1234.ts.net", true},
		{"never", "oidc", "https://humagen.example", false},
		{"sometimes", "oidc", "https://humagen.example", false},
	} {
		if got := GitHubLinksPublished(c.setting, c.auth, c.url); got != c.want {
			t.Errorf("GitHubLinksPublished(%q, %q, %q) = %v, want %v", c.setting, c.auth, c.url, got, c.want)
		}
	}
}

func TestGitHubLinksSetting(t *testing.T) {
	var s System
	s.Defaults()
	if s.Spec.Server.GitHubLinks != GitHubLinksAuto {
		t.Fatalf("default github_links = %q, want auto", s.Spec.Server.GitHubLinks)
	}
	for _, v := range []string{"", "auto", "always", "never"} {
		if err := (Server{GitHubLinks: v}).check(); err != nil {
			t.Errorf("github_links %q: %v", v, err)
		}
	}
	if err := (Server{GitHubLinks: "yes"}).check(); err == nil || !strings.Contains(err.Error(), "github_links") {
		t.Fatalf("github_links yes: %v", err)
	}
}
