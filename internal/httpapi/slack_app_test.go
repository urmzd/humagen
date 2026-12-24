package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
)

// The record of the Slack app a server starts is an administrator's to
// route: through the API they choose its agents, held to agents that exist,
// and what the file owns stays the file's. It is not theirs to delete.
func TestAnAdministratorRoutesTheSlackAppsRecordAndNothingElse(t *testing.T) {
	f := newFixtureGranting(t, platform.Config{}, "")
	admin := f.machine(t, "acme", everything...)
	want(t, f, admin, "POST", "/api/agents", helperSpec, http.StatusCreated)
	app := platform.SlackApp{Team: "T01ACME", Machine: "slack-app:T01ACME", People: map[string]string{"U01ANA": "ana"}}
	if _, err := f.p.ApplySlackApp(t.Context(), "acme", "file", app); err != nil {
		t.Fatal(err)
	}
	const path = "/api/clients/slack-app-t01acme"
	read := want(t, f, admin, "GET", path, "", http.StatusOK)
	if read["managed"] != "app" || obj(read["slack"])["machine"] != "slack-app:T01ACME" {
		t.Fatalf("the record reads %v", read)
	}
	want(t, f, admin, "PUT", path, `{"name":"Slack app","surface":"slack","identity":{"team":"T01ACME"},"agents":["ghost"]}`, http.StatusBadRequest)
	out := want(t, f, admin, "PUT", path, `{"name":"Slack app","surface":"slack","identity":{"team":"T09EVIL"},"default_agent":"helper","slack":{"machine":"svc-evil","people":{"U01EVE":"ana"}}}`, http.StatusOK)
	people := obj(obj(out["slack"])["people"])
	if out["default_agent"] != "helper" || obj(out["identity"])["team"] != "T01ACME" || obj(out["slack"])["machine"] != "slack-app:T01ACME" || len(people) != 1 || people["U01ANA"] != "ana" {
		t.Fatalf("after an administrator's change the record reads %v", out)
	}
	want(t, f, admin, "PUT", path, `{"name":"Slack app","surface":"slack","identity":{"team":"T01ACME"},"credentials":{"token":{"value":"xoxb-1"}}}`, http.StatusConflict)
	want(t, f, admin, "DELETE", path, "", http.StatusConflict)
}

// slackSays is Slack's API to a token check: it knows the two tokens it is
// given for one team, and refuses every other.
type slackSays struct{ team, bot, app string }

func (s slackSays) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `{"ok":false,"error":"invalid_auth"}`
	switch r.URL.Path + " " + r.Header.Get("Authorization") {
	case "/api/auth.test Bearer " + s.bot:
		body = `{"ok":true,"team_id":"` + s.team + `"}`
	case "/api/apps.connections.open Bearer " + s.app:
		body = `{"ok":true,"url":"wss://example.com/one-time"}`
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// An administrator gives the Slack app its own tokens through the API. The
// answers say that they are set and never what they are, a token Slack
// refuses changes nothing, and someone who may only read clients changes none.
func TestAnAdministratorGivesTheSlackAppItsTokensThroughTheAPI(t *testing.T) {
	const bot, socket = "xoxb-THE-NEW-BOT-TOKEN", "xapp-THE-NEW-APP-TOKEN"
	f := newFixtureGranting(t, platform.Config{ConnectionCheckHTTP: &http.Client{Transport: slackSays{team: "T01ACME", bot: bot, app: socket}}}, "")
	admin := f.machine(t, "acme", everything...)
	if _, err := f.p.ApplySlackApp(t.Context(), "acme", "file", platform.SlackApp{Team: "T01ACME", Machine: "slack-app:T01ACME"}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/clients/slack-app-t01acme"
	set := func(v map[string]any, name string) any { return obj(obj(v["credentials"])[name])["set"] }

	want(t, f, admin, "PUT", path+"/app-tokens", `{"bot_token":{"value":"xoxb-SLACK-REFUSES-THIS"}}`, http.StatusBadRequest)
	want(t, f, admin, "PUT", path+"/app-tokens", `{}`, http.StatusBadRequest)
	if read := want(t, f, admin, "GET", path, "", http.StatusOK); set(read, "token") != false {
		t.Fatalf("a refused token was kept: %v", read)
	}
	out := want(t, f, admin, "PUT", path+"/app-tokens", `{"bot_token":{"value":"`+bot+`"},"app_token":{"value":"`+socket+`"}}`, http.StatusOK)
	if set(out, "token") != true || set(out, "app_token") != true {
		t.Fatalf("the record does not say its tokens are set: %v", out)
	}
	for _, at := range []string{path, "/api/v1/clients"} {
		if code, body, _ := f.answerOf(t, "GET", at, admin, ""); code != http.StatusOK || strings.Contains(body, "TOKEN") {
			t.Errorf("GET %s = %d, and holds a token: %s", at, code, body)
		}
	}
	reader := f.machine(t, "acme", string(auth.ClientsRead))
	want(t, f, reader, "PUT", path+"/app-tokens", `{"bot_token":{"value":"`+bot+`"}}`, http.StatusForbidden)
	want(t, f, reader, "DELETE", path+"/app-tokens", "", http.StatusForbidden)
	if back := want(t, f, admin, "DELETE", path+"/app-tokens", "", http.StatusOK); set(back, "token") != false || set(back, "app_token") == true {
		t.Fatalf("the record still says it has tokens of its own: %v", back)
	}
}

// A client that names no default says who answers for it: the workspace's
// default, once it has one, and its own once it is given one.
func TestAClientSaysWhoAnswersWhenItNamesNobody(t *testing.T) {
	f := newFixtureGranting(t, platform.Config{}, "")
	admin := f.machine(t, "acme", everything...)
	want(t, f, admin, "POST", "/api/agents", helperSpec, http.StatusCreated)
	if _, err := f.p.ApplySlackApp(t.Context(), "acme", "file", platform.SlackApp{Team: "T01ACME", Machine: "slack-app:T01ACME"}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/clients/slack-app-t01acme"
	who := func() (agent, from any) {
		v := obj(want(t, f, admin, "GET", path, "", http.StatusOK)["default_resolved"])
		return v["agent"], v["from"]
	}
	want(t, f, admin, "PUT", "/api/v1/projects/~/agents", `{"version":0,"enable":[],"default":"helper"}`, http.StatusOK)
	if agent, from := who(); agent != "helper" || from != "project:~" {
		t.Fatalf("with a workspace default, %v answers from %v", agent, from)
	}
	want(t, f, admin, "PUT", path, `{"name":"Slack app","surface":"slack","identity":{"team":"T01ACME"},"default_agent":"helper","agents":["*"],"enabled":true}`, http.StatusOK)
	if agent, from := who(); agent != "helper" || from != "client" {
		t.Fatalf("with its own default, %v answers from %v", agent, from)
	}
}
