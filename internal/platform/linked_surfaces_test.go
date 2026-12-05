package platform_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/signature"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/connectionauth"
	"github.com/urmzd/humagen/pkg/integrations/slack"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/runs"
)

// link records that subject linked a surface user in the workspace, and
// that the directory holds them, as a link made through the console does.
func link(t *testing.T, p *platform.Platform, a accounts.Account) {
	t.Helper()
	if _, err := p.Accounts.Link(tenant, a); err != nil {
		t.Fatal(err)
	}
	source := people.GitHub
	if a.Surface == accounts.Slack {
		source = people.Slack
	}
	if _, err := p.People.Ensure(tenant, a.Subject, source, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// withSender is a mention as the GitHub connector raises it from a signed
// event: the sender's login and user id beside the actor.
func withSender(tag event.Envelope, login string, id int64) event.Envelope {
	wire.SetMeta(&tag, "github_sender", login)
	wire.SetMeta(&tag, wire.MetaGitHubSenderID, strconv.FormatInt(id, 10))
	return tag
}

// A GitHub session's people come from links with no people map: the person
// who linked the asker's user id is added and reads the session, and an
// asker nobody linked adds nobody.
func TestAGitHubSessionsPeopleComeFromLinks(t *testing.T) {
	p, r, _ := githubRoomWith(t, platform.Backends{}, nil, func(cfg *platform.Config) { cfg.Policy = operators(t, "ana") })
	link(t, p, accounts.Account{Surface: accounts.GitHub, ID: "42", Login: "octocat", Subject: "ana"})
	pull := "github://acme/handbook/pull/31"

	stranger := withSender(mentionAt("gh-link-stranger", "docs", pull, "hubber"), "hubber", 99)
	r.raise(t, stranger)
	_, th := filedRun(t, p, r, stranger)
	if th.CreatedBy != "" || len(th.Participants) > 0 && th.Participants[0].Kind == "person" {
		t.Fatalf("an asker nobody linked made the session %q's with %+v", th.CreatedBy, th.Participants)
	}

	// bob linked an account and may not start runs: his link acts for
	// nobody, and no run starts for nobody in its place.
	link(t, p, accounts.Account{Surface: accounts.GitHub, ID: "77", Login: "bob", Subject: "bob"})
	refused := withSender(mentionAt("gh-link-bob", "docs", pull, "bob"), "bob", 77)
	r.raise(t, refused)

	// The linked user asks under a login they renamed to since linking.
	asked := withSender(mentionAt("gh-link-ana", "docs", pull, "octocat-renamed"), "octocat-renamed", 42)
	r.raise(t, asked)
	run, th := filedRun(t, p, r, asked)
	if got, err := p.Runs.Get(tenant, runIDOf(refused)); err == nil {
		t.Fatalf("a link that acts for nobody started a run for %q", got.Actor.User)
	}
	if run.Actor.User != "ana" {
		t.Fatalf("the linked asker's run acts for %q, want ana", run.Actor.User)
	}
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	vic := auth.Principal{Subject: "vic", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	if !p.SeesSession(ana, th.ID) || p.SeesSession(vic, th.ID) {
		t.Fatalf("the session is read by ana %v and vic %v, want ana alone", p.SeesSession(ana, th.ID), p.SeesSession(vic, th.ID))
	}
}

// linkingConfigured is account linking for both surfaces, as a server with
// the apps' OAuth clients has it.
func linkingConfigured(cfg *platform.Config) {
	var providers []connectionauth.Provider
	for _, name := range []string{platform.GitHubAccount, platform.SlackAccount} {
		p := platform.NativeConnectionProvider(name)
		p.ClientID, p.ClientSecret = "app-client", "app-secret"
		providers = append(providers, p)
	}
	cfg.ConnectionAuth = &connectionauth.Config{Key: []byte(strings.Repeat("k", 32)), RedirectURL: "https://humagen.test/connections/callback", Providers: providers}
	cfg.PublicURL = "https://humagen.test"
}

// githubComment signs an issue comment by login (user id id) and serves it.
func githubComment(t *testing.T, p *platform.Platform, delivery, login string, id int64) {
	t.Helper()
	body := `{"action":"created","installation":{"id":101},"repository":{"full_name":"acme/repo","name":"repo","owner":{"login":"acme"}},` +
		`"sender":{"login":"` + login + `","id":` + strconv.FormatInt(id, 10) + `,"type":"User"},"issue":{"number":7,"title":"Fix the build"},` +
		`"comment":{"id":91,"body":"@humagen review this","user":{"login":"` + login + `","id":` + strconv.FormatInt(id, 10) + `},"author_association":"MEMBER"}}`
	mac := hmac.New(sha256.New, []byte("secret-gh"))
	mac.Write([]byte(body))
	req := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
	req.Header.Set(signature.HeaderGitHubSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-GitHub-Event", "issue_comment")
	req.Header.Set("X-GitHub-Delivery", delivery)
	w := httptest.NewRecorder()
	p.IngressHandler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("the comment answered %d", w.Code)
	}
}

// Someone who asks on GitHub without a linked account is told how to link,
// once in the conversation, in a reply that names no address; the note
// depends on the link alone, so someone the map names is told the same,
// and someone linked is told nothing.
func TestAnUnlinkedGitHubAskerIsToldHowToLinkOnce(t *testing.T) {
	f := &fakes{}
	cfg := f.config()
	cfg.Policy = operators(t, "ana", "mona")
	linkingConfigured(&cfg)
	var says [][]saigetypes.Delta
	for range 4 {
		says = append(says, say("Looked."))
	}
	p := stage(t, &cast{says: map[string][][]saigetypes.Delta{"reviewer": says}}, cfg)
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"}, DefaultAgent: "reviewer", GitHub: &clients.GitHubOptions{Login: "humagen[bot]", People: map[string]string{"mapped": "mona"}}},
		Token:  clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	link(t, p, accounts.Account{Surface: accounts.GitHub, ID: "42", Login: "octocat", Subject: "ana"})
	notes := func() []string {
		p.WaitLinkNotes()
		var out []string
		for _, c := range f.githubFor("token-gh").Comments() {
			if strings.Contains(c.Body, "Connected accounts") {
				out = append(out, c.Body)
			}
		}
		return out
	}

	githubComment(t, p, "d-unlinked-1", "hubber", 99)
	await(t, p, runtime.RunID(tenant, "d-unlinked-1"), runs.Completed)
	githubComment(t, p, "d-unlinked-2", "hubber", 99)
	await(t, p, runtime.RunID(tenant, "d-unlinked-2"), runs.Completed)
	got := notes()
	if len(got) != 1 || !strings.HasPrefix(got[0], "@hubber ") || strings.Contains(got[0], "http") || strings.Contains(got[0], "humagen.test") {
		t.Fatalf("the unlinked asker's notes = %q, want one with no address", got)
	}

	githubComment(t, p, "d-mapped", "mapped", 55)
	if run := await(t, p, runtime.RunID(tenant, "d-mapped"), runs.Completed); run.Actor.User != "mona" {
		t.Fatalf("the mapped asker's run acts for %q", run.Actor.User)
	}
	got = notes()
	if len(got) != 2 || strings.Replace(got[1], "@mapped ", "@hubber ", 1) != got[0] {
		t.Fatalf("the mapped asker's note = %q, want the same note as anyone unlinked", got)
	}

	githubComment(t, p, "d-linked", "octocat", 42)
	if run := await(t, p, runtime.RunID(tenant, "d-linked"), runs.Completed); run.Actor.User != "ana" {
		t.Fatalf("the linked asker's run acts for %q", run.Actor.User)
	}
	if got = notes(); len(got) != 2 {
		t.Fatalf("a linked asker was told how to link: %q", got)
	}
}

// ephemeralSlack is a fake Slack that keeps the messages only one person
// sees.
type ephemeralSlack struct {
	*slack.Fake
	mu   sync.Mutex
	sent []slack.Ephemeral
}

func (e *ephemeralSlack) PostEphemeral(_ context.Context, m slack.Ephemeral) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sent = append(e.sent, m)
	return nil
}

func (e *ephemeralSlack) notes() []slack.Ephemeral {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]slack.Ephemeral(nil), e.sent...)
}

// Someone who writes to the Slack app without a linked account is told how
// to link, with the console's address, in a message only they see: once in
// each conversation, never someone from another team, and never once they
// linked, when their message starts a run for them.
func TestAnUnlinkedSlackSenderIsToldHowToLinkOncePerConversation(t *testing.T) {
	f := &fakes{}
	fake := &ephemeralSlack{Fake: slack.NewFake()}
	cfg := f.config()
	cfg.SlackAPI = func(string) slack.API { return fake }
	cfg.Policy = operators(t, "ana")
	linkingConfigured(&cfg)
	p := stage(t, &cast{says: map[string][][]saigetypes.Delta{"docs": {say("Docs here.")}}}, cfg)
	create(t, p, tenant, mapsNobody(slackClient("docs-app", "A0DOCS", team, "docs")))
	ingress := p.IngressHandler()
	post := func(id, inner string) {
		t.Helper()
		body := `{"type":"event_callback","api_app_id":"A0DOCS","team_id":"` + team + `","event_id":"` + id + `","event":` + inner + `}`
		if w := slackAt(ingress, "secret-docs-app", "/connectors/slack", body); w.Code != http.StatusOK {
			t.Fatalf("answered %d %q", w.Code, w.Body.String())
		}
	}
	post("Ev1", `{"type":"app_mention","user":"U0ANA","text":"<@U08BOTID> go","ts":"1700000000.000100","channel":"C01"}`)
	post("Ev2", `{"type":"app_mention","user":"U0ANA","text":"<@U08BOTID> again","ts":"1700000000.000200","channel":"C01"}`)
	post("Ev3", `{"type":"message","channel_type":"im","user":"U0ANA","text":"hello","ts":"1700000000.000300","channel":"D01"}`)
	post("Ev4", `{"type":"app_mention","user":"U0ANA","user_team":"T09OTHER","text":"<@U08BOTID> go","ts":"1700000000.000400","channel":"C02"}`)
	eventually(t, "two notes are sent", func() bool { return len(fake.notes()) >= 2 })
	time.Sleep(50 * time.Millisecond)
	got := fake.notes()
	if len(got) != 2 || got[0].Channel == got[1].Channel {
		t.Fatalf("the notes = %+v, want one in C01 and one in D01", got)
	}
	for _, n := range got {
		if n.User != "U0ANA" || !strings.Contains(n.Text, "https://humagen.test/settings/connections") {
			t.Fatalf("a note is %+v, want one to U0ANA with the console's address", n)
		}
	}
	if all := p.Runs.List(tenant, 50); len(all) != 0 {
		t.Fatalf("%d runs started for someone nobody linked", len(all))
	}

	link(t, p, accounts.Account{Surface: accounts.Slack, ID: "U0ANA", Team: team, Login: "Ana", Subject: "ana"})
	post("Ev5", `{"type":"app_mention","user":"U0ANA","text":"<@U08BOTID> now","ts":"1700000000.000500","channel":"C03"}`)
	if run := await(t, p, runtime.RunID(tenant, "Ev5"), runs.Completed); run.Actor.User != "ana" {
		t.Fatalf("the linked sender's run acts for %q", run.Actor.User)
	}
	if n := len(fake.notes()); n != 2 {
		t.Fatalf("a linked sender was told how to link: %d notes", n)
	}
}
