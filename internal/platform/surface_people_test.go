package platform

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/saige/flow/event"
)

// lockedBuffer is a log both a test and the platform's goroutines write.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// linkedFixture is linkFixture whose log is kept, with ana's GitHub (user
// 42) and Slack (U0ANA in T0TEAM) accounts linked through the consent, and
// an enabled Slack client of T0TEAM that maps nobody.
func linkedFixture(t *testing.T) (*Platform, clients.Client, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	p, _ := linkFixture(t, func(cfg *Config) { cfg.Log = slog.New(slog.NewTextHandler(logs, nil)) })
	sl, err := p.Clients.Create("t", clients.Client{ID: "slack", Name: "Slack", Surface: clients.Slack, Enabled: true, Identity: clients.Identity{Team: "T0TEAM"}, Slack: &clients.SlackOptions{Machine: "m"}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ana := person("t", "ana")
	for _, name := range []string{GitHubAccount, SlackAccount} {
		if err := p.CompleteAccount(t.Context(), ana, name, beginLink(t, p, ana, name), "code", browser(ana)); err != nil {
			t.Fatal(err)
		}
	}
	return p, sl, logs
}

// A linked GitHub user acts for the person who linked them with no people
// map at all, by user id: a renamed login is still them, and a login that
// names them with another id is not.
func TestALinkedGitHubUserActsForItsPersonWithNoMap(t *testing.T) {
	p, _, _ := linkedFixture(t)
	gh := clients.Client{ID: "github", Tenant: "t", Surface: clients.GitHub, Enabled: true, GitHub: &clients.GitHubOptions{}}
	for name, c := range map[string]struct {
		login string
		id    int64
		want  string
	}{
		"the linked user":                  {"octocat", 42, "ana"},
		"the linked user, renamed":         {"octocat-renamed", 42, "ana"},
		"the linked login with another id": {"octocat", 43, ""},
		"a user nobody linked":             {"hubot", 7, ""},
		"a tag that does not say the id":   {"octocat", 0, ""},
	} {
		if got := p.surfacePerson(gh, githubTag(c.login, c.id)); got != c.want {
			t.Errorf("%s acts for %q, want %q", name, got, c.want)
		}
	}
	// A bot and a disabled client act for nobody, linked or not.
	bot := wire.NewEvent(wire.Raise{Actor: event.Actor{ID: "octocat", Bot: true}})
	wire.SetMeta(&bot, metaGitHubSender, "octocat")
	wire.SetMeta(&bot, wire.MetaGitHubSenderID, "42")
	if got := p.surfacePerson(gh, bot); got != "" {
		t.Errorf("a bot acts for %q", got)
	}
	off := gh
	off.Enabled = false
	if got := p.surfacePerson(off, githubTag("octocat", 42)); got != "" {
		t.Errorf("a disabled client acts for %q", got)
	}
}

// When a link and the client's map name different people, the link wins
// and the disagreement is logged. A user only the map names keeps the map's
// person.
func TestALinkAndAMapThatDisagreeActForTheLinkAndAreLogged(t *testing.T) {
	p, sl, logs := linkedFixture(t)
	gh := clients.Client{ID: "github", Tenant: "t", Surface: clients.GitHub, Enabled: true, GitHub: &clients.GitHubOptions{People: map[string]string{"octocat": "mona", "hubot": "hu"}}}
	if got := p.surfacePerson(gh, githubTag("octocat", 42)); got != "ana" {
		t.Fatalf("a linked GitHub user the map names otherwise acts for %q, want ana", got)
	}
	if !strings.Contains(logs.String(), "the link wins") {
		t.Fatalf("the GitHub disagreement was not logged:\n%s", logs)
	}
	if got := p.surfacePerson(gh, githubTag("hubot", 7)); got != "hu" {
		t.Fatalf("a user only the map names acts for %q, want hu", got)
	}
	// On Slack, the team's client maps U0ANA to someone else.
	sl.Slack.People = map[string]string{"U0ANA": "mona"}
	sl, err := p.Clients.Update("t", sl, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before := strings.Count(logs.String(), "Slack user's linked account and a client's people map")
	if got := p.slackPerson(sl, "U0ANA"); got != "ana" {
		t.Fatalf("a linked Slack user a map names otherwise acts for %q, want ana", got)
	}
	if strings.Count(logs.String(), "Slack user's linked account and a client's people map") == before {
		t.Fatalf("the Slack disagreement was not logged:\n%s", logs)
	}
}

// A link is checked when it is read: a link whose person is not in the
// workspace acts for nobody, and the map is not read in its place; a link
// made in another workspace acts for nobody here.
func TestALinkForARemovedPersonOrAnotherWorkspaceActsForNobody(t *testing.T) {
	p, sl, _ := linkedFixture(t)
	// A link whose person the directory does not hold: removed, as far as
	// the workspace knows.
	if _, err := p.Accounts.Link("t", accounts.Account{Surface: accounts.GitHub, ID: "77", Login: "gone", Subject: "gone"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Accounts.Link("t", accounts.Account{Surface: accounts.Slack, ID: "U0GONE", Team: "T0TEAM", Login: "Gone", Subject: "gone"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.People.Get("t", "gone"); err == nil {
		t.Fatal("the fixture's removed person is in the directory")
	}
	gh := clients.Client{ID: "github", Tenant: "t", Surface: clients.GitHub, Enabled: true, GitHub: &clients.GitHubOptions{People: map[string]string{"gone": "from-map"}}}
	if got := p.surfacePerson(gh, githubTag("gone", 77)); got != "" {
		t.Fatalf("a link for a removed person acts for %q", got)
	}
	if got := p.slackPerson(sl, "U0GONE"); got != "" || p.slackSender(sl, "T0TEAM", "U0GONE") {
		t.Fatalf("a Slack link for a removed person acts for %q", got)
	}
	if _, ok := p.actsFor(sl, "m", "U0GONE"); ok {
		t.Fatal("the Slack app acts for a removed person")
	}
	// ana's links are workspace t's; workspace t2 has none.
	other := clients.Client{ID: "github", Tenant: "t2", Surface: clients.GitHub, Enabled: true, GitHub: &clients.GitHubOptions{}}
	if got := p.surfacePerson(other, githubTag("octocat", 42)); got != "" {
		t.Fatalf("another workspace's GitHub client acts for %q", got)
	}
	sl2, err := p.Clients.Create("t2", clients.Client{ID: "slack", Name: "Slack", Surface: clients.Slack, Enabled: true, Identity: clients.Identity{Team: "T0TEAM"}, Slack: &clients.SlackOptions{Machine: "m"}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := p.slackPerson(sl2, "U0ANA"); got != "" {
		t.Fatalf("another workspace's Slack client acts for %q", got)
	}
}

// A Slack link acts in its team, through an enabled client of that team:
// the connector, the sender gate and the Slack app all read it, a client of
// another team does not, and a team whose client is turned off acts for
// nobody until it is turned on again.
func TestASlackLinkActsInItsTeamWhileItsClientIsEnabled(t *testing.T) {
	p, sl, _ := linkedFixture(t)
	if got := p.slackPerson(sl, "U0ANA"); got != "ana" {
		t.Fatalf("the linked Slack user acts for %q", got)
	}
	if !p.slackSender(sl, "T0TEAM", "U0ANA") || p.slackSender(sl, "T0OTHER", "U0ANA") {
		t.Fatal("the sender gate does not read the link in its team alone")
	}
	if who, ok := p.actsFor(sl, "m", "U0ANA"); !ok || who != "ana" {
		t.Fatalf("the Slack app acts for %q %v", who, ok)
	}
	if _, ok := p.actsFor(sl, "another-machine", "U0ANA"); ok {
		t.Fatal("another credential acts for the linked user")
	}
	elsewhere, err := p.Clients.Create("t", clients.Client{ID: "slack-other", Name: "Other", Surface: clients.Slack, Enabled: true, Identity: clients.Identity{Team: "T0OTHER"}, Slack: &clients.SlackOptions{Machine: "m3"}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := p.slackPerson(elsewhere, "U0ANA"); got != "" {
		t.Fatalf("a client of another team acts for %q", got)
	}
	sl.Enabled = false
	off, err := p.Clients.Update("t", sl, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := p.slackPerson(off, "U0ANA"); got != "" {
		t.Fatalf("with its team's only client turned off, the link acts for %q", got)
	}
	if _, ok := p.actsFor(off, "m", "U0ANA"); ok {
		t.Fatal("a turned-off client's app acts for the linked user")
	}
}

// Linking records the person in the workspace's directory, seen on that
// surface, so the directory lists the people who linked.
func TestLinkingRecordsThePersonInTheDirectory(t *testing.T) {
	p, _, _ := linkedFixture(t)
	got, err := p.People.Get("t", "ana")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Sources, people.GitHub) || !slices.Contains(got.Sources, people.Slack) {
		t.Fatalf("ana is recorded from %v, want github and slack", got.Sources)
	}
	listed, _, err := p.People.List("t", people.Query{})
	if err != nil || !slices.ContainsFunc(listed, func(who people.Person) bool { return who.Subject == "ana" }) {
		t.Fatalf("the directory lists %+v, %v", listed, err)
	}
}

// A Slack team someone linked in is not a team that maps nobody, so its
// client is not listed at start.
func TestASlackTeamSomeoneLinkedInIsNotListedAsMappingNobody(t *testing.T) {
	p, sl, _ := linkedFixture(t)
	if !p.slackTeamMapsSomeone(sl) {
		t.Fatal("a team someone linked in reads as mapping nobody")
	}
	other := clients.Client{Tenant: "t", Surface: clients.Slack, Enabled: true, Identity: clients.Identity{Team: "T0EMPTY"}}
	if p.slackTeamMapsSomeone(other) {
		t.Fatal("a team nobody linked or mapped in reads as mapping someone")
	}
}
