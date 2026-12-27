package platform_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/signature"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/webhooktest"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/library"
)

// skillOnPullRequest is a GitHub workspace with a given cast:
// "reviewer" answers acme/repo#7, and repo-check is
// published. It returns what delivers a comment that asks it something.
func skillOnPullRequest(t *testing.T, c *cast) (*platform.Platform, *github.Fake, func(id int, text string)) {
	t.Helper()
	f := &fakes{}
	fake := f.githubFor("token-gh")
	cfg := f.config()
	cfg.GitHubAPI = func(token string) github.API {
		if token == "token-gh" {
			return fake
		}
		return f.githubFor(token)
	}
	p := loading(t, c, nil, cfg)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "repo-check", "READ THE PULL REQUEST", nil)
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true,
			Identity:     clients.Identity{Owners: []string{"acme"}, Installation: "101"},
			DefaultAgent: "reviewer", Bots: map[string]string{"reviewer": "reviewer"},
			GitHub: &clients.GitHubOptions{Login: "humagen-token"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	pull := github.Context{Subject: github.ContextSubject{Number: 7, Title: "PULL-REQUEST-TITLE", State: "open", URL: "https://github.com/acme/repo/pull/7"}}
	pull.Subject.PullRequest = &struct {
		URL string `json:"url"`
	}{URL: "https://api.github.com/repos/acme/repo/pulls/7"}
	pull.Subject.Head.Ref, pull.Subject.Head.SHA = "change", strings.Repeat("a", 40)
	if err := fake.SeedContext(github.Ref{Owner: "acme", Repo: "repo", Number: 7}, pull); err != nil {
		t.Fatal(err)
	}
	return p, fake, func(id int, text string) {
		t.Helper()
		body := fmt.Sprintf(`{"action":"created","installation":{"id":101},"repository":{"name":"repo","owner":{"login":"acme"}},`+
			`"sender":{"login":"ana","type":"User"},"issue":{"number":7,"pull_request":{"url":"https://api.github.com/repos/acme/repo/pulls/7"}},`+
			`"comment":{"id":%d,"body":%q,"user":{"login":"ana"},"author_association":"MEMBER"}}`, id, text)
		mac := hmac.New(sha256.New, []byte("secret-gh"))
		mac.Write([]byte(body))
		r := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
		r.Header.Set(signature.HeaderGitHubSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r.Header.Set("X-GitHub-Event", "issue_comment")
		r.Header.Set("X-GitHub-Delivery", webhooktest.GitHubDeliveryID(fmt.Sprintf("load-skill-%d", id)))
		w := httptest.NewRecorder()
		p.IngressHandler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("the delivery answered %d", w.Code)
		}
	}
}

// A skill loaded on a pull request is followed with the agent's own tools,
// and stays with the pull request's session: the next comment's run is
// given it again.
func TestASkillLoadedOnAPullRequestStaysWithIt(t *testing.T) {
	c := &cast{
		says: map[string][][]sdktypes.Delta{"reviewer": {
			loadingSkill("load-gh", "repo-check"),
			agenttest.ToolCallResponse("own", "github_read_context", map[string]any{"address": "github://acme/repo/pull/7"}),
			say("Reviewed."), say("Looked again."),
		}},
		tools: map[string][]string{"reviewer": {"github_read_context"}}, continues: true,
	}
	p, fake, comment := skillOnPullRequest(t, c)
	comment(907, "@humagen Check this change.")
	finalComment(t, fake, 7, "Reviewed.")
	first, ok := runOf(p, tenant, "reviewer")
	if !ok {
		t.Fatal("the comment started no run of reviewer")
	}
	if sent := lastSent(t, c, "reviewer"); !strings.Contains(sent, "READ THE PULL REQUEST") || !strings.Contains(sent, "PULL-REQUEST-TITLE") {
		t.Fatalf("the reviewer did not load the skill and read with its own tool: %s", sent)
	}
	comment(908, "@humagen Look again.")
	finalComment(t, fake, 7, "Looked again.")
	for _, r := range p.Runs.List(tenant, 20) {
		if r.Agent != "reviewer" || r.ID == first.ID {
			continue
		}
		if got := carriedNames(t, r); !slices.Equal(got, []string{"repo-check"}) || r.Thread != first.Thread {
			t.Fatalf("the next comment's run went on with %v in %q, after %q", got, r.Thread, first.Thread)
		}
		return
	}
	t.Fatal("the second comment started no run of reviewer")
}
