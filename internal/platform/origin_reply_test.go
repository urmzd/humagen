package platform

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/threads"
)

type originPeer struct {
	*fakeSurfaces
	posts []string
	wrong bool
}

func (f *originPeer) RoundTrip(r *http.Request) (*http.Response, error) {
	result := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}, Request: r}, nil
	}
	switch r.URL.Host + r.URL.Path {
	case "slack.com/api/oauth.v2.access":
		user := "U0ANA"
		if f.wrong {
			user = "U0BOB"
		}
		return result(200, `{"ok":true,"team":{"id":"T0TEAM"},"access_token":"bot","authed_user":{"id":"`+user+`","access_token":"human","scope":"chat:write","token_type":"user"}}`)
	case "api.github.com/user":
		if f.wrong {
			return result(200, `{"id":777,"login":"someone"}`)
		}
	case "slack.com/api/chat.postMessage", "api.github.com/repos/acme/widgets/issues/42/comments":
		body, _ := io.ReadAll(r.Body)
		f.posts = append(f.posts, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(body))
		if r.URL.Host == "slack.com" {
			return result(200, `{"ok":true,"channel":"C0123","ts":"1700000001.000100"}`)
		}
		return result(201, `{"id":123}`)
	}
	return f.fakeSurfaces.RoundTrip(r)
}

func TestOriginReply(t *testing.T) {
	for _, name := range []string{GitHubAccount, SlackAccount} {
		t.Run(name, func(t *testing.T) {
			peer := &originPeer{}
			now := time.Now()
			p, f := linkFixture(t, func(cfg *Config) {
				cfg.ConnectionAuth.HTTP.Transport = peer
				cfg.ConnectionAuth.Now = func() time.Time { return now }
			})
			peer.fakeSurfaces = f
			who := person("acme", "ana")
			at := time.Now()
			c := clients.Client{ID: "app", Name: "App", Surface: clients.GitHub, Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"}, Enabled: true, Agents: []string{"lead"}, GitHub: &clients.GitHubOptions{ActionRepositories: []string{"acme/widgets"}}}
			sf := threads.Surface{Client: c.ID, Channel: "acme/widgets", TS: "pull/42"}
			a := accounts.Account{Surface: accounts.GitHub, Subject: "ana", ID: "42", Login: "octocat", At: at}
			parent := "github://acme/widgets/pull/42"
			want := "POST https://api.github.com/repos/acme/widgets/issues/42/comments Bearer gh-user-token "
			if name == SlackAccount {
				c.Surface = clients.Slack
				c.Identity = clients.Identity{AppID: "A01", Team: "T0TEAM"}
				c.GitHub = nil
				c.Slack = &clients.SlackOptions{ActionChannels: []string{"C0123"}}
				a.Surface = accounts.Slack
				a.ID = "U0ANA"
				a.Team = "T0TEAM"
				sf.Channel = "C0123"
				sf.TS = rootTS
				parent = "slack://T0TEAM/C0123/" + rootTS
				want = "POST https://slack.com/api/chat.postMessage Bearer human "
			}
			if _, err := p.Clients.Create(who.Tenant, c, clients.DefaultCaps(), at); err != nil {
				t.Fatal(err)
			}
			th := threads.Thread{ID: slackRoot, Project: projects.Root, Channel: projects.General, Default: "lead", Agents: []string{"lead"}, Visibility: threads.Private, Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true, At: at}}, CreatedBy: "ana", Surface: &sf, Session: &threads.SessionIdentity{Agent: "lead", Parent: parent}}
			if _, err := p.Threads.Create(who.Tenant, th, at); err != nil {
				t.Fatal(err)
			}
			in := OriginReplyInput{th.ID, c.ID, sf.Channel, sf.TS, "Please check the shift."}
			begin := func() string {
				t.Helper()
				out, err := p.AuthorizeAccount(t.Context(), who, name, ConnectionAuthorizationInput{OriginReply: &in}, browser(who))
				if err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(out.URL)
				if err != nil {
					t.Fatal(err)
				}
				if name == SlackAccount && (u.Query().Get("user_scope") != "chat:write" || u.Query().Get("scope") != "" || u.Query().Get("team") != a.Team) {
					t.Fatal("wrong Slack consent")
				}
				return u.Query().Get("state")
			}
			finish := func(state string) error {
				return p.CompleteOriginReply(t.Context(), who, name, state, "code", browser(who))
			}
			if _, err := p.replyIntent(t.Context(), who, name, in); err == nil {
				t.Fatal("unlinked user")
			}
			if _, err := p.Accounts.Link(who.Tenant, a); err != nil {
				t.Fatal(err)
			}
			tampered := in
			tampered.Thread = "issues/123"
			if _, err := p.replyIntent(t.Context(), who, name, tampered); err == nil {
				t.Fatal("changed destination")
			}
			if _, err := p.replyIntent(t.Context(), person("acme", "bob"), name, in); err == nil {
				t.Fatal("wrong user")
			}
			if err := finish(beginLink(t, p, who, name)); err == nil {
				t.Fatal("link became a post")
			}
			state := begin()
			now = now.Add(11 * time.Minute)
			if err := finish(state); err == nil {
				t.Fatal("expired consent")
			}
			state = begin()
			if err := p.CompleteAccount(t.Context(), who, name, state, "code", browser(who)); err == nil {
				t.Fatal("posting consent became an account link")
			}
			state = begin()
			if err := p.CompleteOriginReply(t.Context(), who, name, state, "code", "wrong-browser"); err == nil {
				t.Fatal("wrong browser")
			}
			if err := finish(state); err == nil {
				t.Fatal("replay")
			}
			peer.wrong = true
			if err := finish(begin()); err == nil {
				t.Fatal("wrong identity")
			}
			peer.wrong = false
			state = begin()
			if err := p.Accounts.Unlink(who.Tenant, a.Surface, who.Subject); err != nil {
				t.Fatal(err)
			}
			if err := finish(state); err == nil {
				t.Fatal("unlinked during consent")
			}
			if _, err := p.Accounts.Link(who.Tenant, a); err != nil {
				t.Fatal(err)
			}
			if len(peer.posts) != 0 {
				t.Fatal("unexpected post")
			}
			state = begin()
			in.Text = "changed after consent"
			if err := finish(state); err != nil {
				t.Fatal(err)
			}
			if err := finish(state); err == nil {
				t.Fatal("duplicate callback accepted")
			}
			if len(peer.posts) != 1 || !strings.HasPrefix(peer.posts[0], want) {
				t.Fatal("wrong request or post count")
			}
			var body map[string]any
			if json.Unmarshal([]byte(strings.TrimPrefix(peer.posts[0], want)), &body) != nil {
				t.Fatal("bad JSON")
			}
			if name == SlackAccount {
				if body["channel"] != sf.Channel || body["thread_ts"] != rootTS || body["text"] != "Please check the shift." {
					t.Fatal(body)
				}
			} else if body["body"] != "Please check the shift." {
				t.Fatal(body)
			}
			in.Text = "A second message"
			state = begin()
			held, err := p.Clients.Get(who.Tenant, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			held.Enabled = false
			if _, err = p.Clients.Update(who.Tenant, held, time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := finish(state); err == nil || len(peer.posts) != 1 {
				t.Fatal("disabled client posted")
			}
			if len(f.revoked) < 4 {
				t.Fatal("did not attempt revocation")
			}
		})
	}
}
