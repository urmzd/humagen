package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/state"
)

// A person can sign in with a code this server sends to their address, where
// the operator says whose addresses count (auth.Email). It goes through the
// same sign-in as the other ways: GET /auth/login records it and holds it in a
// cookie, and /auth/email stands where a provider's page would.
//
//   - A code is good in the browser that asked for it and nowhere else, so one
//     read off a screen or out of a mailbox signs nobody in elsewhere.
//   - Whoever asks is told the same whether an address may sign in or not, and
//     as fast: the mail goes out after the answer.
//   - The store holds a code's digest under the cookie's secret, which the
//     store does not have, so whoever reads the store learns no code.

const (
	emailPath = "/auth/email"
	// emailCodeDigits is a code's length. With emailTries and mailedPerAddress
	// a guesser gets 25 tries an hour at one in 100 million.
	emailCodeDigits = 8
	// emailTries is how often a code may be typed wrong.
	emailTries = 5
	// emailSignInMost bounds a sign-in by email, however many codes it asks
	// for. Each code is good for loginTTL.
	emailSignInMost = time.Hour
	// maxEmailForm bounds the body of a posted address or code.
	maxEmailForm = 4 << 10
	// emailSendTime bounds the sending of one code.
	emailSendTime = 30 * time.Second

	mailedNamespace = "email_codes"
	// mailedWindow is what the two limits below are counted over.
	mailedWindow = time.Hour
	// mailedPerAddress is how many codes one mailbox is asked for.
	mailedPerAddress = 5
	// mailedInAll is how many codes this deployment sends. Anyone may ask for
	// one, so it is what an abuser can make the operator's relay send.
	mailedInAll = 300
)

// emailSignIn is what sends the codes, and whose they may be.
type emailSignIn struct {
	*auth.Email
	sender notifications.EmailSender
}

// sentCode is the code a sign-in waits for.
type sentCode struct {
	Address string `json:"address"`
	Digest  string `json:"digest"`
	// Tries is how many codes were typed for it.
	Tries int `json:"tries,omitempty"`
}

// emailPage is the form a sign-in by email is at: for the code sent To an
// address, or for the address.
type emailPage struct {
	To, Typed, Problem string
	// Other is where the other ways to sign in are.
	Other string
}

// OfferEmail adds sign-in with a code sent through sender. Call it before the
// server serves.
func (a *Authn) OfferEmail(e *auth.Email, sender notifications.EmailSender) error {
	if err := a.offerable(e.Provider); err != nil {
		return err
	}
	if sender == nil {
		return errors.New("httpapi: email sign-in needs a mail relay to send its codes")
	}
	a.also = append(a.also, &otherSignIn{Provider: e.Provider, email: &emailSignIn{Email: e, sender: sender}})
	return nil
}

func (a *Authn) logger() *slog.Logger {
	if a.log != nil {
		return a.log
	}
	return slog.Default()
}

// waitingEmail is the sign-in by email this browser is at, with its secret,
// or false once r is answered that there is none.
func (a *Authn) waitingEmail(w http.ResponseWriter, r *http.Request) (*emailSignIn, string, login, bool) {
	none := func() (*emailSignIn, string, login, bool) { return nil, "", login{}, false }
	other := a.other("email")
	if other == nil {
		pageProblem(w, r, http.StatusBadRequest, "sign_in_provider_unknown", "this server does not sign people in that way")
		return none()
	}
	c, err := r.Cookie(a.cookieName("humagen_login"))
	if err != nil {
		a.signInProblem(w, r, "elsewhere", "sign-in was not started from this browser", http.StatusBadRequest)
		return none()
	}
	l, ok, err := a.signIns().waiting(c.Value)
	switch {
	case err != nil:
		a.signInProblem(w, r, "unavailable", "sign-in is unavailable, try again", http.StatusServiceUnavailable)
		return none()
	case !ok || l.Provider != other.ID || a.clock().After(l.Expires):
		a.signInProblem(w, r, "expired", "sign-in expired, start again", http.StatusBadRequest)
		return none()
	}
	return other.email, c.Value, l, true
}

func (a *Authn) showEmailPage(w http.ResponseWriter, status int, l login, d emailPage) {
	title := "Sign in by email"
	switch {
	case d.To != "":
		title = "Enter your code"
	case l.Link != nil:
		title = "Add an email address"
	}
	if l.Link == nil && l.CLI == nil {
		d.Other = "/auth/login?" + url.Values{"return_to": {l.ReturnTo}}.Encode()
	}
	a.showSignInPage(w, status, signInPage{Title: title, Email: &d})
}

// emailProblem says what was wrong with what was posted, above the form to
// post it again, or as problem details to a caller that asked for no page.
func (a *Authn) emailProblem(w http.ResponseWriter, r *http.Request, status int, code, text string, l login, d emailPage) {
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		failCode(w, status, code, text)
		return
	}
	d.Problem = text
	a.showEmailPage(w, status, l, d)
}

// handleEmail shows the form the browser's sign-in is at.
func (a *Authn) handleEmail(w http.ResponseWriter, r *http.Request) {
	_, _, l, ok := a.waitingEmail(w, r)
	if !ok {
		return
	}
	d := emailPage{}
	if l.Code != nil && l.Code.Tries < emailTries && !r.URL.Query().Has("another") {
		d.To = l.Code.Address
	}
	a.showEmailPage(w, http.StatusOK, l, d)
}

// handleEmailAddress sends a code to the address posted, when it may sign in,
// and asks for it either way.
func (a *Authn) handleEmailAddress(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxEmailForm)
	email, _, l, ok := a.waitingEmail(w, r)
	if !ok {
		return
	}
	now := a.clock()
	typed := r.PostFormValue("address")
	address, ok := auth.Mailbox(typed)
	if !ok {
		a.emailProblem(w, r, http.StatusBadRequest, "sign_in_address_required", "That is not an email address.", l, emailPage{Typed: typed})
		return
	}
	if l.Since.IsZero() {
		l.Since = l.Started
	}
	if now.After(l.Since.Add(emailSignInMost)) {
		a.signInProblem(w, r, "expired", "sign-in expired, start again", http.StatusBadRequest)
		return
	}
	may, err := a.signIns().mayMail(address, now)
	if err != nil {
		a.signInProblem(w, r, "unavailable", "sign-in is unavailable, try again", http.StatusServiceUnavailable)
		return
	}
	if !may {
		a.emailProblem(w, r, http.StatusTooManyRequests, "sign_in_code_limit", "Too many codes were asked for. Try again in an hour, or sign in another way.", l, emailPage{Typed: address})
		return
	}
	code := newEmailCode()
	// A code has a sign-in of its own, so an earlier one ends with the cookie.
	secret, err := a.signIns().beginCode(l, address, code, now)
	if err != nil {
		a.signInProblem(w, r, "unavailable", "sign-in is unavailable, try again", http.StatusServiceUnavailable)
		return
	}
	a.setCookie(w, "humagen_login", secret, loginTTL)
	go a.mailCode(context.WithoutCancel(r.Context()), email, l, address, code, now)
	a.showEmailPage(w, http.StatusOK, l, emailPage{To: address})
}

// handleEmailCode signs in the person who typed the code sent to them.
func (a *Authn) handleEmailCode(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxEmailForm)
	email, secret, l, ok := a.waitingEmail(w, r)
	if !ok {
		return
	}
	if l.Code == nil {
		a.emailProblem(w, r, http.StatusBadRequest, "sign_in_address_required", "Ask for a code first.", l, emailPage{})
		return
	}
	// The try is on record before the code is read, so tries made at once
	// are not one try.
	tries, err := a.signIns().tryCode(secret)
	if err != nil {
		a.signInProblem(w, r, "unavailable", "sign-in is unavailable, try again", http.StatusServiceUnavailable)
		return
	}
	typed := digits(r.PostFormValue("code"))
	kept, admitted := email.Proven(l.Code.Address)
	wrong := !hmac.Equal([]byte(codeDigest(secret, l.Code.Address, typed)), []byte(l.Code.Digest)) || admitted != nil
	switch {
	case tries > emailTries, tries == emailTries && wrong:
		a.logger().Warn("httpapi: a sign-in code was typed wrong too often")
		a.emailProblem(w, r, http.StatusForbidden, "sign_in_code_wrong", "That code no longer works. Send another.", l, emailPage{Typed: l.Code.Address})
		return
	case wrong:
		a.emailProblem(w, r, http.StatusForbidden, "sign_in_code_wrong", "That is not the code.", l, emailPage{To: l.Code.Address})
		return
	}
	a.setCookie(w, "humagen_login", "", 0)
	if _, ok, err := a.signIns().finish(secret); err != nil {
		a.signInProblem(w, r, "unavailable", "sign-in is unavailable, try again", http.StatusServiceUnavailable)
		return
	} else if !ok {
		a.signInProblem(w, r, "expired", "sign-in expired, start again", http.StatusBadRequest)
		return
	}
	who, err := a.recall(kept)
	if err != nil {
		a.signInProblem(w, r, "unverified", "sign-in could not be verified", http.StatusForbidden)
		return
	}
	a.signedIn(w, r, who, kept, l)
}

// mailCode sends a code to an address that may sign in. The person is told
// nothing of how it went, for that would say which addresses may.
func (a *Authn) mailCode(ctx context.Context, email *emailSignIn, l login, address, code string, now time.Time) {
	if !email.Admits(address) {
		return
	}
	if err := a.send(ctx, email.sender, a.codeMail(l, address, code), now); err != nil {
		a.logger().Error("httpapi: a sign-in code could not be mailed", "error", err)
	}
}

// send mails one message and counts it among those this deployment sends to
// addresses it was only told of.
func (a *Authn) send(ctx context.Context, sender notifications.EmailSender, msg notifications.EmailMessage, now time.Time) error {
	n, err := a.signIns().countMailed(mailedKey("all", now))
	if err != nil {
		return err
	}
	if n > mailedInAll {
		return errors.New("the deployment sent as many as it does in an hour")
	}
	ctx, cancel := context.WithTimeout(ctx, emailSendTime)
	defer cancel()
	return sender.Send(ctx, msg)
}

// codeMail says what the code is for, so a person who is asked for one they
// did not send for knows what they would give away.
func (a *Authn) codeMail(l login, address, code string) notifications.EmailMessage {
	host := ""
	if u, err := url.Parse(a.OAuth.RedirectURL); err == nil {
		host = u.Host
	}
	what := "sign in to " + host
	switch {
	case l.CLI != nil:
		what = "sign humagenctl in to " + host
	case l.Link != nil:
		what = "add this address to an account at " + host
	}
	return notifications.EmailMessage{
		ID: "signin-" + token(), To: address, Subject: "Your code for " + host,
		Body: fmt.Sprintf(`%s %s

Enter this code to %s. It works once, for %d minutes, and only in the browser that asked for it.

Give it to nobody: whoever asks you for it wants to sign in as you. If you did not ask for it, ignore this message.
`, code[:emailCodeDigits/2], code[emailCodeDigits/2:], what, int(loginTTL.Minutes())),
	}
}

// digits is a typed code without what a person put between its digits.
func digits(typed string) string {
	return strings.Map(func(c rune) rune {
		if c < '0' || c > '9' {
			return -1
		}
		return c
	}, typed)
}

func newEmailCode() string {
	n, err := rand.Int(rand.Reader, new(big.Int).Exp(big.NewInt(10), big.NewInt(emailCodeDigits), nil))
	if err != nil {
		panic("httpapi: no randomness: " + err.Error())
	}
	return fmt.Sprintf("%0*d", emailCodeDigits, n)
}

// codeDigest is what the store keeps of a code. Its key is the cookie's
// secret: 100 million codes are soon tried against a plain hash.
func codeDigest(secret, address, code string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(address + "\n" + code))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// waiting is the sign-in a state names, which stays in flight.
func (s *signIns) waiting(st string) (login, bool, error) {
	key, ok := keyOf(st)
	if !ok {
		return login{}, false, nil
	}
	it, err := s.logins.Lookup(signInTenant, key)
	if errors.Is(err, state.ErrNotFound) {
		return login{}, false, nil
	}
	return it.Value, err == nil, err
}

// beginCode records that l goes on with a code sent to address.
func (s *signIns) beginCode(l login, address, code string, now time.Time) (string, error) {
	secret := newSecret(now)
	key, _ := keyOf(secret)
	l.Started, l.Expires = now, now.Add(loginTTL)
	l.Code = &sentCode{Address: address, Digest: codeDigest(secret, address, code)}
	b := s.logins.Batch()
	b.Create(signInTenant, key, l)
	if err := b.Commit(); err != nil {
		return "", err
	}
	s.maybeSweep(now)
	return secret, nil
}

// tryCode counts one code typed for a sign-in, and returns how many were.
// A sign-in that is gone had its last.
func (s *signIns) tryCode(secret string) (int, error) {
	key, ok := keyOf(secret)
	if !ok {
		return emailTries + 1, nil
	}
	tries := emailTries + 1
	_, err := s.logins.Update(signInTenant, key, func(l login, ok bool) (login, error) {
		if !ok || l.Code == nil || l.Code.Tries >= emailTries {
			tries = emailTries + 1
			return l, state.ErrUnchanged
		}
		typed := *l.Code
		typed.Tries++
		l.Code, tries = &typed, typed.Tries
		return l, nil
	})
	return tries, err
}

// mayMail counts a code asked for at address, whoever it is, and reports
// whether one may be sent.
func (s *signIns) mayMail(address string, now time.Time) (bool, error) {
	all, err := s.mailed.Lookup(signInTenant, mailedKey("all", now))
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return false, err
	}
	if all.Value >= mailedInAll {
		return false, nil
	}
	// ada+x@acme.com and ada@acme.com are mostly one mailbox.
	local, domain, _ := strings.Cut(address, "@")
	local, _, _ = strings.Cut(local, "+")
	n, err := s.countMailed(mailedKey(local+"@"+domain, now))
	return n <= mailedPerAddress, err
}

// mailedKey is where codes are counted for one hour: the hour leads, as in
// every key a sweep reads, and the address is not kept.
func mailedKey(who string, now time.Time) string {
	sum := sha256.Sum256([]byte(who))
	return fmt.Sprintf("%012d:%s", now.Truncate(mailedWindow).Unix(), base64.RawURLEncoding.EncodeToString(sum[:]))
}

func (s *signIns) countMailed(key string) (int, error) {
	n := 0
	_, err := s.mailed.Update(signInTenant, key, func(sent int, _ bool) (int, error) {
		n = sent + 1
		return n, nil
	})
	return n, err
}
