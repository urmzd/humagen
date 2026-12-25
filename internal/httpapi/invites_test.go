package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
)

const invitesAt = "/api/v1/invites"

// carrying is a browser of someone whose sign-in says their address is email,
// and whether the provider verified it.
func (g *givenRoles) carrying(t *testing.T, tenant, name, email string, verified any) (*http.Client, string) {
	t.Helper()
	return g.browserOf(t, auth.Kept{Subject: name, Claims: map[string]any{"iss": g.iss.URL, "aud": clientID, "org": tenant, "name": name, "email": email, "email_verified": verified}})
}

func (g *givenRoles) browserOf(t *testing.T, kept auth.Kept) (*http.Client, string) {
	t.Helper()
	session, err := g.authn.signIns().start(kept, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	at, _ := url.Parse(g.srv.URL)
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(at, []*http.Cookie{{Name: g.authn.cookieName("humagen_session"), Value: session, Path: "/"}})
	c := &http.Client{Jar: jar}
	res, me := g.do(t, c, "GET", "/api/v1/me", "", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("signing in = %d %v", res.StatusCode, me)
	}
	return c, me["principal"].(map[string]any)["subject"].(string)
}

// mailing gives the server a relay.
func (g *givenRoles) mailing() *mailRoom {
	m := &mailRoom{sent: make(chan notifications.EmailMessage, 400)}
	g.authn.MailInvites(m)
	return m
}

func tokenOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Path != joinPath || u.RawQuery != "" || !strings.Contains(u.Fragment, ".") {
		t.Fatalf("link = %q", link)
	}
	return u.Fragment
}

// link is the link in the next message, which must be to address.
func (m *mailRoom) link(t *testing.T, address string) string {
	t.Helper()
	select {
	case msg := <-m.sent:
		if msg.To != address {
			t.Fatalf("mailed %+v", msg)
		}
		for line := range strings.Lines(msg.Body) {
			if strings.HasPrefix(line, "http") {
				return strings.TrimSpace(line)
			}
		}
		t.Fatalf("no link in %s", msg.Body)
	case <-time.After(10 * time.Second):
		t.Fatalf("no invite was mailed to %s", address)
	}
	return ""
}

func posted(fields ...string) string {
	m := map[string]string{}
	for i := 0; i < len(fields); i += 2 {
		m[fields[i]] = fields[i+1]
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

// invite makes an invite with no relay, and returns its ID and token.
func (g *givenRoles) invite(t *testing.T, by *http.Client, address, role string) (id, token string) {
	t.Helper()
	out := g.want(t, by, "POST", invitesAt, posted("address", address, "role", role), http.StatusCreated, "")
	return out["invite"].(map[string]any)["id"].(string), tokenOf(t, out["link"].(string))
}

func (g *givenRoles) join(t *testing.T, c *http.Client, token, code string, status int, problem string) {
	t.Helper()
	g.want(t, c, "POST", "/api/v1/me/invite/join", posted("token", token, "code", code), status, problem)
}

func (g *givenRoles) audited(t *testing.T, resource string) []audit.Record {
	t.Helper()
	rows, err := g.p.Audit.List("acme", audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Resource: resource}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAnInviteIsJoinedByWhoeverProvesTheAddress(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	made := g.want(t, ada, "POST", invitesAt, posted("address", " Bo@Acme.com", "role", "operator"), http.StatusCreated, "")
	if made["emailed"] != false || made["invite"].(map[string]any)["address"] != "bo@acme.com" {
		t.Fatalf("made = %v", made)
	}
	link := made["link"].(string)
	if !strings.HasPrefix(link, g.srv.URL+"/join#") {
		t.Fatalf("link = %s", link)
	}
	token := tokenOf(t, link)
	open := g.want(t, ada, "GET", invitesAt, "", http.StatusOK, "")
	if raw := fmt.Sprint(open); len(open["invites"].([]any)) != 1 || open["emails"] != false || strings.Contains(raw, token) || strings.Contains(raw, strings.Split(token, ".")[1]) {
		t.Fatalf("open = %v", open)
	}

	bo, id := g.carrying(t, "acme", "bo", "bo@ACME.com", true)
	shown := g.want(t, bo, "POST", "/api/v1/me/invite", posted("token", token), http.StatusOK, "")
	if shown["role"] != "operator" || shown["address"] != "b***@acme.com" || shown["proof"] != "sign_in" {
		t.Fatalf("shown = %v", shown)
	}
	// Reading it changes nothing.
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusForbidden, "permission_required")
	g.join(t, bo, token, "", http.StatusNoContent, "")
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusOK, "")
	g.join(t, bo, token, "", http.StatusNotFound, "invite_over")
	if left := g.want(t, ada, "GET", invitesAt, "", http.StatusOK, "")["invites"].([]any); len(left) != 0 {
		t.Fatalf("still open: %v", left)
	}

	rows := g.audited(t, "invite")
	if len(rows) != 2 || rows[0].Action != "invite.join" || rows[0].Actor != id || rows[0].After["role"] != "operator" || rows[0].After["given_by"] != g.ada ||
		rows[1].Action != "invite.create" || rows[1].Actor != g.ada || rows[0].Change.ID != rows[1].Change.ID {
		t.Fatalf("audit = %+v", rows)
	}
	role := g.audited(t, "person")
	if len(role) != 1 || role[0].Action != "person.role" || role[0].Change.ID != id || role[0].After["role"] != "operator" {
		t.Fatalf("audit of the role = %+v", role)
	}
	if raw := fmt.Sprint(rows, role); strings.Contains(strings.ToLower(raw), "acme.com") || strings.Contains(raw, token) {
		t.Fatalf("the audit holds the address or the token: %s", raw)
	}
}

// An address the provider only passes on proves nothing.
func TestOnlyAVerifiedAddressCounts(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	_, token := g.invite(t, ada, "bo@acme.com", "viewer")
	for name, c := range map[string]struct {
		email    string
		verified any
	}{
		"not verified": {"bo@acme.com", false}, "not said": {"bo@acme.com", nil}, "said as text": {"bo@acme.com", "true"},
		"another": {"cy@acme.com", true}, "with a tag": {"bo+x@acme.com", true}, "none": {"", true},
	} {
		who, _ := g.carrying(t, "acme", "person "+name, c.email, c.verified)
		if shown := g.want(t, who, "POST", "/api/v1/me/invite", posted("token", token), http.StatusOK, ""); shown["proof"] != "none" {
			t.Fatalf("%s: %v", name, shown)
		}
		g.join(t, who, token, "", http.StatusForbidden, "invite_address_unproven")
		g.join(t, who, token, "12345678", http.StatusForbidden, "sign_in_code_wrong")
		g.want(t, who, "POST", "/api/v1/me/invite/code", posted("token", token), http.StatusServiceUnavailable, "invite_code_unsent")
		g.want(t, who, "GET", "/api/v1/people", "", http.StatusForbidden, "permission_required")
	}
}

func TestACodeProvesAnInvitesAddress(t *testing.T) {
	g := newGivenRoles(t)
	m := g.mailing()
	ada, _ := g.as(t, "acme", "ada")
	made := g.want(t, ada, "POST", invitesAt, posted("address", "bo@acme.com", "role", "viewer"), http.StatusCreated, "")
	if made["emailed"] != true || made["link"] != nil {
		t.Fatalf("made = %v", made)
	}
	token := tokenOf(t, m.link(t, "bo@acme.com"))
	bo, _ := g.as(t, "acme", "bo")
	eve, _ := g.as(t, "acme", "eve")
	if shown := g.want(t, bo, "POST", "/api/v1/me/invite", posted("token", token), http.StatusOK, ""); shown["proof"] != "code" {
		t.Fatalf("shown = %v", shown)
	}
	m.none(t)
	send := func() string {
		t.Helper()
		g.want(t, bo, "POST", "/api/v1/me/invite/code", posted("token", token), http.StatusNoContent, "")
		return m.code(t, "bo@acme.com")
	}
	first := send()
	// Somebody else with the link cannot use a code that was not theirs to ask for.
	g.join(t, eve, token, first, http.StatusForbidden, "sign_in_code_wrong")
	code := send()
	if first != code {
		g.join(t, bo, token, first, http.StatusForbidden, "sign_in_code_wrong")
	}
	for range emailTries {
		g.join(t, bo, token, wrong(code), http.StatusForbidden, "sign_in_code_wrong")
	}
	g.join(t, bo, token, code, http.StatusForbidden, "sign_in_code_wrong")
	code = send()
	g.join(t, bo, token, code[:4]+" "+code[4:], http.StatusNoContent, "")
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusOK, "")

	// The invite and three codes: a mailbox is sent five messages an hour.
	id, next := g.mailed(t, ada, m, "bo@acme.com")
	cy, _ := g.as(t, "acme", "cy")
	g.want(t, cy, "POST", "/api/v1/me/invite/code", posted("token", next), http.StatusTooManyRequests, "sign_in_code_limit")
	m.none(t)
	// At the limit an admin still has the link to pass on.
	again := g.want(t, ada, "POST", invitesAt+"/"+id+"/resend", "", http.StatusOK, "")
	if again["emailed"] != false || again["link"] == nil {
		t.Fatalf("sent again at the limit = %v", again)
	}
	m.none(t)
}

// mailed makes an invite the relay takes, and returns its ID and token.
func (g *givenRoles) mailed(t *testing.T, by *http.Client, m *mailRoom, address string) (id, token string) {
	t.Helper()
	out := g.want(t, by, "POST", invitesAt, posted("address", address, "role", "viewer"), http.StatusCreated, "")
	return out["invite"].(map[string]any)["id"].(string), tokenOf(t, m.link(t, address))
}

func TestARelayThatFailsLeavesTheLinkAndSendsNobodyIn(t *testing.T) {
	g := newGivenRoles(t)
	m := g.mailing()
	m.err = errors.New("the relay is away")
	ada, _ := g.as(t, "acme", "ada")
	_, token := g.invite(t, ada, "bo@acme.com", "viewer")
	<-m.sent
	bo, _ := g.as(t, "acme", "bo")
	g.want(t, bo, "POST", "/api/v1/me/invite/code", posted("token", token), http.StatusServiceUnavailable, "invite_code_unsent")
	if rows := g.audited(t, "invite"); rows[0].Action != "invite.code" || rows[0].Outcome != audit.Failed {
		t.Fatalf("audit = %+v", rows)
	}
}

func TestWhoMayInvite(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, id := g.as(t, "acme", "bo")
	invite := posted("address", "cy@acme.com", "role", "viewer")
	open, token := g.invite(t, ada, "dee@acme.com", "viewer")
	refused := func(c *http.Client, problem string) {
		t.Helper()
		g.want(t, c, "GET", invitesAt, "", http.StatusForbidden, problem)
		g.want(t, c, "POST", invitesAt, invite, http.StatusForbidden, problem)
		g.want(t, c, "POST", invitesAt+"/check", posted("address", "cy@acme.com"), http.StatusForbidden, problem)
		g.want(t, c, "POST", invitesAt+"/"+open+"/resend", "", http.StatusForbidden, problem)
		g.want(t, c, "DELETE", invitesAt+"/"+open, "", http.StatusForbidden, problem)
	}
	refused(bo, "permission_required")
	g.want(t, ada, "PUT", grantOf(id), `{"role":"manager"}`, http.StatusNoContent, "")
	refused(bo, "permission_required")
	res, out := g.do(t, nil, "POST", invitesAt, g.machine(t, "acme", "humagen:people:write"), invite)
	if res.StatusCode != http.StatusForbidden || out["code"] != "admin_required" {
		t.Fatalf("a machine = %d %v", res.StatusCode, out)
	}
	if res, out := g.do(t, nil, "POST", "/api/v1/me/invite/join", g.machine(t, "acme", "humagen:people:write"), posted("token", token)); res.StatusCode != http.StatusNotFound || out["code"] != "invite_over" {
		t.Fatalf("a machine joining = %d %v", res.StatusCode, out)
	}
	g.want(t, ada, "POST", invitesAt, posted("address", "nobody", "role", "viewer"), http.StatusBadRequest, "invalid_request")
	g.want(t, ada, "POST", invitesAt, posted("address", "cy@acme.com\r\nBcc: x@acme.com", "role", "viewer"), http.StatusBadRequest, "invalid_request")
	g.want(t, ada, "POST", invitesAt, posted("address", "cy@acme.com", "role", "root"), http.StatusBadRequest, "person_invalid")
	g.want(t, ada, "POST", invitesAt, posted("address", "cy@acme.com"), http.StatusBadRequest, "person_invalid")
	g.want(t, ada, "POST", invitesAt, posted("address", "Dee@acme.com", "role", "admin"), http.StatusConflict, "invite_open")

	// Another origin's page cannot press Join or invite with this browser.
	for path, body := range map[string]string{"/api/v1/me/invite/join": posted("token", token), invitesAt: invite} {
		req, _ := http.NewRequest("POST", g.srv.URL+path, strings.NewReader(body))
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		res, err := ada.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("%s from another site = %d", path, res.StatusCode)
		}
	}
	if list := g.want(t, ada, "GET", invitesAt, "", http.StatusOK, "")["invites"].([]any); len(list) != 1 {
		t.Fatalf("open = %v", list)
	}
}

func TestAnInviteStaysInItsWorkspace(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	id, token := g.invite(t, ada, "bo@acme.com", "viewer")
	far, farID := g.carrying(t, "globex", "bo", "bo@acme.com", true)
	for _, path := range []string{"/api/v1/me/invite", "/api/v1/me/invite/code", "/api/v1/me/invite/join"} {
		g.want(t, far, "POST", path, posted("token", token), http.StatusNotFound, "invite_over")
		g.want(t, far, "POST", path, posted("token", "nothing"), http.StatusNotFound, "invite_over")
	}
	// An admin of the other workspace does not see it, nor reach it.
	pol, err := auth.ParsePolicy("test", fixtureRoles+fmt.Sprintf("grant admin to subject %q\ngrant admin to subject %q", g.ada, farID))
	if err != nil {
		t.Fatal(err)
	}
	if g.authn.Verifier, err = auth.NewVerifier(t.Context(), auth.OIDCConfig{Issuer: g.iss.URL, ClientID: clientID, Audience: audience, TenantClaim: "org", Policy: pol}); err != nil {
		t.Fatal(err)
	}
	if list := g.want(t, far, "GET", invitesAt, "", http.StatusOK, "")["invites"].([]any); len(list) != 0 {
		t.Fatalf("globex reads %v", list)
	}
	g.want(t, far, "DELETE", invitesAt+"/"+id, "", http.StatusNotFound, "invite_over")
	g.want(t, far, "POST", invitesAt+"/"+id+"/resend", "", http.StatusNotFound, "invite_over")
	if rows := g.audited(t, "invite"); len(rows) != 1 {
		t.Fatalf("audit = %+v", rows)
	}
}

func TestAnInviteEnds(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, _ := g.carrying(t, "acme", "bo", "bo@acme.com", true)
	id, token := g.invite(t, ada, "bo@acme.com", "viewer")
	again := g.want(t, ada, "POST", invitesAt+"/"+id+"/resend", "", http.StatusOK, "")
	g.join(t, bo, token, "", http.StatusNotFound, "invite_over")
	g.want(t, ada, "DELETE", invitesAt+"/"+id, "", http.StatusNoContent, "")
	g.join(t, bo, tokenOf(t, again["link"].(string)), "", http.StatusNotFound, "invite_over")
	g.want(t, ada, "DELETE", invitesAt+"/"+id, "", http.StatusNotFound, "invite_over")
	g.want(t, ada, "POST", invitesAt+"/"+id+"/resend", "", http.StatusNotFound, "invite_over")
	recs, err := g.st.Load(t.Context(), "people.roles")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if strings.Contains(string(r.Value), "@") {
			t.Fatalf("an address outlives its invite: %s", r.Value)
		}
	}
	if rows := g.audited(t, "invite"); len(rows) != 3 || rows[0].Action != "invite.cancel" || rows[1].Action != "invite.resend" {
		t.Fatalf("audit = %+v", rows)
	}
}

func TestAnInviteOfAnAdminWhoIsNoneNow(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	ann, annID := g.as(t, "acme", "ann")
	bo, boID := g.carrying(t, "acme", "bo", "bo@acme.com", true)
	g.want(t, ada, "PUT", grantOf(annID), `{"role":"admin"}`, http.StatusNoContent, "")
	id, token := g.invite(t, ann, "bo@acme.com", "viewer")
	g.want(t, ada, "DELETE", grantOf(annID), "", http.StatusNoContent, "")
	// Bo is told what anyone with a dead link is.
	g.join(t, bo, token, "", http.StatusNotFound, "invite_over")
	if rows := g.audited(t, "invite"); rows[0].Action != "invite.join" || rows[0].Outcome != audit.Failed || rows[0].Actor != boID {
		t.Fatalf("audit = %+v", rows)
	}
	again := g.want(t, ada, "POST", invitesAt+"/"+id+"/resend", "", http.StatusOK, "")
	g.join(t, bo, tokenOf(t, again["link"].(string)), "", http.StatusNoContent, "")

	// Bo's role is not one an invite changes, nor gives back.
	_, token = g.invite(t, ada, "bo@acme.com", "admin")
	g.join(t, bo, token, "", http.StatusConflict, "invite_role_held")
	g.want(t, ada, "DELETE", grantOf(boID), "", http.StatusNoContent, "")
	g.join(t, bo, token, "", http.StatusForbidden, "invite_refused")
	g.want(t, bo, "POST", "/api/v1/me/invite", posted("token", token), http.StatusForbidden, "invite_refused")
	// An agent calling as them presses nothing.
	status, raw := g.asAgent(t, boID, "/api/v1/me/invite/join", posted("token", token))
	if status != http.StatusNotFound || !strings.Contains(raw, "invite_over") {
		t.Fatalf("an agent joining = %d %s", status, raw)
	}
}

// asAgent makes a call the way the platform does for an agent.
func (g *givenRoles) asAgent(t *testing.T, subject, path, body string) (int, string) {
	t.Helper()
	s := &Server{P: g.p, Authn: g.authn, Log: slog.New(slog.DiscardHandler)}
	who := auth.Principal{Subject: subject, Tenant: "acme", Kind: auth.User}.WithPolicy(g.authn.Verifier.Policy())
	status, raw := dispatch(t.Context(), s.Handler(), who, "POST", path, nil, strings.NewReader(body))
	return status, string(raw)
}

func TestJoiningAtOnceIsJoiningOnce(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	_, token := g.invite(t, ada, "bo@acme.com", "viewer")
	var all sync.WaitGroup
	got := make([]int, 6)
	for n := range got {
		c, _ := g.carrying(t, "acme", fmt.Sprint("bo", n), "bo@acme.com", true)
		all.Go(func() {
			res, err := c.Post(g.srv.URL+"/api/v1/me/invite/join", "application/json", strings.NewReader(posted("token", token)))
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			got[n] = res.StatusCode
		})
	}
	all.Wait()
	joined := 0
	for _, status := range got {
		switch status {
		case http.StatusNoContent:
			joined++
		case http.StatusNotFound:
		default:
			t.Fatalf("answers = %v", got)
		}
	}
	if joined != 1 {
		t.Fatalf("%d joined: %v", joined, got)
	}
}

func TestInvitesWhileTheStoreIsAwayLetNobodyIn(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	bo, _ := g.carrying(t, "acme", "bo", "bo@acme.com", true)
	_, token := g.invite(t, ada, "bo@acme.com", "viewer")
	g.away = true
	if res, _ := g.do(t, bo, "POST", "/api/v1/me/invite/join", "", posted("token", token)); res.StatusCode < 400 {
		t.Fatalf("joined while the store is away: %d", res.StatusCode)
	}
	g.away = false
	g.want(t, bo, "GET", "/api/v1/people", "", http.StatusForbidden, "permission_required")
	g.join(t, bo, token, "", http.StatusNoContent, "")
}

// Under any other sign-in there are no invites.
func TestNoInvitesWithoutPersonIDs(t *testing.T) {
	f := newFixture(t)
	c := f.signIn(t, "humagen-admins")
	for _, call := range [][3]string{{"GET", invitesAt, ""}, {"POST", invitesAt, posted("address", "bo@acme.com", "role", "viewer")}} {
		if res, out := f.do(t, c, call[0], call[1], "", call[2]); res.StatusCode != http.StatusForbidden || out["code"] != "forbidden" {
			t.Fatalf("%v = %d %v", call, res.StatusCode, out)
		}
	}
	if res, out := f.do(t, c, "POST", "/api/v1/me/invite", "", posted("token", "x.y")); res.StatusCode != http.StatusNotFound || out["code"] != "invite_over" {
		t.Fatalf("an invite's link = %d %v", res.StatusCode, out)
	}
}

func TestOneDomainsServerWarnsOfAnotherAddress(t *testing.T) {
	g := newGivenRoles(t)
	ada, _ := g.as(t, "acme", "ada")
	check := func(address string, blocked bool, domain any) {
		t.Helper()
		out := g.want(t, ada, "POST", invitesAt+"/check", posted("address", address), http.StatusOK, "")
		if out["blocked"] != blocked || out["domain"] != domain {
			t.Fatalf("%s = %v", address, out)
		}
	}
	// The issuer decides, and nobody can ask it.
	check("bo@example.com", false, nil)
	g.want(t, ada, "POST", invitesAt+"/check", posted("address", "nobody"), http.StatusBadRequest, "invalid_request")

	iap := newIAP(t, newIAPStandIn(t), "acme.com", nil)
	if iap.onlyDomain() != "acme.com" || iap.origin() != iapOrigin || iap.host() != "platform.example.com" {
		t.Fatalf("iap = %q %q %q", iap.onlyDomain(), iap.origin(), iap.host())
	}
	if newIAP(t, newIAPStandIn(t), "", nil).onlyDomain() != "" {
		t.Fatal("a server that names no domain says one")
	}
}

// Google does not say who has an address outside its own domains now.
func TestTheAddressIAPProves(t *testing.T) {
	s := newIAPStandIn(t)
	a := newIAP(t, s, "", nil)
	for name, c := range map[string]struct{ email, hd, want string }{
		"a Workspace account": {"Ada@acme.com", "acme.com", "ada@acme.com"},
		"a gmail.com account": {"ada@gmail.com", "", "ada@gmail.com"},
		"any other account":   {"ada@acme.com", "", ""},
	} {
		id, err := a.verified(iapRequest(s.sign(t, func(claims map[string]any) {
			claims["email"] = c.email
			delete(claims, "hd")
			if c.hd != "" {
				claims["hd"] = c.hd
			}
		})))
		if err != nil || id.address != c.want {
			t.Fatalf("%s proves %q, %v", name, id.address, err)
		}
	}
}

// exerciseInvites answers what the contract documents for invites.
func exerciseInvites(c *contract) {
	c.t.Helper()
	g := newGivenRoles(c.t)
	on := &contract{t: c.t, f: g.fixture, spec: c.spec, seen: c.seen}
	token := func(name, email string) string {
		c.t.Helper()
		secret, err := g.authn.signIns().startCLI(auth.Kept{Subject: name, Claims: map[string]any{"iss": g.iss.URL, "aud": clientID, "org": "acme", "name": name, "email": email, "email_verified": email != ""}}, time.Now())
		if err != nil {
			c.t.Fatal(err)
		}
		return cliTokenPrefix + strings.TrimPrefix(secret, cliTokenPrefix)
	}
	const (
		one, resend, check   = "/api/v1/invites/{invite}", "/api/v1/invites/{invite}/resend", "/api/v1/invites/check"
		show, sendCode, join = "/api/v1/me/invite", "/api/v1/me/invite/code", "/api/v1/me/invite/join"
		unknown              = `{"unknown_field":1}`
	)
	ada, bo := token("ada", ""), token("bo", "bo@acme.com")
	invite := func(address string) (id, link string) {
		c.t.Helper()
		made := on.call(ada, "POST", invitesAt, invitesAt, posted("address", address, "role", "viewer"), http.StatusCreated)
		return obj(made.field("invite"))["id"].(string), tokenOf(c.t, made.str("link"))
	}
	on.call(ada, "GET", invitesAt, invitesAt, "", http.StatusOK)
	_, link := invite("bo@acme.com")
	at := func(id string) string { return invitesAt + "/" + id }
	on.call(ada, "GET", invitesAt, invitesAt, "", http.StatusOK)
	on.call(ada, "POST", invitesAt, invitesAt, posted("address", "bo@acme.com", "role", "viewer"), http.StatusConflict)
	on.call(ada, "POST", check, check, posted("address", "bo@acme.com"), http.StatusOK)
	for path, method := range map[string]string{invitesAt: "POST", check: "POST", show: "POST", sendCode: "POST", join: "POST"} {
		on.call(ada, method, path, path, unknown, http.StatusBadRequest)
	}
	for _, path := range []string{show, sendCode, join} {
		on.call(bo, "POST", path, path, posted("token", "x.y"), http.StatusNotFound)
		on.call(ada, "POST", path, path, posted("token", link), http.StatusConflict)
	}
	on.call(bo, "POST", show, show, posted("token", link), http.StatusOK)
	on.call(bo, "POST", sendCode, sendCode, posted("token", link), http.StatusServiceUnavailable)
	m := g.mailing()
	on.call(bo, "POST", sendCode, sendCode, posted("token", link), http.StatusNoContent)
	m.code(c.t, "bo@acme.com")
	g.authn.MailInvites(nil)
	on.call(token("cy", ""), "POST", join, join, posted("token", link), http.StatusForbidden)
	on.call(bo, "POST", join, join, posted("token", link), http.StatusNoContent)

	id, link := invite("bo@acme.com")
	_, boID := g.as(c.t, "acme", "bo")
	on.call(ada, "DELETE", "/api/v1/role-grants/{person}", grantOf(boID), "", http.StatusNoContent)
	for _, path := range []string{show, sendCode} {
		on.call(bo, "POST", path, path, posted("token", link), http.StatusForbidden)
	}
	on.call(ada, "POST", resend, at(id)+"/resend", "", http.StatusOK)
	on.call(ada, "DELETE", one, at(id), "", http.StatusNoContent)
	on.call(ada, "DELETE", one, at(id), "", http.StatusNotFound)
	on.call(ada, "POST", resend, at(id)+"/resend", "", http.StatusNotFound)

	// Codes past the limit.
	g.mailing()
	made := on.call(ada, "POST", invitesAt, invitesAt, posted("address", "dee@acme.com", "role", "viewer"), http.StatusCreated)
	if made.field("emailed") != true {
		c.t.Fatalf("made = %s", made.raw)
	}
	_, link, err := g.p.People.RenewInvite(context.Background(), g.authn.Verifier.Policy(), "acme", g.ada, obj(made.field("invite"))["id"].(string), time.Now())
	if err != nil {
		c.t.Fatal(err)
	}
	dee := token("dee", "")
	for range mailedPerAddress - 1 {
		on.call(dee, "POST", sendCode, sendCode, posted("token", link), http.StatusNoContent)
	}
	on.call(dee, "POST", sendCode, sendCode, posted("token", link), http.StatusTooManyRequests)
}
