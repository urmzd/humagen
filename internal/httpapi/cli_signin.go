package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	htmltemplate "html/template"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

// A person signs humagenctl in through this server's own sign-in, not
// through the identity provider's: the provider's access tokens never sign a
// person in (Authn.verified), and one provider's is a JWT where another's is
// opaque. The command makes a PKCE pair and opens GET /auth/cli. The person
// says yes there, signs in as they do for the console, and the callback gives
// the command a code that is good once, for a few minutes, and only with the
// verifier the command never sent through the browser. POST /auth/cli/token
// trades it for a token that names a session kept here, so it holds the roles
// the policy grants now, ends when the person is disabled, and can be revoked.
//
// The Humagen apps (apps/apple, apps/android) sign in the same way. They name
// themselves with app=1 in place of a port, and the code goes to the one link
// they open at. Another app may claim that link, so, as with a port, a code is
// worth nothing without the verifier.

const (
	// cliTokenPrefix starts every token humagenctl holds, so one is told
	// from an identity provider's token before anything is read, and by a
	// scanner that finds one where it should not be.
	cliTokenPrefix = "humagen_cli_"
	// cliCodeTTL is how long the code a sign-in ends with may be traded: long
	// enough to copy it to another machine's terminal.
	cliCodeTTL = 5 * time.Minute
	// maxCLIToken bounds the body of POST /auth/cli/token.
	maxCLIToken = 4 << 10
	// appLink is where a sign-in the Humagen app asked for ends. It is fixed,
	// so no address in a request says where a code goes.
	appLink = "humagen://signed-in"
)

var (
	// cliChallenge is an S256 challenge: a SHA-256 in base64url.
	cliChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	cliState     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// cliRequest is what humagenctl asks for in the address it opens.
type cliRequest struct {
	Challenge string `json:"challenge"`
	State     string `json:"state"`
	// Port is where the command listens on this browser's loopback. Zero
	// is a command on another machine: the code is shown for the person to
	// paste.
	Port int `json:"port,omitempty"`
	// App is the Humagen app on this browser's device, which listens on no
	// port: it is opened at appLink.
	App bool `json:"app,omitempty"`
}

// waits says something on this browser's device takes the answer.
func (c *cliRequest) waits() bool { return c.App || c.Port != 0 }

// readCLIRequest reads the request an address makes. The command names a port
// and never an address, so a code goes to this browser's machine or nowhere.
func readCLIRequest(q url.Values) (*cliRequest, bool) {
	c := &cliRequest{Challenge: q.Get("challenge"), State: q.Get("state")}
	if !cliChallenge.MatchString(c.Challenge) || !cliState.MatchString(c.State) {
		return nil, false
	}
	if q.Has("port") {
		port, err := strconv.Atoi(q.Get("port"))
		if err != nil || port < 1024 || port > 65535 {
			return nil, false
		}
		c.Port = port
	}
	if q.Has("app") {
		if q.Get("app") != "1" || c.Port != 0 {
			return nil, false
		}
		c.App = true
	}
	return c, true
}

// back is the address of whatever waits for the sign-in, answered with key.
// The page that links to it lets a template write no scheme but the web's,
// so this says the address is this server's own.
func (c *cliRequest) back(key, value string) htmltemplate.URL {
	answer := url.Values{key: {value}, "state": {c.State}}.Encode()
	if c.App {
		return htmltemplate.URL(appLink + "?" + answer)
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)), Path: "/callback", RawQuery: answer}
	return htmltemplate.URL(u.String())
}

// cliRequested is the request r makes, or nil once it is answered that this
// server, or this address, cannot sign a command in.
func (a *Authn) cliRequested(w http.ResponseWriter, r *http.Request) *cliRequest {
	switch {
	case a.Dev != nil:
		pageProblem(w, r, http.StatusBadRequest, "cli_sign_in_unsupported", "this server asks nobody to sign in, so its API takes no token")
	case a.proxy != nil:
		pageProblem(w, r, http.StatusBadRequest, "cli_sign_in_unsupported", a.proxy.name+" signs people in to this server, so its API takes no token")
	default:
		if c, ok := readCLIRequest(r.URL.Query()); ok {
			return c
		}
		pageProblem(w, r, http.StatusBadRequest, "cli_sign_in_invalid", "this link is not from humagenctl login; run it again")
	}
	return nil
}

// handleCLI asks the person whether a command may sign in as them. Nothing
// goes on until they say so: with a provider that remembers them, a link alone
// would otherwise hand their access to whatever listens on that port. A
// request that does not ask for a page is the command checking, before it
// opens a browser, that this server can do this.
func (a *Authn) handleCLI(w http.ResponseWriter, r *http.Request) {
	c := a.cliRequested(w, r)
	if c == nil {
		return
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		answer := map[string]string{"sign_in": "browser"}
		if c.App {
			// A server from before the apps reads over app=1 and would end on
			// a code to paste. This tells the app that this one comes back.
			answer["returns"] = "app"
		}
		ok(w, http.StatusOK, answer)
		return
	}
	host := ""
	if u, err := url.Parse(a.OAuth.RedirectURL); err == nil {
		host = u.Host
	}
	title := "Sign in to humagenctl"
	if c.App {
		title = "Sign in to the Humagen app"
	}
	a.showSignInPage(w, http.StatusOK, signInPage{Title: title, Host: host, Ask: true, App: c.App, Paste: !c.waits(), Choices: a.choices()})
}

// handleCLIApprove starts the sign-in a person said yes to. Only a form on
// this site posts here (http.CrossOriginProtection).
func (a *Authn) handleCLIApprove(w http.ResponseWriter, r *http.Request) {
	c := a.cliRequested(w, r)
	if c == nil {
		return
	}
	l := login{CLI: c}
	r.Body = http.MaxBytesReader(w, r.Body, maxCLIToken)
	if !a.with(&l, r.PostFormValue("provider")) {
		pageProblem(w, r, http.StatusBadRequest, "sign_in_provider_unknown", "this server does not sign people in that way")
		return
	}
	to, err := a.loginURL(w, l)
	if err != nil {
		pageProblem(w, r, http.StatusServiceUnavailable, "sign_in_unavailable", "sign-in is unavailable, try again")
		return
	}
	a.showSignInPage(w, http.StatusOK, signInPage{Title: "Opening sign-in", Onward: htmltemplate.URL(to)})
}

// finishCLI ends a command's sign-in with a code for the person it verified.
func (a *Authn) finishCLI(w http.ResponseWriter, r *http.Request, kept auth.Kept, c *cliRequest) {
	code, err := a.signIns().offer(kept, c.Challenge, a.clock())
	if err != nil {
		a.cliProblem(w, r, c, "unavailable", "sign-in could not be recorded", http.StatusServiceUnavailable)
		return
	}
	if !c.waits() {
		a.showSignInPage(w, http.StatusOK, signInPage{Title: "Paste this code into your terminal", Code: code})
		return
	}
	title := "Returning to your terminal"
	if c.App {
		title = "Returning to the app"
	}
	a.showSignInPage(w, http.StatusOK, signInPage{Title: title, Onward: c.back("code", code)})
}

// cliProblem says why a command's sign-in did not finish: to the command when
// it listens, so it stops waiting, or else to the person.
func (a *Authn) cliProblem(w http.ResponseWriter, r *http.Request, c *cliRequest, code, text string, status int) {
	if !c.waits() {
		pageProblem(w, r, status, "sign_in_"+code, text)
		return
	}
	a.showSignInPage(w, status, signInPage{Title: "Sign-in did not finish", Onward: c.back("error", code)})
}

// cliToken trades a sign-in's code, once, for the token humagenctl keeps.
func (s *Server) cliToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCLIToken))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "send code and code_verifier as JSON")
		return
	}
	who, token, ends, err := s.Authn.redeemCLI(r.Context(), in.Code, in.Verifier)
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		failCode(w, http.StatusBadRequest, "cli_code_invalid", "that code is wrong, expired or already used; run humagenctl login again")
		return
	case err != nil:
		s.Log.Error("httpapi: a humagenctl sign-in could not be recorded", "error", err)
		failCode(w, http.StatusServiceUnavailable, "sign_in_unavailable", "sign-in could not be recorded, try again")
		return
	}
	s.Log.Info("httpapi: signed humagenctl in", "subject", who.Subject, "tenant", who.Tenant)
	ok(w, http.StatusOK, map[string]any{"token": token, "expires_at": ends.UTC().Format(time.RFC3339)})
}

func (a *Authn) redeemCLI(ctx context.Context, code, verifier string) (auth.Principal, string, time.Time, error) {
	none := func(err error) (auth.Principal, string, time.Time, error) {
		return auth.Principal{}, "", time.Time{}, err
	}
	// Under development or a proxy's sign-in nobody was given a code.
	if a.Verifier == nil {
		return none(auth.ErrUnauthenticated)
	}
	now := a.clock()
	kept, err := a.signIns().redeem(code, verifier, now)
	if err != nil {
		return none(err)
	}
	verified, err := a.recall(kept)
	if err != nil {
		return none(err)
	}
	who, err := a.bindPerson(ctx, verified)
	if errors.Is(err, people.ErrDisabled) {
		return none(auth.ErrUnauthenticated)
	} else if err != nil {
		return none(err)
	}
	secret, err := a.signIns().startCLI(kept, now)
	if err != nil {
		return none(err)
	}
	return who, cliTokenPrefix + secret, now.Add(sessionMost), nil
}

// cliSecret is the session a request's bearer names, when it is a token this
// server gave humagenctl.
func cliSecret(r *http.Request) (string, bool) {
	return strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "+cliTokenPrefix)
}

// cliGrant is a sign-in a command has yet to collect: who it verified, and
// the challenge the command's verifier must answer.
type cliGrant struct {
	Who       auth.Kept `json:"who"`
	Challenge string    `json:"challenge"`
	Expires   time.Time `json:"expires"`
}

const (
	cliSessionsNamespace = "cli_sessions"
	cliCodesNamespace    = "cli_codes"
)

// offer keeps a verified sign-in for the command that asked, and returns the
// code that collects it.
func (s *signIns) offer(who auth.Kept, challenge string, now time.Time) (string, error) {
	code := newSecret(now)
	key, _ := keyOf(code)
	b := s.codes.Batch()
	b.Create(signInTenant, key, cliGrant{Who: who, Challenge: challenge, Expires: now.Add(cliCodeTTL)})
	if err := b.Commit(); err != nil {
		return "", err
	}
	s.maybeSweep(now)
	return code, nil
}

// redeem takes the sign-in a code names, once: a wrong verifier spends the
// code too, so whoever read it from the browser gets no second try.
func (s *signIns) redeem(code, verifier string, now time.Time) (auth.Kept, error) {
	key, ok := keyOf(code)
	if !ok || verifier == "" {
		return auth.Kept{}, auth.ErrUnauthenticated
	}
	it, err := s.codes.Lookup(signInTenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return auth.Kept{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.Kept{}, err
	}
	b := s.codes.Batch()
	b.DeleteAt(signInTenant, key, it.Version)
	if err := b.Commit(); errors.Is(err, state.ErrConflict) {
		return auth.Kept{}, auth.ErrUnauthenticated
	} else if err != nil {
		return auth.Kept{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	answer := base64.RawURLEncoding.EncodeToString(sum[:])
	if now.After(it.Value.Expires) || subtle.ConstantTimeCompare([]byte(answer), []byte(it.Value.Challenge)) != 1 {
		return auth.Kept{}, auth.ErrUnauthenticated
	}
	return it.Value.Who, nil
}

// A command's sessions live as long as a browser's, in a namespace of their
// own, so a cookie is never a token nor a token a cookie.
func (s *signIns) startCLI(who auth.Kept, now time.Time) (string, error) {
	return s.startIn(s.commands, who, now)
}

func (s *signIns) cliSession(secret string, now time.Time) (keptSession, error) {
	return s.sessionIn(s.commands, secret, now)
}

func (s *signIns) endCLI(secret string) error { return s.endIn(s.commands, secret) }
