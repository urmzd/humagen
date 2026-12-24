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
}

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
	return c, true
}

// back is the address of the command's own listener, answered with key.
func (c *cliRequest) back(key, value string) string {
	u := url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)), Path: "/callback",
		RawQuery: url.Values{key: {value}, "state": {c.State}}.Encode()}
	return u.String()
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
		ok(w, http.StatusOK, map[string]string{"sign_in": "browser"})
		return
	}
	host := ""
	if u, err := url.Parse(a.OAuth.RedirectURL); err == nil {
		host = u.Host
	}
	showCLIPage(w, http.StatusOK, cliPageData{Title: "Sign in to humagenctl", Host: host, Ask: true, Paste: c.Port == 0, Choices: a.choices()})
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
	showCLIPage(w, http.StatusOK, cliPageData{Title: "Opening sign-in", Onward: to})
}

// finishCLI ends a command's sign-in with a code for the person it verified.
func (a *Authn) finishCLI(w http.ResponseWriter, r *http.Request, kept auth.Kept, c *cliRequest) {
	code, err := a.signIns().offer(kept, c.Challenge, a.clock())
	if err != nil {
		a.cliProblem(w, r, c, "unavailable", "sign-in could not be recorded", http.StatusServiceUnavailable)
		return
	}
	if c.Port == 0 {
		showCLIPage(w, http.StatusOK, cliPageData{Title: "Paste this code into your terminal", Code: code})
		return
	}
	showCLIPage(w, http.StatusOK, cliPageData{Title: "Returning to your terminal", Onward: c.back("code", code)})
}

// cliProblem says why a command's sign-in did not finish: to the command when
// it listens, so it stops waiting, or else to the person.
func (a *Authn) cliProblem(w http.ResponseWriter, r *http.Request, c *cliRequest, code, text string, status int) {
	if c.Port == 0 {
		pageProblem(w, r, status, "sign_in_"+code, text)
		return
	}
	showCLIPage(w, status, cliPageData{Title: "Sign-in did not finish", Onward: c.back("error", code)})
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

// cliPageData is one of the pages a command's sign-in shows.
type cliPageData struct {
	Title string
	// Ask is the question, for a command here or, with Paste, elsewhere.
	Ask, Paste bool
	Host       string
	// Choices are the ways to sign in, when there are several.
	Choices []signInChoice
	// Links are the same for a browser that was sent to sign in.
	Links []signInLink
	// Code is what to paste in the terminal.
	Code string
	// Email asks for an address, or for the code sent to one.
	Email *emailPage
	// Onward is where the page goes by itself. It is a page and not a
	// redirect because a browser holds every redirect after a form to the
	// form-action of the page the form was on, which can name neither the
	// provider's own hops nor the command's port.
	Onward string
}

var cliPage = htmltemplate.Must(htmltemplate.New("cli").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
{{if .Onward}}<meta http-equiv="refresh" content="0;url={{.Onward}}">
{{end}}<title>{{.Title}}</title>
<style>
:root { color-scheme: light dark; }
body { font: 16px/1.5 system-ui, sans-serif; max-width: 32rem; margin: 15vh auto 0; padding: 0 1.25rem; }
h1 { font-size: 1.375rem; line-height: 1.3; margin: 0 0 .75rem; }
button, .way { box-sizing: border-box; font: inherit; font-weight: 600; margin: .5rem 0 1rem; padding: .6rem 1.1rem; border: 0; border-radius: 8px; background: CanvasText; color: Canvas; cursor: pointer; }
button[name], .way { display: block; width: 100%; max-width: 20rem; margin: .5rem 0; text-align: center; text-decoration: none; }
button[name]:not(:first-of-type), .way:not(:first-of-type) { background: Canvas; color: CanvasText; box-shadow: inset 0 0 0 1px GrayText; }
form { margin-bottom: 1rem; }
label { display: block; font-weight: 600; }
input { box-sizing: border-box; display: block; width: 100%; max-width: 20rem; margin: .25rem 0 .75rem; padding: .6rem .75rem; border: 1px solid GrayText; border-radius: 8px; background: Canvas; color: CanvasText; font: inherit; }
input[name=code] { font-variant-numeric: tabular-nums; letter-spacing: .1em; }
.plain { margin: 0; padding: 0; background: none; color: LinkText; font-weight: 400; text-decoration: underline; }
[role=alert] { padding: .6rem .75rem; border: 1px solid; border-radius: 8px; }
code { display: block; margin: 1rem 0; padding: .75rem 1rem; border: 1px solid; border-radius: 8px; font: 14px/1.5 ui-monospace, monospace; overflow-wrap: anywhere; user-select: all; }
small { opacity: .75; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
{{if .Ask}}<p>{{if .Paste}}humagenctl on another computer{{else}}humagenctl on this computer{{end}} asks to sign in to <strong>{{.Host}}</strong> as you. It can then do what you can do there, for up to 24 hours.</p>
<form method="post">{{range .Choices}}<button type="submit" name="provider" value="{{.ID}}">Continue with {{.Name}}</button>
{{else}}<button type="submit">Continue</button>{{end}}</form>
<small>If you did not just run humagenctl login{{if .Paste}} yourself{{end}}, close this page.</small>
{{else if .Links}}{{range .Links}}<a class="way" href="{{.To}}">Continue with {{.Name}}</a>
{{end}}{{else if .Email}}{{with .Email}}{{if .Problem}}<p role="alert">{{.Problem}}</p>
{{end}}{{if .To}}<p>If <strong>{{.To}}</strong> may sign in here, a code is on its way there.</p>
<form method="post" action="/auth/email/code"><label for="code">Code</label><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="16" required autofocus><button type="submit">Continue</button></form>
<form method="post" action="/auth/email"><input type="hidden" name="address" value="{{.To}}"><button type="submit" class="plain">Send another code</button></form>
<p><a href="/auth/email?another=address">Use another address</a></p>
{{else}}<form method="post" action="/auth/email"><label for="address">Email address</label><input id="address" name="address" type="email" autocomplete="email" maxlength="254" value="{{.Typed}}" required autofocus><button type="submit">Send Code</button></form>
{{end}}{{end}}{{else if .Code}}<code>{{.Code}}</code>
<small>It works once, for 5 minutes, in the terminal where you ran humagenctl login. Give it to nobody: it signs them in as you.</small>
{{else}}<p><a href="{{.Onward}}">Continue</a> if this page does not move on.</p>
{{end}}</body>
</html>
`))

func showCLIPage(w http.ResponseWriter, status int, d cliPageData) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = cliPage.Execute(w, d)
}
