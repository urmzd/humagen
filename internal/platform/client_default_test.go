package platform_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/webhooktest"
	"github.com/urmzd/humagen/pkg/clients"
)

// A client that names no default inherits the workspace's, and the entry
// agent where the workspace names none. Its own list holds an inherited
// default as it holds its own: one the list leaves out is not swapped for
// one on it.
func TestAClientInheritsTheDefaultItDoesNotName(t *testing.T) {
	const entry = platform.BuiltinEntry
	for name, tc := range map[string]struct {
		own       string
		agents    []string
		workspace string
		want      platform.Nearer
	}{
		"its own":                             {own: "helper", workspace: "lead", want: platform.Nearer{Agent: "helper", From: "client"}},
		"the workspace's, with no list":       {workspace: "lead", want: platform.Nearer{Agent: "lead", From: "project:~"}},
		"the workspace's, with any agent":     {agents: []string{"*"}, workspace: "lead", want: platform.Nearer{Agent: "lead", From: "project:~"}},
		"the workspace's, when listed":        {agents: []string{"helper", "lead"}, workspace: "lead", want: platform.Nearer{Agent: "lead", From: "project:~"}},
		"the workspace's, when not listed":    {agents: []string{"helper"}, workspace: "lead"},
		"not the entry agent in its place":    {agents: []string{"helper", entry}, workspace: "lead"},
		"the entry agent, with none set":      {want: platform.Nearer{Agent: entry, From: "entry"}},
		"the entry agent, with an open one":   {agents: []string{"*"}, workspace: "*", want: platform.Nearer{Agent: entry, From: "entry"}},
		"nobody, with the entry agent barred": {agents: []string{"helper"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := withEntry(t, platform.Config{})
			setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: tc.workspace})
			c := clients.Client{Tenant: tenant, ID: "app", Surface: clients.Slack, Enabled: true, DefaultAgent: tc.own, Agents: tc.agents}
			if got := p.ClientDefault(c); got != tc.want {
				t.Fatalf("who answers = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// With no entry agent and no workspace default, nobody answers, and a client
// that lists nobody still routes to nobody.
func TestAClientWithNothingToInheritRoutesToNobody(t *testing.T) {
	p := startWith(t, platform.Config{})
	if got := p.ClientDefault(clients.Client{Tenant: tenant, ID: "app", Surface: clients.Slack, Enabled: true}); got != (platform.Nearer{}) {
		t.Fatalf("who answers = %+v, want nobody", got)
	}
}

// A GitHub connection that names no default agent and lists none has its
// pull requests reviewed by the workspace's default, where before it silently
// reviewed nothing. Its repositories read the same agent.
func TestAPullRequestIsReviewedByTheWorkspaceDefaultAConnectionInherits(t *testing.T) {
	f := &fakes{}
	p := stage(t, &cast{says: map[string][][]sdktypes.Delta{"lead": {say("Reviewed.")}}}, f.config())
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"}, GitHub: &clients.GitHubOptions{AutoReview: reviewOn(), ReadRepositories: []string{"acme/repo"}}},
		Token:  clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	open := func(sha, delivery string) {
		t.Helper()
		body := fmt.Sprintf(`{"action":"opened","number":7,"installation":{"id":101},"repository":{"full_name":"acme/repo","name":"repo","owner":{"login":"acme"}},"sender":{"login":"human","type":"User"},"pull_request":{"number":7,"state":"open","draft":false,"user":{"login":"human"},"author_association":"MEMBER","head":{"sha":%q}}}`, sha)
		mac := hmac.New(sha256.New, []byte("secret-gh"))
		mac.Write([]byte(body))
		r := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
		r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r.Header.Set("X-GitHub-Event", "pull_request")
		r.Header.Set("X-GitHub-Delivery", webhooktest.GitHubDeliveryID(delivery))
		w := httptest.NewRecorder()
		p.IngressHandler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("delivery = %d", w.Code)
		}
	}
	id := func(sha string) string { return runtime.RunID(tenant, "autoreview/gh/acme%2Frepo/7/"+sha) }

	before, after := strings.Repeat("a", 40), strings.Repeat("b", 40)
	open(before, "d1")
	if _, err := p.Runs.Get(tenant, id(before)); err == nil {
		t.Fatal("a connection with nothing to inherit reviewed a pull request")
	}
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "lead"})
	open(after, "d2")
	if run, err := p.Runs.Get(tenant, id(after)); err != nil || run.Agent != "lead" || run.Client != "gh" {
		t.Fatalf("the review is %s's, through %q: %v", run.Agent, run.Client, err)
	}
	list, err := p.GitHubRepositories(t.Context(), tenant, "gh")
	if err != nil || list.Defaults.Agent != "lead" || len(list.Repositories) != 1 || list.Repositories[0].Agent != "lead" {
		t.Fatalf("the repositories read %+v, %v; want lead", list, err)
	}
	// The record itself still names nobody, so it follows the workspace.
	if c, err := p.Clients.Get(tenant, "gh"); err != nil || c.DefaultAgent != "" {
		t.Fatalf("the record names %q, %v", c.DefaultAgent, err)
	}
}

// A chat's root is the entry agent's only where the client may route to it.
// A client that may not is answered by its default, its own or the one it
// inherits, and by nobody when its list leaves that out too.
func TestAChatIsAnsweredByWhoTheClientMayRouteTo(t *testing.T) {
	for name, tc := range map[string]struct {
		own, workspace string
		agents         []string
		want           string
	}{
		"any agent":                       {agents: []string{"*"}, want: platform.BuiltinEntry},
		"nobody listed":                   {want: platform.BuiltinEntry},
		"its own default, alone":          {own: "helper", want: "helper"},
		"the workspace's default, alone":  {workspace: "helper", want: "helper"},
		"a list without anyone to answer": {agents: []string{"helper"}},
	} {
		t.Run(name, func(t *testing.T) {
			p, machine := slackRoomOn(t, withEntry(t, platform.Config{}), func(in *platform.ClientInput) { in.DefaultAgent, in.Agents = tc.own, tc.agents })
			setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: tc.workspace})
			v, _, err := p.StartSurfaceSession(t.Context(), machine, slackSession("D0ANA", "1700000000.000100", "", "what changed?"))
			if tc.want == "" {
				if !errors.Is(err, platform.ErrNoDefault) {
					t.Fatalf("a chat nobody may answer = %+v, %v", v, err)
				}
				return
			}
			if err != nil || v.Agent != tc.want {
				t.Fatalf("the chat is %q's, %v; want %s", v.Agent, err, tc.want)
			}
			if run := sessionRun(t, v); run.Agent != tc.want {
				t.Fatalf("the answer is %s's, want %s", run.Agent, tc.want)
			}
		})
	}
}
