package platform

import (
	"bytes"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/saige/orchestration/event"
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
	p, _ := linkFixture(t, func(cfg *Config) {
		cfg.Log = slog.New(slog.NewTextHandler(logs, nil))
		cfg.Policy = linkPolicy
	})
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

// linkPolicy lets ana start runs, by subject, as a GitHub comment carries no
// sign-in. Nobody else holds anything.
var linkPolicy = func() *auth.Policy {
	pol, err := auth.ParsePolicy("test", "role operator { allow read on *\n allow write on runs }\ngrant operator to subject \"ana\"\n")
	if err != nil {
		panic(err)
	}
	return pol
}()

// A link never widens trust past the linked person's own role: a linked
// GitHub user whose person may not start runs acts for nobody, may not ask
// by the link, and is not a trusted asker for a review, whatever the map
// says; and a link that fails is never read past to the map.
func TestALinkGrantsNothingPastThePersonsRole(t *testing.T) {
	p, _, _ := linkedFixture(t)
	// bob linked GitHub user 77 and holds no role.
	link := func(id, subject string) {
		t.Helper()
		if _, err := p.Accounts.Link("t", accounts.Account{Surface: accounts.GitHub, ID: id, Login: subject, Subject: subject}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.People.Ensure("t", subject, people.GitHub, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	link("77", "bob")
	gh := clients.Client{ID: "github", Tenant: "t", Surface: clients.GitHub, Enabled: true, GitHub: &clients.GitHubOptions{People: map[string]string{"bob": "ana", "octocat": "ana"}}}
	if got := p.surfacePerson(gh, githubTag("bob", 77)); got != "" {
		t.Fatalf("a linked person with no role acts for %q", got)
	}
	if p.mappedAsker(gh, "bob", 77) {
		t.Fatal("a linked person with no role is a trusted asker, by the map their login is in")
	}
	if !p.mappedAsker(gh, "octocat", 42) {
		t.Fatal("ana, linked and an operator, is not a trusted asker")
	}
	resolve := func(_ string, id int64) (string, bool) { return p.githubLinkFound("t", id) }
	body := func(login string, id int) []byte {
		return []byte(`{"action":"created","comment":{"user":{"login":"` + login + `","id":` + strconv.Itoa(id) + `},"author_association":"MEMBER"}}`)
	}
	if _, ok, _ := gh.GitHubAskerResolved("issue_comment", body("bob", 77), resolve); ok {
		t.Fatal("a member whose link acts for nobody may ask")
	}
	if _, ok, why := gh.GitHubAskerResolved("issue_comment", body("octocat", 42), resolve); !ok {
		t.Fatalf("ana may not ask: %s", why)
	}
	if _, ok, _ := gh.GitHubAskerResolved("issue_comment", body("hubot", 5), resolve); !ok {
		t.Fatal("a member nobody linked may not ask")
	}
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

// The console's address goes only to a sender of the client's own team: a
// Slack Connect user from another team cannot link here, and is told what
// anyone else is.
func TestTheLinkNoteNamesTheConsoleOnlyToTheClientsTeam(t *testing.T) {
	p, sl, _ := linkedFixture(t)
	p.cfg.PublicURL = "https://humagen.test"
	if got := p.slackNotConnected(sl, "T0TEAM"); !strings.Contains(got, "https://humagen.test/settings/connections") {
		t.Fatalf("the client's own team is told %q", got)
	}
	if got := p.slackNotConnected(sl, "T0OTHER"); got != "" {
		t.Fatalf("another team is told %q", got)
	}
	if got, tell := p.slackNotLinked(sl, "T0OTHER", "U0X", "C01", ""); tell || got != "" {
		t.Fatalf("another team's sender is noted %q", got)
	}
}

// A note is remembered for linkPromptKeep and then swept, so the record of
// who was told stays bounded; the user may be told again after it.
func TestLinkNotesExpireAndAreSwept(t *testing.T) {
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	p, _ := linkFixture(t, func(cfg *Config) { cfg.Now = clock })
	for i := range 3 {
		if !p.claimPrompt("t", promptKey("slack", "c", strconv.Itoa(i))) {
			t.Fatalf("note %d was not claimed", i)
		}
	}
	if p.claimPrompt("t", promptKey("slack", "c", "0")) {
		t.Fatal("a note was sent twice in one conversation")
	}
	mu.Lock()
	now = now.Add(linkPromptKeep + time.Hour)
	mu.Unlock()
	if !p.claimPrompt("t", promptKey("slack", "c", "new")) {
		t.Fatal("a new note was not claimed")
	}
	left, _, err := p.linkPrompts.List("t", state.Query{Limit: 10})
	if err != nil || len(left) != 1 {
		t.Fatalf("after the sweep %d notes are kept, want the new one: %v", len(left), err)
	}
	if !p.claimPrompt("t", promptKey("slack", "c", "0")) {
		t.Fatal("an expired note is not sent again")
	}
}

// Connected accounts warns, on the GitHub row, a person whose subject alone
// the policy does not let start runs: on GitHub a link acts only within
// that role, so linking would stop them asking until an admin grants it.
// The warning holds before and after linking, and is not on other rows.
func TestTheGitHubRowWarnsWhenTheSubjectMayNotStartRuns(t *testing.T) {
	p, _, _ := linkedFixture(t)
	needs := func(who string) map[string]bool {
		t.Helper()
		all, err := p.ConnectionPresets(person("t", who))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, c := range all {
			if c.AskingNeedsGrant {
				out[c.ID] = true
			}
		}
		return out
	}
	if got := needs("ana"); len(got) != 0 {
		t.Fatalf("ana, an operator by subject, is warned on %v", got)
	}
	if got := needs("bob"); !got[GitHubAccount] || len(got) != 1 {
		t.Fatalf("bob, with no role by subject, is warned on %v, want the GitHub row alone", got)
	}
	if _, err := p.Accounts.Link("t", accounts.Account{Surface: accounts.GitHub, ID: "77", Login: "bob", Subject: "bob"}); err != nil {
		t.Fatal(err)
	}
	if got := needs("bob"); !got[GitHubAccount] {
		t.Fatal("bob is not warned once linked")
	}
}
