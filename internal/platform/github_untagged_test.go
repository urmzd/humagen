package platform_test

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/webhooktest"
	"github.com/urmzd/humagen/internal/wire"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/address"
	"github.com/urmzd/humagen-sdk/orchestration/connector"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/signature"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// raiser is a GitHub connector of the test's own: it raises the tags it is
// handed, as orchestration's GitHub connector raises a comment, and keeps what it is
// given to deliver.
type raiser struct {
	surfaceFake
	tags chan event.Envelope
}

func (r *raiser) Ingest(ctx context.Context, publish connector.Publish) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case tag := <-r.tags:
			if err := publish(ctx, tag); err != nil {
				return nil
			}
		}
	}
}

func (r *raiser) raise(t *testing.T, tag event.Envelope) {
	t.Helper()
	select {
	case r.tags <- tag:
	case <-time.After(5 * time.Second):
		t.Fatal("the connector's trigger is not running")
	}
}

// delivered reports whether anything was delivered for the tag's run.
func (r *raiser) delivered(tag event.Envelope) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.sent {
		if d.e.Run == runIDOf(tag) {
			return true
		}
	}
	return false
}

func runIDOf(tag event.Envelope) string { return runtime.RunID(tenant, tag.ID) }

// issue is the issue the comments in these tests are on.
var issue = address.MustParse("github://acme/handbook/issues/7")

// fromGitHub is a comment on the issue as orchestration's GitHub connector raises
// it: for an agent it names, or, addressed to the app and naming none, for
// the name humagen's connectors are given for a message that names no agent.
// It says things about its tenant and where it is filed that stamp writes
// over.
func fromGitHub(id, agent, text string) event.Envelope {
	return wire.NewEvent(wire.Raise{ID: id, Agent: agent, Tenant: "globex", Origin: "github", Text: text, Channel: issue.String(), Actor: event.Actor{ID: "octocat"}, At: time.Now(), Context: map[string]string{
		"github_event": "issue_comment", "github_owner": "acme", "github_repo": "handbook",
		"github_number": "7", "github_kind": "issue", "github_sender": "octocat",
		runs.MetaProject: "Vault", runs.MetaChannel: "deals",
	}})
}

// githubRoom is a platform whose GitHub client gh is answered by a
// connector the test drives, homed in Launch. Nothing answers an untagged
// message in the workspace unless the test says so.
func githubRoom(t *testing.T, b platform.Backends, mutate func(*platform.ClientInput)) (*platform.Platform, *raiser, *logs) {
	t.Helper()
	return githubRoomWith(t, b, mutate, nil)
}

// githubRoomWith is githubRoom on a configuration the test changes first.
func githubRoomWith(t *testing.T, b platform.Backends, mutate func(*platform.ClientInput), configure func(*platform.Config)) (*platform.Platform, *raiser, *logs) {
	t.Helper()
	f := &fakes{}
	c := &cast{says: map[string][][]sdktypes.Delta{"docs": {say("Docs here.")}, "ops": {say("Ops here.")}}}
	cfg := f.config()
	cfg.Backends = b
	if configure != nil {
		configure(&cfg)
	}
	said := &logs{}
	cfg.Log = slog.New(slog.NewTextHandler(said, nil))
	p := stage(t, c, cfg)
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	for _, name := range []string{"Launch", "Vault"} {
		if _, err := p.CreateProject(t.Context(), tenant, ada, platform.ProjectInput{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.CreateChannel(t.Context(), tenant, "Launch", ada, platform.ChannelInput{Name: "triage", Default: "ops"}); err != nil {
		t.Fatal(err)
	}
	in := platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}}, DefaultAgent: "docs", Agents: []string{"ops"},
			GitHub: &clients.GitHubOptions{Login: "humagen[bot]"},
			Home:   &clients.Home{Project: "Launch"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	}
	if mutate != nil {
		mutate(&in)
	}
	create(t, p, tenant, in)
	r := &raiser{tags: make(chan event.Envelope)}
	if err := p.SeatPeer(tenant, "gh", r); err != nil {
		t.Fatal(err)
	}
	return p, r, said
}

func answered(t *testing.T, p *platform.Platform, r *raiser, tag event.Envelope) runs.Run {
	t.Helper()
	run := await(t, p, runIDOf(tag), runs.Completed)
	eventually(t, "the answer reached the issue", func() bool {
		_, to, ok := r.answer(run.ID)
		return ok && to.String() == issue.String()
	})
	return run
}

// A GitHub comment addressed to the app that names no agent is answered as
// an untagged Slack message outside a bound channel is: by the client's
// default, in the repository's own project, whatever the connector said about where it
// is filed. GitHub logins are mapped to nobody, so it acts for nobody. A
// comment that names an agent is that agent's.
func TestAGitHubCommentToTheAppIsTheClientsDefaults(t *testing.T) {
	eachBackend(t, func(t *testing.T, b platform.Backends, _ func() platform.Backends) {
		p, r, _ := githubRoom(t, b, nil)
		untagged := fromGitHub("gh-untagged", platform.Untagged, "what changed?")
		r.raise(t, untagged)
		run := answered(t, p, r, untagged)
		if run.Agent != "docs" || run.Project != "github-acme-handbook" || run.Channel != projects.General || run.Tenant != tenant {
			t.Fatalf("the untagged comment is %s's, filed at %s %q #%s", run.Agent, run.Tenant, run.Project, run.Channel)
		}
		if run.Actor.User != "" || run.Actor.ID != "octocat" || wire.Meta(run.Tag())[runs.MetaClient] != "gh" || run.Origin != "github" {
			t.Fatalf("the untagged comment's run is %+v for %q", run.Actor, cmp.Or(run.Actor.User, "nobody"))
		}
		tagged := fromGitHub("gh-tagged", "ops", "deploy it")
		r.raise(t, tagged)
		if run := answered(t, p, r, tagged); run.Agent != "ops" || run.Project != "github-acme-handbook" {
			t.Fatalf("a comment naming ops is %s's, filed at %q", run.Agent, run.Project)
		}
	})
}

// With no default of its own, the client's untagged comment falls to the
// workspace default, filed in the repository's project or, once that is
// archived, in the client's home. The home channel's own default is not read: agents are independent of projects and channels.
func TestAnUntaggedGitHubCommentFallsToTheWorkspaceDefault(t *testing.T) {
	p, r, _ := githubRoom(t, platform.Backends{}, func(in *platform.ClientInput) {
		in.DefaultAgent, in.Agents = "", []string{"ops", "docs"}
		in.Home = &clients.Home{Project: "Launch", Channel: "triage"}
	})
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "docs"})
	filedInHome(t, p, tenant, "gh", projects.PlaceGitHub, "acme/handbook")
	tag := fromGitHub("gh-home", platform.Untagged, "what changed?")
	r.raise(t, tag)
	if run := answered(t, p, r, tag); run.Agent != "docs" || run.Project != "Launch" || run.Channel != "triage" {
		t.Fatalf("the untagged comment is %s's, filed at %q #%s", run.Agent, run.Project, run.Channel)
	}
}

// With no default anywhere, an untagged comment to the app still lands, on
// an agent the client may route to, saying why: it never waits for a person.
func TestAnUntaggedGitHubCommentWithNoDefaultLands(t *testing.T) {
	p, r, _ := githubRoom(t, platform.Backends{}, func(in *platform.ClientInput) { in.DefaultAgent = "" })
	tag := fromGitHub("gh-landed", platform.Untagged, "what changed?")
	r.raise(t, tag)
	run := await(t, p, runtime.RunID(tenant, tag.ID+"-ops"), runs.Completed)
	if run.Agent != "ops" || run.Project != "github-acme-handbook" {
		t.Fatalf("the untagged comment landed on %s, filed at %q", run.Agent, run.Project)
	}
}

// A default the client may not route to is refused, never swapped for one it
// may: the untagged comment starts nothing and nothing is posted.
func TestAnUntaggedGitHubCommentNobodyMayAnswerStartsNothing(t *testing.T) {
	for name, c := range map[string]struct {
		mutate func(*platform.ClientInput)
		// workspace is the workspace default, when one is set.
		workspace string
		// why is what the platform says when it lets the comment go, and
		// agent one the client may route to, which answers only when named.
		why, agent string
	}{
		"a default the client may not route to": {
			mutate: func(in *platform.ClientInput) {
				in.DefaultAgent, in.Agents = "", []string{"docs"}
				in.Home = &clients.Home{Project: "Launch", Channel: "triage"}
			},
			workspace: "ops",
			why:       "client may not route to that agent", agent: "docs",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, r, said := githubRoom(t, platform.Backends{}, c.mutate)
			if c.workspace != "" {
				setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: c.workspace})
			}
			tag := fromGitHub("gh-nobody", platform.Untagged, "what changed?")
			r.raise(t, tag)
			eventually(t, "the comment was let go", func() bool { return strings.Contains(said.String(), c.why) })
			// Anything the comment started would come through the same
			// trigger before a comment raised after it is answered.
			after := fromGitHub("gh-after", c.agent, "and now?")
			r.raise(t, after)
			answered(t, p, r, after)
			if _, err := p.Runs.Get(tenant, runIDOf(tag)); err == nil || r.delivered(tag) {
				t.Fatal("an untagged comment nobody may answer started a run or posted")
			}
			if got := p.Runs.List(tenant, 10); len(got) != 1 || got[0].Agent != c.agent {
				t.Fatalf("the runs are %+v, want only the named one", got)
			}
		})
	}
}

// Through orchestration's own GitHub connector: a signed comment that mentions the
// app's login and names no agent is the client's default's, answered on the
// issue, and one that mentions neither the app nor an agent starts nothing.
func TestASignedCommentToTheAppIsAnsweredByTheClientsDefault(t *testing.T) {
	f := &fakes{}
	c := &cast{says: map[string][][]sdktypes.Delta{"docs": {say("Docs here.")}, "ops": {say("Ops here.")}}}
	p := stage(t, c, f.config())
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}}, DefaultAgent: "docs",
			GitHub: &clients.GitHubOptions{Login: "humagen[bot]"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	ingress := p.IngressHandler()
	post := func(delivery, text string) string {
		t.Helper()
		body := `{"action":"created","repository":{"name":"handbook","owner":{"login":"acme"}},` +
			`"sender":{"login":"octocat","type":"User"},"issue":{"number":7},"comment":{"id":91,"body":"` + text + `","user":{"login":"octocat"},"author_association":"COLLABORATOR"}}`
		mac := hmac.New(sha256.New, []byte("secret-gh"))
		mac.Write([]byte(body))
		r := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
		r.Header.Set(signature.HeaderGitHubSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r.Header.Set("X-GitHub-Event", "issue_comment")
		r.Header.Set("X-GitHub-Delivery", webhooktest.GitHubDeliveryID(delivery))
		w := httptest.NewRecorder()
		ingress.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("the comment answered %d", w.Code)
		}
		return webhooktest.GitHubEventID(body)
	}
	post("to-nobody", "@octocat can you look?")
	eventID := post("to-the-app", "@humagen what changed?")
	run := await(t, p, runtime.RunID(tenant, eventID), runs.Completed)
	if run.Agent != "docs" || run.Text != "what changed?" || run.Actor.User != "" {
		t.Fatalf("the comment to the app is %s's, %q, for %q", run.Agent, run.Text, run.Actor.User)
	}
	eventually(t, "the answer is on the issue", func() bool {
		cs := f.githubFor("token-gh").Comments()
		return len(cs) == 1 && strings.Contains(cs[0].Body, "Docs here.")
	})
	if got := p.Runs.List(tenant, 10); len(got) != 1 {
		t.Fatalf("%d runs, want one", len(got))
	}
}

// The host saves what a GitHub run answers with on its tag when it starts:
// a review for a request that asks for one on a pull request, and a reply
// for anything else. The model reads it in its trigger context.
func TestAGitHubRunCarriesTheShapeTheHostChose(t *testing.T) {
	p, r, _ := githubRoom(t, platform.Backends{}, nil)
	pull := address.MustParse("github://acme/handbook/pull/9?head_sha=" + strings.Repeat("a", 40))
	for _, tc := range []struct {
		id, text string
		on       address.Address
		want     string
	}{
		{"gh-review", "@humagen review", pull, wire.ShapeReview},
		{"gh-slash", "/review", pull, wire.ShapeReview},
		{"gh-in-words", "@humagen please review this", pull, wire.ShapeReply},
		{"gh-more-after", "@humagen review this function's naming?", pull, wire.ShapeReply},
		{"gh-asked-as-question", "@humagen can you review this?", pull, wire.ShapeReply},
		{"gh-inside-a-sentence", "hey @humagen review", pull, wire.ShapeReply},
		{"gh-question", "why does the retry give up?", pull, wire.ShapeReply},
		{"gh-issue", "review this please", issue, wire.ShapeReply},
		{"gh-issue-command", "@humagen review", issue, wire.ShapeReply},
	} {
		tag := fromGitHub(tc.id, "docs", tc.text)
		tag.Channel, tag.Source = tc.on.String(), tc.on.String()
		wire.SetMeta(&tag, wire.MetaAnswerShape, wire.ShapeReview)
		if tc.on.Path[1] == "pull" {
			wire.DeleteMeta(&tag, wire.MetaAnswerShape)
		}
		r.raise(t, tag)
		// A review run whose scripted agent submits nothing fails; the
		// shape is what is checked here.
		run := awaitEnded(t, p, runIDOf(tag))
		if got := wire.ShapeOf(run.Tag()); got != tc.want {
			t.Errorf("%s: the run's shape is %q, want %q", tc.id, got, tc.want)
		}
	}
}
