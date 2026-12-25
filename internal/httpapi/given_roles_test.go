package httpapi

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

// rolesAway fails reads of the given roles while away is set.
type rolesAway struct {
	state.Store
	away *bool
}

func (s rolesAway) Lookup(ctx context.Context, namespace, tenant, key string) (state.Record, error) {
	if *s.away && namespace == "people.roles" {
		return state.Record{}, errors.New("the store is away")
	}
	return s.Store.Lookup(ctx, namespace, tenant, key)
}

// givenRoles is a server under primary sign-in whose policy names one admin,
// ada.
type givenRoles struct {
	*fixture
	st   state.Store
	away bool
	ada  string
}

func newGivenRoles(t *testing.T) *givenRoles {
	t.Helper()
	g := &givenRoles{}
	g.st = rolesAway{state.NewMemory(), &g.away}
	dir, err := people.Open(g.st)
	if err != nil {
		t.Fatal(err)
	}
	// The policy names a person ID before the server starts, as a file does.
	if g.ada, err = dir.SignIn(t.Context(), "acme", "https://issuer.test", "ada"); err != nil {
		t.Fatal(err)
	}
	pol, err := auth.ParsePolicy("test", fixtureRoles+fmt.Sprintf("grant admin to subject %q", g.ada))
	if err != nil {
		t.Fatal(err)
	}
	g.fixture = newFixtureWith(t, platform.Config{Backends: platform.Backends{Shared: g.st}, RequirePrimaryPerson: true, Policy: pol})
	if g.authn.Verifier, err = auth.NewVerifier(t.Context(), auth.OIDCConfig{Issuer: g.iss.URL, ClientID: clientID, Audience: audience, TenantClaim: "org", Policy: pol}); err != nil {
		t.Fatal(err)
	}
	g.authn.UsePrimarySignIn(g.p.People)
	g.authn.primary.issuer = "https://issuer.test"
	return g
}

// as is a browser someone is signed in to a workspace in, and their ID.
func (g *givenRoles) as(t *testing.T, tenant, name string) (*http.Client, string) {
	t.Helper()
	session, err := g.authn.signIns().start(auth.Kept{Subject: name, Claims: map[string]any{"iss": g.iss.URL, "aud": clientID, "org": tenant, "name": strings.ToUpper(name[:1]) + name[1:]}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	at, _ := url.Parse(g.srv.URL)
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(at, []*http.Cookie{{Name: g.authn.cookieName("humagen_session"), Value: session, Path: "/"}})
	c := &http.Client{Jar: jar}
	res, me := g.do(t, c, "GET", "/api/v1/me", "", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s signing in = %d %v", name, res.StatusCode, me)
	}
	return c, me["principal"].(map[string]any)["subject"].(string)
}

func (g *givenRoles) want(t *testing.T, c *http.Client, method, path, body string, status int, code string) map[string]any {
	t.Helper()
	res, out := g.do(t, c, method, path, "", body)
	got, _ := out["code"].(string)
	if res.StatusCode != status || got != code {
		t.Fatalf("%s %s %s = %d %v, want %d %s", method, path, body, res.StatusCode, out, status, code)
	}
	return out
}

// exerciseRoleGrants answers what the contract documents for giving roles, on
// a server that keeps them, where a person signs in from the command line.
func exerciseRoleGrants(c *contract) {
	c.t.Helper()
	g := newGivenRoles(c.t)
	on := &contract{t: c.t, f: g.fixture, spec: c.spec, seen: c.seen}
	token := func(name string) string {
		c.t.Helper()
		secret, err := g.authn.signIns().startCLI(auth.Kept{Subject: name, Claims: map[string]any{"iss": g.iss.URL, "aud": clientID, "org": "acme", "name": name}}, time.Now())
		if err != nil {
			c.t.Fatal(err)
		}
		return cliTokenPrefix + strings.TrimPrefix(secret, cliTokenPrefix)
	}
	const grant, list = "/api/v1/role-grants/{person}", "/api/v1/people"
	ada, bo := token("ada"), token("bo")
	_, id := g.as(c.t, "acme", "bo")
	on.call(ada, "GET", list, list+"?view=waiting", "", http.StatusOK)
	on.call(ada, "PUT", grant, grantOf(id), `{"role":"viewer"}`, http.StatusNoContent)
	on.call(ada, "DELETE", grant, grantOf(id), "", http.StatusNoContent)
	on.call(ada, "PUT", grant, grantOf(id), `{"role":"admin"}`, http.StatusNoContent)
	on.call(ada, "GET", list, list, "", http.StatusOK)
	on.call(ada, "PUT", grant, grantOf(id), `{"role":"root"}`, http.StatusBadRequest)
	on.call(ada, "PUT", grant, grantOf(id), `{"unknown_field":1}`, http.StatusBadRequest)
	on.call(ada, "PUT", grant, grantOf("person:ghost"), `{"role":"viewer"}`, http.StatusNotFound)
	on.call(ada, "DELETE", grant, grantOf("person:ghost"), "", http.StatusNotFound)
	if err := people.DisableSignIn(c.t.Context(), g.st, "acme", g.ada); err != nil {
		c.t.Fatal(err)
	}
	on.call(bo, "PUT", grant, grantOf(id), `{"role":"viewer"}`, http.StatusConflict)
	on.call(bo, "DELETE", grant, grantOf(id), "", http.StatusConflict)
}

func grantOf(id string) string { return "/api/v1/role-grants/" + id }

func TestAnAdminLetsInSomeoneWaiting(t *testing.T) {
	g := newGivenRoles(t)
	ada, adaID := g.as(t, "acme", "ada")
	if adaID != g.ada {
		t.Fatalf("ada is %s, the policy names %s", adaID, g.ada)
	}
	bo, id := g.as(t, "acme", "bo")
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusForbidden, "permission_required")

	waiting := g.want(t, ada, "GET", "/api/v1/people?view=waiting", "", http.StatusOK, "")
	list := waiting["waiting"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["subject"] != id {
		t.Fatalf("waiting = %v", waiting)
	}
	if got := fmt.Sprint(waiting["roles_to_give"]); got != "[viewer operator manager admin]" {
		t.Fatalf("roles to give = %s", got)
	}

	g.want(t, ada, "PUT", grantOf(id), `{"role":"operator"}`, http.StatusNoContent, "")
	// The very next request holds it, in the session already open.
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusOK, "")
	if left := g.want(t, ada, "GET", "/api/v1/people?view=waiting", "", http.StatusOK, "")["waiting"].([]any); len(left) != 0 {
		t.Fatalf("still waiting: %v", left)
	}
	row := func(c *http.Client, subject string) map[string]any {
		t.Helper()
		for _, p := range g.want(t, c, "GET", "/api/v1/people", "", http.StatusOK, "")["people"].([]any) {
			if p := p.(map[string]any); p["subject"] == subject {
				return p
			}
		}
		t.Fatalf("%s is not listed", subject)
		return nil
	}
	if p := row(ada, id); fmt.Sprint(p["roles"]) != "[operator]" || p["given_role"] != "operator" || p["policy_roles"] != nil || p["name"] != "Bo" {
		t.Fatalf("bo = %v", p)
	}
	if p := row(ada, g.ada); fmt.Sprint(p["policy_roles"]) != "[admin]" || p["given_role"] != nil {
		t.Fatalf("ada = %v", p)
	}
	// Where a role came from is an admin's to know.
	if p := row(bo, id); p["given_role"] != nil || p["policy_roles"] != nil {
		t.Fatalf("bo is told %v", p)
	}
	if out := g.want(t, bo, "GET", "/api/v1/people", "", http.StatusOK, ""); out["roles_to_give"] != nil {
		t.Fatalf("bo is offered %v", out["roles_to_give"])
	}

	g.want(t, ada, "DELETE", grantOf(id), "", http.StatusNoContent, "")
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusForbidden, "permission_required")
	if p := row(ada, id); fmt.Sprint(p["roles"]) != "[]" {
		t.Fatalf("bo after = %v", p)
	}

	rows, err := g.p.Audit.List("acme", audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Resource: "person"}, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("audit = %v, %v", rows, err)
	}
	took, gave := rows[0], rows[1]
	if gave.Actor != g.ada || gave.Change.ID != id || gave.Outcome != audit.Succeeded || gave.Before["role"] != "" || gave.After["role"] != "operator" ||
		took.Before["role"] != "operator" || took.After["role"] != "" {
		t.Fatalf("audit = %+v", rows)
	}
	// Another admin reads it, not only the person it is about.
	if shown := g.want(t, ada, "GET", "/api/v1/audit?resource=person", "", http.StatusOK, "")["records"].([]any); len(shown) != 2 {
		t.Fatalf("the audit shows %v", shown)
	}
}

func TestWhoMayNotChangeRoles(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, id := g.as(t, "acme", "bo")
	_, cy := g.as(t, "acme", "cy")
	g.want(t, bo, "PUT", grantOf(id), `{"role":"admin"}`, http.StatusForbidden, "permission_required")
	for _, role := range []string{"viewer", "operator", "manager"} {
		g.want(t, ada, "PUT", grantOf(id), `{"role":"`+role+`"}`, http.StatusNoContent, "")
		g.want(t, bo, "PUT", grantOf(id), `{"role":"admin"}`, http.StatusForbidden, "permission_required")
		g.want(t, bo, "DELETE", grantOf(cy), "", http.StatusForbidden, "permission_required")
	}
	// A machine is no admin, whatever its token carries.
	res, out := g.do(t, nil, "PUT", grantOf(id), g.machine(t, "acme", "humagen:people:write", "humagen:people:read"), `{"role":"admin"}`)
	if res.StatusCode != http.StatusForbidden || out["code"] != "admin_required" {
		t.Fatalf("a machine = %d %v", res.StatusCode, out)
	}
	g.want(t, ada, "PUT", grantOf(id), `{"role":"root"}`, http.StatusBadRequest, "person_invalid")
	g.want(t, ada, "PUT", grantOf(id), `{"role":""}`, http.StatusBadRequest, "invalid_request")
	g.want(t, ada, "PUT", grantOf("nobody"), `{"role":"viewer"}`, http.StatusNotFound, "not_found")

	// Another workspace's person answers as nobody, and nothing is recorded.
	_, far := g.as(t, "globex", "bo")
	g.want(t, ada, "PUT", grantOf(far), `{"role":"viewer"}`, http.StatusNotFound, "not_found")
	g.want(t, ada, "DELETE", grantOf(far), "", http.StatusNotFound, "not_found")
	rows, err := g.p.Audit.List("acme", audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Resource: "person"}, nil)
	if err != nil || slices.ContainsFunc(rows, func(r audit.Record) bool { return r.Change.ID == far }) {
		t.Fatalf("audit names another workspace's person: %v, %v", rows, err)
	}

	if err := people.DisableSignIn(t.Context(), g.st, "acme", cy); err != nil {
		t.Fatal(err)
	}
	g.want(t, ada, "PUT", grantOf(cy), `{"role":"viewer"}`, http.StatusConflict, "person_disabled")
}

func TestTheLastAdminStays(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, id := g.as(t, "acme", "bo")
	g.want(t, ada, "PUT", grantOf(id), `{"role":"admin"}`, http.StatusNoContent, "")
	if err := people.DisableSignIn(t.Context(), g.st, "acme", g.ada); err != nil {
		t.Fatal(err)
	}
	g.want(t, bo, "DELETE", grantOf(id), "", http.StatusConflict, "last_admin")
	g.want(t, bo, "PUT", grantOf(id), `{"role":"viewer"}`, http.StatusConflict, "last_admin")
	g.want(t, bo, "GET", "/api/v1/people?view=waiting", "", http.StatusOK, "")
	rows, err := g.p.Audit.List("acme", audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Resource: "person"}, nil)
	if err != nil || len(rows) != 3 || rows[0].Outcome != audit.Failed {
		t.Fatalf("a refusal is on the record: %+v, %v", rows, err)
	}
}

func TestNobodyIsLetInWhileRolesCannotBeRead(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	g.want(t, ada, "GET", "/api/v1/people", "", http.StatusOK, "")
	g.away = true
	if res, _ := g.do(t, ada, "GET", "/api/v1/people", "", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an admin while roles cannot be read = %d", res.StatusCode)
	}
	g.away = false
	g.want(t, ada, "GET", "/api/v1/people", "", http.StatusOK, "")
}

// A server that signs people in another way keeps the policy's roles alone.
func TestRolesAreThePolicysWithoutPersonIDs(t *testing.T) {
	f := newFixture(t)
	c := f.signIn(t, "humagen-admins")
	res, out := f.do(t, c, "GET", "/api/v1/people?view=waiting", "", "")
	if res.StatusCode != http.StatusOK || out["roles_to_give"] != nil {
		t.Fatalf("offered %v", out)
	}
	res, out = f.do(t, c, "PUT", grantOf("person:ABCDEFGHIJKLMNOPQRSTUVWXYZ"), "", `{"role":"viewer"}`)
	if res.StatusCode != http.StatusForbidden || out["code"] != "forbidden" {
		t.Fatalf("giving a role = %d %v", res.StatusCode, out)
	}
}

func TestOpenStreamsEndWhenARoleIsTakenAway(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, id := g.as(t, "acme", "bo")
	g.want(t, ada, "PUT", grantOf(id), `{"role":"operator"}`, http.StatusNoContent, "")
	g.want(t, ada, "POST", "/api/v1/agents", `{"name":"helper","model":"gpt-5-mini","provider":"openai","system_prompt":"Help."}`, http.StatusCreated, "")
	made := g.want(t, bo, "POST", "/api/v1/sessions", `{"agent":"helper","text":"Plan the launch"}`, http.StatusCreated, "")
	session := made["id"].(string)
	open := func(path string) (ended chan struct{}) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, "GET", g.srv.URL+path, nil)
		res, err := bo.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %v %v", path, res, err)
		}
		ended = make(chan struct{})
		go func() {
			defer res.Body.Close()
			for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			}
			if ctx.Err() == nil {
				close(ended)
			}
		}()
		return ended
	}
	paths := []string{"/api/v1/events", "/api/v1/events?inbox=true", "/api/v1/events?thread=" + session, "/api/v1/sessions/" + session + "/stream"}
	var streams []chan struct{}
	for _, p := range paths {
		streams = append(streams, open(p))
	}
	// A change to someone else ends nobody else's stream.
	_, cy := g.as(t, "acme", "cy")
	g.want(t, ada, "PUT", grantOf(cy), `{"role":"viewer"}`, http.StatusNoContent, "")
	time.Sleep(200 * time.Millisecond)
	for i, ended := range streams {
		select {
		case <-ended:
			t.Fatalf("%s ended with nothing changed", paths[i])
		default:
		}
	}
	g.want(t, ada, "DELETE", grantOf(id), "", http.StatusNoContent, "")
	for i, ended := range streams {
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s stayed open after the role was taken away", paths[i])
		}
	}
	g.want(t, bo, "GET", "/api/v1/events", "", http.StatusForbidden, "permission_required")
}
