package platform_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// slackAnswers is Slack's API answering a token check: which bot tokens it
// knows, by the team each is for, and which app-level tokens open a socket.
func slackAnswers(bots map[string]string, apps ...string) *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		body := `{"ok":false,"error":"invalid_auth"}`
		switch r.URL.String() {
		case "https://slack.com/api/auth.test":
			if team := bots[token]; team != "" {
				body = `{"ok":true,"team_id":"` + team + `"}`
			}
		case "https://slack.com/api/apps.connections.open":
			for _, a := range apps {
				if a == token {
					body = `{"ok":true,"url":"wss://example.com/one-time"}`
				}
			}
		default:
			return nil, errors.New("not Slack: " + r.URL.String())
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

func value(v string) clients.SecretInput { return clients.SecretInput{Value: v} }

// An administrator replaces the tokens of the Slack app the server starts.
// Slack is asked first, so a token that would take the app down changes
// nothing; the tokens are never said back or logged; the server's own are
// used again once they are reset.
func TestAnAdministratorReplacesTheSlackAppsTokens(t *testing.T) {
	// The platform logs from its own loops while the test reads what it said.
	said := &logs{}
	const team = "T01ACME"
	p := startWith(t, platform.Config{
		Log:                 slog.New(slog.NewTextHandler(said, nil)),
		ConnectionCheckHTTP: slackAnswers(map[string]string{"xoxb-file": team, "xoxb-new": team, "xoxb-elsewhere": "T02OTHER"}, "xapp-new"),
		SlackAppToken: func(_ context.Context, tn, tm string) (string, error) {
			if tn != tenant || tm != team {
				return "", errors.New("another app's token was asked for")
			}
			return "xoxb-file", nil
		},
	})
	c, err := p.ApplySlackApp(t.Context(), tenant, "file", platform.SlackApp{Team: team, Machine: "slack-app:" + team})
	if err != nil {
		t.Fatal(err)
	}
	// The app is checked with the token it runs with, the file's at first.
	if got, err := p.CheckClientConnection(t.Context(), admin, c.ID); err != nil || !got.Healthy {
		t.Fatalf("the file's token = %+v, %v", got, err)
	}

	for name, in := range map[string]platform.SlackAppSecrets{
		"nothing":                       {},
		"a value and a reference":       {Bot: clients.SecretInput{Value: "xoxb-new", Ref: "env:HUMAGEN_SLACK_BOT"}},
		"a reference it was not given":  {Bot: clients.SecretInput{Ref: "env:HUMAGEN_OTHERS_BOT"}},
		"a signing secret":              {Bot: value("8f742231b10e8888abcd99yyyzzz85a5")},
		"the tokens swapped":            {Bot: value("xapp-new"), App: value("xoxb-new")},
		"a token Slack refuses":         {Bot: value("xoxb-revoked")},
		"another workspace's bot token": {Bot: value("xoxb-elsewhere")},
		"an app token Slack refuses":    {Bot: value("xoxb-new"), App: value("xapp-revoked")},
	} {
		if _, err := p.SetSlackAppTokens(t.Context(), admin, c.ID, in); !errors.Is(err, clients.ErrInvalid) {
			t.Errorf("%s was taken: %v", name, err)
		} else if (in.Bot.Value != "" && strings.Contains(err.Error(), in.Bot.Value)) || (in.App.Value != "" && strings.Contains(err.Error(), in.App.Value)) {
			t.Errorf("%s: the refusal says the token: %v", name, err)
		}
	}
	if got := p.SlackAppTokens(tenant, team); got != (platform.SlackAppTokens{}) {
		t.Fatal("a refused token was kept")
	}

	viewer := auth.Principal{Subject: "vic", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	if _, err := p.SetSlackAppTokens(t.Context(), viewer, c.ID, platform.SlackAppSecrets{Bot: value("xoxb-new")}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("a viewer replaced the tokens: %v", err)
	}

	// One at a time: the other stays the server's.
	kept, err := p.SetSlackAppTokens(t.Context(), admin, c.ID, platform.SlackAppSecrets{Bot: value(" xoxb-new\n")})
	if err != nil || !kept.Credentials.Token.Set || kept.Credentials.AppToken.Set {
		t.Fatalf("after the bot token alone: %+v, %v", kept.Credentials, err)
	}
	if kept, err = p.SetSlackAppTokens(t.Context(), admin, c.ID, platform.SlackAppSecrets{App: value("xapp-new")}); err != nil || !kept.Credentials.Token.Set || !kept.Credentials.AppToken.Set {
		t.Fatalf("after the app token: %+v, %v", kept.Credentials, err)
	}
	want := platform.SlackAppTokens{Bot: "xoxb-new", App: "xapp-new"}
	if got := p.SlackAppTokens(tenant, team); got != want {
		t.Fatal("the app is not given the tokens the administrator wrote")
	}
	if got := p.SlackAppTokens("globex", team); got != (platform.SlackAppTokens{}) {
		t.Fatal("another workspace reads the tokens")
	}

	// A change to the record and the file applied again both keep them.
	in := kept
	in.DefaultAgent = "lead"
	if _, err := p.UpdateClient(t.Context(), tenant, c.ID, "ada", platform.ClientInput{Client: in}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplySlackApp(t.Context(), tenant, "file", platform.SlackApp{Team: team, Machine: "slack-app:" + team, People: map[string]string{"U0ANA": "ana"}}); err != nil {
		t.Fatal(err)
	}
	if got := p.SlackAppTokens(tenant, team); got != want {
		t.Fatal("the tokens were lost when the record changed")
	}

	back, err := p.ResetSlackAppTokens(t.Context(), admin, c.ID)
	if err != nil || back.Credentials.Token.Set || back.Credentials.AppToken.Set || back.DefaultAgent != "lead" {
		t.Fatalf("after a reset: %+v, %v", back, err)
	}
	if got := p.SlackAppTokens(tenant, team); got != (platform.SlackAppTokens{}) {
		t.Fatal("a reset kept the tokens")
	}
	if s := said.String(); strings.Contains(s, "xoxb-") || strings.Contains(s, "xapp-") {
		t.Fatalf("a token was logged:\n%s", s)
	}
}

// A token may be a reference to one in the server's environment, read each
// time the app is started, so the workspace keeps no copy. One replaced by a
// reference is forgotten, and a workspace is refused a reference it was not
// given.
func TestTheSlackAppRunsOnTokensItsWorkspaceRefersTo(t *testing.T) {
	const team = "T01ACME"
	env := map[string]string{"HUMAGEN_SLACK_BOT": "xoxb-env", "HUMAGEN_SLACK_APP_TOKEN": "xapp-env", "HUMAGEN_OTHERS_BOT": "xoxb-env"}
	secrets := clients.NewMemorySecrets()
	p := startWith(t, platform.Config{
		Secrets:             secrets,
		Env:                 func(name string) (string, bool) { v, ok := env[name]; return v, ok },
		SecretRefs:          map[string][]string{tenant: {"HUMAGEN_SLACK_BOT", "HUMAGEN_SLACK_APP_TOKEN"}},
		ConnectionCheckHTTP: slackAnswers(map[string]string{"xoxb-env": team, "xoxb-new": team, "xoxb-later": team}, "xapp-env"),
	})
	c, err := p.ApplySlackApp(t.Context(), tenant, "file", platform.SlackApp{Team: team, Machine: "slack-app:" + team})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetSlackAppTokens(t.Context(), admin, c.ID, platform.SlackAppSecrets{Bot: value("xoxb-new")}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetSlackAppTokens(t.Context(), admin, c.ID, platform.SlackAppSecrets{Bot: clients.SecretInput{Ref: "env:HUMAGEN_OTHERS_BOT"}}); !errors.Is(err, clients.ErrInvalid) {
		t.Fatalf("a reference another workspace was given was taken: %v", err)
	}
	kept, err := p.SetSlackAppTokens(t.Context(), admin, c.ID, platform.SlackAppSecrets{Bot: clients.SecretInput{Ref: "env:HUMAGEN_SLACK_BOT"}, App: clients.SecretInput{Ref: "env:HUMAGEN_SLACK_APP_TOKEN"}})
	if err != nil || kept.Credentials.Token != (clients.SecretRef{Set: true, Ref: "env:HUMAGEN_SLACK_BOT"}) || kept.Credentials.AppToken.Ref != "env:HUMAGEN_SLACK_APP_TOKEN" {
		t.Fatalf("after two references: %+v, %v", kept.Credentials, err)
	}
	if v, _ := secrets.Get(tenant, c.ID, clients.SecretToken); v != "" {
		t.Fatal("the token a reference replaced is still held")
	}
	if got := p.SlackAppTokens(tenant, team); got != (platform.SlackAppTokens{Bot: "xoxb-env", App: "xapp-env"}) {
		t.Fatal("the app is not given the tokens its workspace refers to")
	}
	env["HUMAGEN_SLACK_BOT"] = "xoxb-later"
	if got := p.SlackAppTokens(tenant, team); got.Bot != "xoxb-later" {
		t.Fatal("a reference was read once and kept")
	}
}

// Only the Slack app the server starts has these tokens: any other client's
// credentials are its own record's.
func TestOnlyTheServersSlackAppHasAppTokens(t *testing.T) {
	p := startWith(t, platform.Config{ConnectionCheckHTTP: slackAnswers(map[string]string{"xoxb-new": "T0TEAM"})})
	create(t, p, tenant, slackClient("mine", "A0MINE", "T0TEAM", "lead"))
	if _, err := p.SetSlackAppTokens(t.Context(), admin, "mine", platform.SlackAppSecrets{Bot: value("xoxb-new")}); !errors.Is(err, clients.ErrInvalid) {
		t.Fatalf("a hand-made client took app tokens: %v", err)
	}
	if _, err := p.ResetSlackAppTokens(t.Context(), admin, "mine"); !errors.Is(err, clients.ErrInvalid) {
		t.Fatalf("a hand-made client's tokens were reset: %v", err)
	}
	if c, err := p.Clients.Get(tenant, "mine"); err != nil || !c.Credentials.Token.Set {
		t.Fatalf("its own token is %+v, %v", c.Credentials, err)
	}
}

// What the app the server starts takes and sends is an administrator's to
// choose, as its routing is.
func TestTheSlackAppsCapabilitiesAreAnAdministrators(t *testing.T) {
	p := startWith(t, platform.Config{})
	c, err := p.ApplySlackApp(t.Context(), tenant, "file", platform.SlackApp{Team: "T01ACME", Machine: "slack-app:T01ACME"})
	if err != nil {
		t.Fatal(err)
	}
	had, err := p.ClientCapabilities(tenant, c.ID)
	if err != nil || had.Managed || !had.DeliverOutcomes || len(had.Actions) != 1 || !had.Actions[0].Enabled {
		t.Fatalf("the app's capabilities = %+v, %v", had, err)
	}
	got, err := p.SetClientCapabilities(t.Context(), admin, c.ID, had.Version, clients.Capabilities{Events: []string{"app_mention"}, Actions: []string{"slack_post_message"}, DeliverOutcomes: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got.Events {
		if e.Enabled != (e.ID == "app_mention") {
			t.Errorf("event %s reads %v", e.ID, e.Enabled)
		}
	}
	if !got.Actions[0].Enabled {
		t.Error("the action an administrator kept is off")
	}
}
