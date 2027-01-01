package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

// A deployment signs people in with its own OpenID Connect issuer, and may
// offer Google, GitHub, Slack and a code by email beside it (auth.Provider,
// signin_email.go). The issuer stays the
// main way in: it alone issues machine tokens, and it alone can say that a
// person authenticated just now.
//
// Two sign-ins are two people until the person says otherwise. They do that
// signed in with the main way, by signing in there afresh and then with the
// one to add (linkSignIn). An address the two have in common links nothing:
// whoever controls an account with your address at one provider is not you.

const (
	// mainSignIn is what the server's own issuer is called in an address.
	mainSignIn = "sso"
	// otherSignInTime bounds what a provider is asked after a code comes back.
	otherSignInTime = 20 * time.Second
)

// otherSignIn is a way to sign in beside the server's own issuer.
type otherSignIn struct {
	*auth.Provider
	oauth *oauth2.Config
	// email, when set, is a code this server sends and checks itself, with
	// no provider to go to and no oauth.
	email *emailSignIn
}

// signInChoice is a way to sign in, as a person picks it.
type signInChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NameMainSignIn says what the server's own issuer is called on the sign-in
// page. Empty reads it off the issuer's address.
func (a *Authn) NameMainSignIn(name string) { a.mainName = strings.TrimSpace(name) }

// OfferSignIn adds a way to sign in beside the server's own issuer. Call it
// before the server serves.
func (a *Authn) OfferSignIn(p *auth.Provider, clientSecret string) error {
	if err := a.offerable(p); err != nil {
		return err
	}
	if clientSecret == "" {
		return fmt.Errorf("httpapi: %s sign-in needs a client secret", p.Name)
	}
	a.also = append(a.also, &otherSignIn{Provider: p, oauth: &oauth2.Config{
		ClientID: p.ClientID, ClientSecret: clientSecret, Endpoint: p.Endpoint, Scopes: p.Scopes,
		RedirectURL: a.OAuth.RedirectURL + "/" + p.ID,
	}})
	return nil
}

// offerable reports why p cannot be offered beside the server's own issuer.
func (a *Authn) offerable(p *auth.Provider) error {
	switch {
	case a.Verifier == nil || a.OAuth == nil:
		return errors.New("httpapi: another way to sign in needs the server's own OpenID Connect issuer beside it")
	case a.Verifier.Tenant() == "":
		return fmt.Errorf("httpapi: %s says nothing of a person's tenant, so it needs one tenant for every caller and not a tenant claim", p.Name)
	case p.Issuer == a.Verifier.Issuer() || p.ID == mainSignIn || a.other(p.ID) != nil:
		return fmt.Errorf("httpapi: %s signs people in to this server already", p.Name)
	}
	return nil
}

// other is the way to sign in that id names, or nil for the server's own.
func (a *Authn) other(id string) *otherSignIn {
	for _, p := range a.also {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// with sets which way l signs in, and reports whether the server offers it.
func (a *Authn) with(l *login, id string) bool {
	if id == "" || id == mainSignIn {
		return true
	}
	if a.other(id) == nil {
		return false
	}
	l.Provider = id
	return true
}

// mainSignInName is what a person reads for the server's own issuer.
func (a *Authn) mainSignInName() string {
	if a.mainName != "" {
		return a.mainName
	}
	host := ""
	if a.Verifier != nil {
		if u, err := url.Parse(a.Verifier.Issuer()); err == nil {
			host = u.Hostname()
		}
	}
	for suffix, name := range map[string]string{
		"accounts.google.com": "Google", ".okta.com": "Okta", ".oktapreview.com": "Okta", ".okta-emea.com": "Okta",
		"login.microsoftonline.com": "Microsoft",
	} {
		if strings.HasSuffix(host, suffix) {
			return name
		}
	}
	return "SSO"
}

// choices are the ways to sign in, the server's own first, or none when it
// is the only one and there is nothing to choose.
func (a *Authn) choices() []signInChoice {
	if len(a.also) == 0 {
		return nil
	}
	out := []signInChoice{{ID: mainSignIn, Name: a.mainSignInName()}}
	for _, p := range a.also {
		out = append(out, signInChoice{ID: p.ID, Name: p.Name})
	}
	return out
}

// handleChoices lists the ways to sign in for a page that offers them to
// someone signed out. Under development or a proxy's sign-in there are none.
func (a *Authn) handleChoices(w http.ResponseWriter, _ *http.Request) {
	out := a.choices()
	if out == nil {
		out = []signInChoice{}
	}
	ok(w, http.StatusOK, map[string]any{"providers": out})
}

// chooseSignIn asks a browser that was sent straight to sign-in, such as by a
// session's link, which way to sign in.
func (a *Authn) chooseSignIn(w http.ResponseWriter, returnTo string) {
	d := signInPage{Title: "Sign in"}
	for _, c := range a.choices() {
		d.Links = append(d.Links, signInLink{Name: c.Name, To: "/auth/login?" + url.Values{"provider": {c.ID}, "return_to": {returnTo}}.Encode()})
	}
	a.showSignInPage(w, http.StatusOK, d)
}

type signInLink struct{ Name, To string }

// recall is the person a session or a sign-in kept, by whichever way they
// signed in. One the server no longer offers signs nobody in.
func (a *Authn) recall(k auth.Kept) (identity, error) {
	if a.Verifier == nil {
		return identity{}, auth.ErrUnauthenticated
	}
	for _, p := range a.also {
		if p.Made(k) {
			who, err := p.Recall(k, a.Verifier.Tenant(), a.Verifier.Policy())
			// A provider gives no address it has not verified (auth.Provider).
			address, _ := auth.Mailbox(who.Email)
			return identity{Principal: who, issuer: p.Issuer, subject: k.Subject, address: address}, err
		}
	}
	who, err := a.Verifier.Recall(k)
	return identity{Principal: who, address: a.Verifier.ProvenAddress(k)}, err
}

// itself is an identity that is the Principal's own subject.
func itself(who auth.Principal, err error) (identity, error) {
	return identity{Principal: who}, err
}

// signedInWithMain reports whether the browser's session was made by the
// server's own issuer.
func (a *Authn) signedInWithMain(r *http.Request) bool {
	who, err := a.verified(r)
	return err == nil && who.Kind == auth.User && who.issuer == ""
}

// linkRequest is a sign-in being added to a person's own. Session is the key
// of the session it was started from (keyOf), never its cookie.
type linkRequest struct {
	Session  string `json:"session"`
	Provider string `json:"provider"`
}

// How adding a sign-in ended, as the console's address says it.
const (
	linkAdded       = "added"
	linkRefused     = "refused"
	linkUnverified  = "unverified"
	linkStale       = "stale"
	linkOutsider    = "outsider"
	linkTaken       = "taken"
	linkElsewhere   = "elsewhere"
	linkOtherPerson = "account"
	linkUnavailable = "unavailable"
)

// linkRefusals say why a sign-in was not added, to a caller with no console
// to show it.
var linkRefusals = map[string]string{
	linkRefused:     "the provider refused the sign-in",
	linkUnverified:  "the sign-in could not be verified",
	linkStale:       "Google did not verify a fresh sign-in, so sign out of Google first",
	linkOutsider:    "that account may not sign in here",
	linkTaken:       "that account signs in somebody else here",
	linkElsewhere:   "the session this started from is required",
	linkOtherPerson: "use the account you are signed in with",
}

// linkEnded takes the browser back to the person's settings, which say how
// adding a sign-in ended.
func (a *Authn) linkEnded(w http.ResponseWriter, r *http.Request, end string) {
	if a.console && strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, "/settings/profile?sign_in="+url.QueryEscape(end), http.StatusSeeOther)
		return
	}
	switch end {
	case linkAdded:
		w.WriteHeader(http.StatusNoContent)
	case linkUnavailable:
		pageProblem(w, r, http.StatusServiceUnavailable, "sign_in_unavailable", "the sign-in could not be added, try again")
	default:
		pageProblem(w, r, http.StatusForbidden, "sign_in_not_added", linkRefusals[end])
	}
}

// continueLink takes adding a sign-in one step on. The person has just signed
// in afresh with the server's own issuer, and is sent to the one to add; or
// they are back from that one, and it becomes theirs. At both steps the
// browser still holds the session it started from.
func (a *Authn) continueLink(w http.ResponseWriter, r *http.Request, who identity, kept auth.Kept, l login) {
	c, err := r.Cookie(a.cookieName("humagen_session"))
	if session, ok := keyOf(valueOf(c, err)); !ok || subtle.ConstantTimeCompare([]byte(session), []byte(l.Link.Session)) != 1 {
		a.linkEnded(w, r, linkElsewhere)
		return
	}
	current, err := a.verified(r)
	if err != nil || current.Kind != auth.User || current.issuer != "" {
		a.linkEnded(w, r, linkElsewhere)
		return
	}
	adding := a.other(l.Link.Provider)
	if adding == nil || l.Provider != "" && l.Provider != l.Link.Provider {
		a.linkEnded(w, r, linkUnverified)
		return
	}
	if l.Provider == "" {
		if who.Kind != auth.User || who.Subject != current.Subject || who.Tenant != current.Tenant {
			a.linkEnded(w, r, linkOtherPerson)
			return
		}
		to, err := a.loginURL(w, login{Provider: l.Link.Provider, Link: l.Link})
		if err != nil {
			a.linkEnded(w, r, linkUnavailable)
			return
		}
		// A page and not a redirect: this answers the form on the first
		// provider's page, whose form-action need not allow the second.
		a.showSignInPage(w, http.StatusOK, signInPage{Title: "Opening " + adding.Name, Onward: htmltemplate.URL(to)})
		return
	}
	person, err := a.bindPerson(r.Context(), current)
	if err != nil {
		a.linkEnded(w, r, linkElsewhere)
		return
	}
	err = a.audited(person, "sign_in.add", adding.ID, "GET /auth/callback/{provider}", func() error {
		return a.primary.store.LinkSignIn(r.Context(), person.Tenant, person.Subject, adding.Issuer, kept.Subject, adding.Account(kept), a.clock(), func(id string) bool {
			// Roles that cannot be read are something to lose.
			roles, err := a.primary.store.RolesOf(r.Context(), person.Policy(), person.Tenant, id)
			return err != nil || len(roles) > 0
		})
	})
	switch {
	case err == nil:
		a.linkEnded(w, r, linkAdded)
	case errors.Is(err, people.ErrSignInTaken), errors.Is(err, people.ErrSignInAdded), errors.Is(err, people.ErrDisabled):
		a.linkEnded(w, r, linkTaken)
	default:
		a.linkEnded(w, r, linkUnavailable)
	}
}

// audited does one change to a person's sign-ins, on the record.
func (a *Authn) audited(who auth.Principal, action, provider, route string, do func() error) error {
	if a.record == nil {
		return do()
	}
	return a.record(who, audit.Change{Action: action, Resource: "sign_in", ID: provider, Subject: who.Subject, Route: route, Rule: "authenticated"}, do)
}

// recordAudit does a change between the record of its start and of its end. A
// change whose start cannot be recorded is not made.
func (s *Server) recordAudit(who auth.Principal, change audit.Change, do func() error) error {
	attempt, err := s.P.BeginAudit(who, change)
	if err != nil {
		return err
	}
	err = do()
	if completion := attempt.Finish(err); completion != nil {
		s.P.LogAuditCompletionFailure(completion)
	}
	return err
}

// ownSignIn is one of the ways to sign in, as the signed-in person has it.
type ownSignIn struct {
	signInChoice
	// Main is the server's own issuer, which every person signs in with
	// first. It is never added nor removed.
	Main bool `json:"main"`
	// Current is the one this browser's session was made with.
	Current bool `json:"current"`
	Added   bool `json:"added"`
	// Account is what the person is called there.
	Account string     `json:"account,omitempty"`
	AddedAt *time.Time `json:"added_at,omitempty"`
}

// ownSignIns answers GET /api/v1/me/sign-ins.
func (s *Server) ownSignIns(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	out := []ownSignIn{}
	if s.linksSignIns(r, who) {
		current, err := s.Authn.verified(r)
		if err != nil {
			s.problem(w, err)
			return
		}
		linked, err := s.Authn.primary.store.LinkedSignIns(r.Context(), who.Tenant, who.Subject)
		if err != nil {
			s.problem(w, err)
			return
		}
		out = append(out, ownSignIn{signInChoice: signInChoice{mainSignIn, s.Authn.mainSignInName()}, Main: true, Current: current.issuer == "", Added: current.issuer == ""})
		for _, p := range s.Authn.also {
			own := ownSignIn{signInChoice: signInChoice{p.ID, p.Name}, Current: current.issuer == p.Issuer}
			for _, l := range linked {
				if l.Issuer == p.Issuer {
					// A person who has added one came in by the main way.
					own.Added, own.Account, own.AddedAt, out[0].Added = true, l.Account, &l.Added, true
				}
			}
			out = append(out, own)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, http.StatusOK, map[string]any{"sign_ins": out})
}

// linksSignIns reports whether the caller is a person in their own browser on
// a server that offers more than one way to sign in.
func (s *Server) linksSignIns(r *http.Request, who auth.Principal) bool {
	return s.Authn != nil && s.Authn.primary != nil && len(s.Authn.also) > 0 && s.browserCall(r) && who.Kind == auth.User
}

// addSignIn answers POST /api/v1/me/sign-ins/{provider} with where the
// browser goes to add it: a fresh sign-in with the server's own issuer.
func (s *Server) addSignIn(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if !s.linksSignIns(r, who) || s.Authn.other(r.PathValue("provider")) == nil {
		fail(w, http.StatusNotFound, "this server offers no such sign-in to add")
		return
	}
	if !s.Authn.signedInWithMain(r) {
		failCode(w, http.StatusForbidden, "main_sign_in_required", "Sign in with "+s.Authn.mainSignInName()+" to add another way to sign in.")
		return
	}
	c, err := r.Cookie(s.Authn.cookieName("humagen_session"))
	session, found := keyOf(valueOf(c, err))
	if !found {
		s.problem(w, auth.ErrForbidden)
		return
	}
	to, err := s.Authn.loginURL(w, login{Link: &linkRequest{Session: session, Provider: r.PathValue("provider")}})
	if err != nil {
		failCode(w, http.StatusServiceUnavailable, "sign_in_unavailable", "sign-in is unavailable, try again")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, http.StatusOK, map[string]string{"url": to})
}

// removeSignIn answers DELETE /api/v1/me/sign-ins/{provider}.
func (s *Server) removeSignIn(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if !s.linksSignIns(r, who) || s.Authn.other(r.PathValue("provider")) == nil {
		fail(w, http.StatusNotFound, "this server offers no such sign-in")
		return
	}
	p := s.Authn.other(r.PathValue("provider"))
	current, err := s.Authn.verified(r)
	if err != nil {
		s.problem(w, err)
		return
	}
	if current.issuer == p.Issuer {
		failCode(w, http.StatusConflict, "sign_in_in_use", "You are signed in with "+p.Name+". Sign in another way to remove it.")
		return
	}
	err = s.Authn.audited(who, "sign_in.remove", p.ID, "DELETE /api/v1/me/sign-ins/{provider}", func() error {
		return s.Authn.primary.store.UnlinkSignIn(context.WithoutCancel(r.Context()), who.Tenant, who.Subject, p.Issuer)
	})
	if errors.Is(err, state.ErrNotFound) {
		fail(w, http.StatusNotFound, "you have not added "+p.Name)
		return
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
