package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/sessionlinks"
	"github.com/urmzd/humagen/pkg/threads"
)

// An opaque link posted outside the console opens what it names for
// someone signed in who may read it, and is not found for anyone else, so
// it tells nobody whether what it names exists. Someone not signed in signs
// in first and comes back to it.
func TestAnOpaqueLinkOpensOnlyForSomeoneWhoMayReadIt(t *testing.T) {
	f := newFixture(t)
	owner := f.machineAs(t, "ana", "acme", operator...)
	stranger := f.machineAs(t, "bob", "acme", operator...)
	elsewhere := f.machineAs(t, "ana", "other", operator...)
	unprivileged := f.machineAs(t, "ana", "acme")
	id := "s_" + strings.Repeat("b", 32)
	if _, err := f.p.Threads.Create("acme", threads.Thread{ID: id, Channel: "general", Title: "Private", CreatedBy: "ana", Visibility: threads.Private, Default: "helper", Agents: []string{"helper"}, Session: &threads.SessionIdentity{Agent: "helper", Parent: "console://private"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	a := want(t, f, owner, "POST", "/api/sessions/"+id+"/alerts", `{"title":"Need a decision","priority":"normal"}`, http.StatusCreated)
	alertID := a["id"].(string)
	token := func(tenant string, kind sessionlinks.Kind, id string) string {
		t.Helper()
		tok, err := f.p.Links.Token(tenant, kind, id)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	session, alert := token("acme", sessionlinks.Session, id), token("acme", sessionlinks.Alert, alertID)
	missing := token("acme", sessionlinks.Session, "s_"+strings.Repeat("c", 32))
	tampered := []byte(session)
	tampered[len(tampered)/2] ^= 1
	noRedirects := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	open := func(who, path string) (int, string, string) {
		t.Helper()
		res, _ := f.do(t, noRedirects, "GET", path, who, "")
		return res.StatusCode, res.Header.Get("Location"), res.Header.Get("Cache-Control")
	}

	if code, to, cache := open(owner, "/go/session/"+session); code != http.StatusFound || to != "/sessions/"+id || cache != "no-store" {
		t.Fatalf("the owner's session link = %d to %q (cache %q)", code, to, cache)
	}
	if code, to, _ := open(owner, "/go/alert/"+alert); code != http.StatusFound || to != "/alerts?alert="+url.QueryEscape(alertID) {
		t.Fatalf("the owner's alert link = %d to %q", code, to)
	}
	for name, c := range map[string]struct{ who, path string }{
		"someone who may not read it":     {stranger, "/go/session/" + session},
		"another tenant":                  {elsewhere, "/go/session/" + session},
		"a session that is not there":     {owner, "/go/session/" + missing},
		"a tampered token":                {owner, "/go/session/" + string(tampered)},
		"an alert's token as a session's": {owner, "/go/session/" + alert},
		"a session's token as an alert's": {owner, "/go/alert/" + session},
		"the session's id":                {owner, "/go/session/" + id},
		"an alert, not readable":          {stranger, "/go/alert/" + alert},
	} {
		if code, to, _ := open(c.who, c.path); code != http.StatusNotFound || to != "" {
			t.Errorf("%s: %d to %q, want 404", name, code, to)
		}
	}
	if code, _, _ := open(unprivileged, "/go/session/"+session); code != http.StatusForbidden {
		t.Errorf("a caller without runs:read = %d, want 403", code)
	}
	// A browser signs in first and comes back; a script is told to sign in.
	res, _ := f.do(t, noRedirects, "GET", "/go/session/"+session, "", "", "Accept", "text/html,application/xhtml+xml")
	if to := res.Header.Get("Location"); res.StatusCode != http.StatusFound || to != "/auth/login?return_to="+url.QueryEscape("/go/session/"+session) {
		t.Errorf("a browser not signed in = %d to %q, want the sign-in", res.StatusCode, to)
	}
	if code, to, _ := open("", "/go/session/"+session); code != http.StatusUnauthorized || to != "" {
		t.Errorf("a script not signed in = %d to %q, want 401", code, to)
	}
	// An API route is never a page.
	if res, _ := f.do(t, noRedirects, "GET", "/api/threads/"+id, "", "", "Accept", "text/html"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an API route asked for HTML without a sign-in = %d, want 401", res.StatusCode)
	}
}
