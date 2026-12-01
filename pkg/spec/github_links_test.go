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
		{"auto", "dev", "http://localhost:8080", false},
		{"auto", "mock", "http://127.0.0.1:8080", false},
		{"auto", "oidc", "http://localhost:8080", false},
		{"auto", "oidc", "http://[::1]:8080", false},
		{"auto", "oidc", "", false},
		{"auto", "custom", "https://humagen.example", false},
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
