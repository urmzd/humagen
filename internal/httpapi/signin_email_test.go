package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

// mailRoom is a relay that keeps what it is given.
type mailRoom struct {
	sent chan notifications.EmailMessage
	err  error
}

func (m *mailRoom) Send(_ context.Context, msg notifications.EmailMessage) error {
	// Read first: once msg is received, the test may change it.
	err := m.err
	m.sent <- msg
	return err
}

var mailedCode = regexp.MustCompile(`^(\d{4}) (\d{4})\n`)

// code is the code in the next message, which must be to address.
func (m *mailRoom) code(t *testing.T, address string) string {
	t.Helper()
	select {
	case msg := <-m.sent:
		found := mailedCode.FindStringSubmatch(msg.Body)
		if msg.To != address || found == nil {
			t.Fatalf("mailed %+v", msg)
		}
		return found[1] + found[2]
	case <-time.After(10 * time.Second):
		t.Fatalf("no code was mailed to %s", address)
		return ""
	}
}

// none checks that nothing is mailed. What would be is given time to be.
func (m *mailRoom) none(t *testing.T) {
	t.Helper()
	select {
	case msg := <-m.sent:
		t.Fatalf("mailed %+v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

// byEmail adds sign-in by email to w for acme.com.
func byEmail(t *testing.T, w *waysIn) *mailRoom {
	t.Helper()
	e, err := auth.NewEmail(auth.EmailConfig{Domains: []string{"acme.com"}})
	if err != nil {
		t.Fatal(err)
	}
	m := &mailRoom{sent: make(chan notifications.EmailMessage, 400)}
	if err := w.authn.OfferEmail(e, m); err != nil {
		t.Fatal(err)
	}
	return m
}

// post sends a form as the browser that shows it does.
func (w *waysIn) post(t *testing.T, c *http.Client, path string, form url.Values) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest("POST", w.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Get("Location"), string(body)
}

func (w *waysIn) ask(t *testing.T, c *http.Client, address string) (int, string) {
	t.Helper()
	status, _, page := w.post(t, c, "/auth/email", url.Values{"address": {address}})
	return status, page
}

func (w *waysIn) enter(t *testing.T, c *http.Client, code string) (int, string, string) {
	t.Helper()
	return w.post(t, c, "/auth/email/code", url.Values{"code": {code}})
}

// atEmail is a browser that chose to sign in by email.
func (w *waysIn) atEmail(t *testing.T) *http.Client {
	t.Helper()
	c := browser(t)
	if status, to, _ := w.visit(t, c, "/auth/login?provider=email&return_to=/runs"); status != http.StatusFound || to != "/auth/email" {
		t.Fatalf("login = %d to %q", status, to)
	}
	return c
}

func wrong(code string) string {
	if code[0] == '0' {
		return "1" + code[1:]
	}
	return "0" + code[1:]
}

func TestACodeByEmailSignsAPersonIn(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	c := w.atEmail(t)
	if status, _, page := w.visit(t, c, "/auth/email"); status != 200 || !strings.Contains(page, `name="address"`) || strings.Contains(page, `name="code"`) {
		t.Fatalf("%d %s", status, page)
	}
	if status, page := w.ask(t, c, "Ada at Acme"); status != http.StatusBadRequest || !strings.Contains(page, "not an email address") {
		t.Fatalf("not an address: %d %s", status, page)
	}
	status, page := w.ask(t, c, " Grace@Acme.com ")
	if status != 200 || !strings.Contains(page, "<strong>grace@acme.com</strong>") || !strings.Contains(page, `autocomplete="one-time-code"`) {
		t.Fatalf("%d %s", status, page)
	}
	code := m.code(t, "grace@acme.com")
	// The page is still there after a reload.
	if _, _, page := w.visit(t, c, "/auth/email"); !strings.Contains(page, `name="code"`) {
		t.Fatalf("reloaded: %s", page)
	}
	if status, _, page := w.enter(t, c, wrong(code)); status != http.StatusForbidden || !strings.Contains(page, "That is not the code.") {
		t.Fatalf("a wrong code: %d %s", status, page)
	}
	// As the message writes it, with a space.
	if status, to, page := w.enter(t, c, code[:4]+" "+code[4:]); status != http.StatusSeeOther || to != "/runs" {
		t.Fatalf("the code: %d to %q %s", status, to, page)
	}
	status, grace, held := w.me(t, c)
	if status != 200 || !people.ValidPersonID(grace) || held != 0 {
		t.Fatalf("me = %d %s with %d permissions", status, grace, held)
	}
	if status, _, _ := w.enter(t, c, code); status != http.StatusBadRequest {
		t.Fatalf("a spent code: %d", status)
	}

	// The same mailbox is the same person, whatever case it is typed in.
	again := w.atEmail(t)
	w.ask(t, again, "GRACE@acme.com")
	w.enter(t, again, m.code(t, "grace@acme.com"))
	if _, who, _ := w.me(t, again); who != grace {
		t.Fatalf("signed in again as %s, not %s", who, grace)
	}
	// An address joins nothing: Okta's Ada has this one too.
	ada := w.atEmail(t)
	w.ask(t, ada, "ada@acme.com")
	w.enter(t, ada, m.code(t, "ada@acme.com"))
	if _, who, held := w.me(t, ada); who == w.ada || held != 0 {
		t.Fatalf("an address made %s of Ada, with %d permissions", who, held)
	}
}

// A code is all there is: no password is asked for, and the message has no
// link, which a mail scanner would open and a person would learn to press.
func TestSignInByEmailHasNoPasswordAndNoLink(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	c := w.atEmail(t)
	_, _, first := w.visit(t, c, "/auth/email")
	if !strings.Contains(first, "one-time code") || !strings.Contains(first, "There is no password.") {
		t.Fatalf("the page does not say how it works: %s", first)
	}
	_, second := w.ask(t, c, "grace@acme.com")
	for _, page := range []string{first, second} {
		if strings.Contains(page, `type="password"`) {
			t.Fatalf("a password is asked for: %s", page)
		}
	}
	select {
	case mail := <-m.sent:
		if strings.Contains(mail.Body, "://") || strings.Contains(mail.Body, "/auth/") {
			t.Fatalf("the message has a link: %s", mail.Body)
		}
		if !strings.Contains(mail.Body, "It works once, for 10 minutes, and only in the browser that asked for it.") {
			t.Fatalf("the message does not say how long the code works: %s", mail.Body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no code was sent")
	}
}

func TestACodeIsGoodOnlyInTheBrowserThatAsked(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	hers, theirs := w.atEmail(t), w.atEmail(t)
	w.ask(t, hers, "grace@acme.com")
	first := m.code(t, "grace@acme.com")
	w.ask(t, theirs, "grace@acme.com")
	second := m.code(t, "grace@acme.com")
	if status, _, _ := w.enter(t, theirs, first); status != http.StatusForbidden {
		t.Fatalf("a code asked for elsewhere: %d", status)
	}
	if status, _, _ := w.enter(t, browser(t), second); status != http.StatusBadRequest {
		t.Fatalf("a code with no sign-in: %d", status)
	}
	// Another code ends the one before it.
	w.ask(t, hers, "grace@acme.com")
	third := m.code(t, "grace@acme.com")
	if status, _, _ := w.enter(t, hers, first); status != http.StatusForbidden {
		t.Fatalf("a code since replaced: %d", status)
	}
	if status, _, _ := w.enter(t, hers, third); status != http.StatusSeeOther {
		t.Fatalf("the last code: %d", status)
	}

	// It cannot be finished as a provider's answer, nor posted from elsewhere.
	c := w.atEmail(t)
	w.ask(t, c, "heidi@acme.com")
	code := m.code(t, "heidi@acme.com")
	req, _ := http.NewRequest("POST", w.srv.URL+"/auth/email/code", strings.NewReader("code="+code))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("posted by another site: %d", res.StatusCode)
	}
	at, _ := url.Parse(w.srv.URL)
	for _, held := range c.Jar.Cookies(at) {
		if status, _, _ := w.visit(t, c, "/auth/callback/email?code="+code+"&state="+url.QueryEscape(held.Value)); status != http.StatusForbidden {
			t.Fatalf("finished at the callback: %d", status)
		}
	}
}

func TestACodeIsNotGuessed(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	c := w.atEmail(t)
	w.ask(t, c, "grace@acme.com")
	code := m.code(t, "grace@acme.com")
	for i := 1; i <= emailTries; i++ {
		status, _, page := w.enter(t, c, wrong(code))
		if want := i == emailTries; status != http.StatusForbidden || strings.Contains(page, "no longer works") != want {
			t.Fatalf("try %d: %d %s", i, status, page)
		}
	}
	if status, _, _ := w.enter(t, c, code); status != http.StatusForbidden {
		t.Fatalf("the code after its last try: %d", status)
	}
	if _, _, page := w.visit(t, c, "/auth/email"); !strings.Contains(page, `name="address"`) {
		t.Fatalf("a spent code is asked for: %s", page)
	}

	// The store holds neither the code nor what it could be told from.
	w.ask(t, c, "grace@acme.com")
	code = m.code(t, "grace@acme.com")
	records, _, err := w.st.List(t.Context(), loginsNamespace, signInTenant, state.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	at, _ := url.Parse(w.srv.URL)
	for _, r := range records {
		if strings.Contains(string(r.Value), code) {
			t.Fatalf("the store keeps the code: %s", r.Value)
		}
		for _, held := range c.Jar.Cookies(at) {
			if strings.Contains(r.Key+string(r.Value), strings.SplitN(held.Value, ".", 2)[1]) {
				t.Fatalf("the store keeps the digest's key: %s", r.Key)
			}
		}
	}

	// It ends with its time.
	w.authn.now = func() time.Time { return time.Now().Add(loginTTL + time.Second) }
	if status, _, _ := w.enter(t, c, code); status != http.StatusBadRequest {
		t.Fatalf("a code past its time: %d", status)
	}
}

func TestAskingForACodeSaysNothingOfAnAddress(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	in, out := w.atEmail(t), w.atEmail(t)
	status, page := w.ask(t, in, "grace@acme.com")
	m.code(t, "grace@acme.com")
	refused, shown := w.ask(t, out, "grace@evil.com")
	if status != refused || strings.ReplaceAll(page, "acme.com", "x") != strings.ReplaceAll(shown, "evil.com", "x") {
		t.Fatalf("told apart: %d %s\n%d %s", status, page, refused, shown)
	}
	m.none(t)
	if status, _, _ := w.enter(t, out, "00000000"); status != http.StatusForbidden {
		t.Fatalf("a code never sent: %d", status)
	}

	// Each has the same limit, which a + in the address does not get around.
	for _, domain := range []string{"acme.com", "evil.com"} {
		c := w.atEmail(t)
		for i := 1; i <= mailedPerAddress+1; i++ {
			status, page := w.ask(t, c, fmt.Sprintf("heidi+%d@%s", i, domain))
			if limited := i > mailedPerAddress; (status == http.StatusTooManyRequests) != limited || strings.Contains(page, "Too many codes") != limited {
				t.Fatalf("%s, code %d: %d", domain, i, status)
			}
		}
	}
	// Each is mailed on its own, so they come in any order.
	mailed := map[string]bool{}
	for range mailedPerAddress {
		select {
		case msg := <-m.sent:
			mailed[msg.To] = true
		case <-time.After(10 * time.Second):
			t.Fatalf("mailed only %v", mailed)
		}
	}
	for i := 1; i <= mailedPerAddress; i++ {
		if to := fmt.Sprintf("heidi+%d@acme.com", i); !mailed[to] {
			t.Fatalf("%s was mailed nothing: %v", to, mailed)
		}
	}
	m.none(t)

	// A relay that refuses is logged, and the person told the same.
	m.err = errors.New("the relay is down")
	if status, _ := w.ask(t, w.atEmail(t), "ivan@acme.com"); status != 200 {
		t.Fatalf("a relay that refuses: %d", status)
	}
	m.code(t, "ivan@acme.com")
}

func TestTheServerSendsOnlySoManyCodes(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	now := time.Now().Truncate(mailedWindow).Add(time.Minute)
	w.authn.now = func() time.Time { return now }
	for range mailedInAll - 1 {
		if _, err := w.authn.signIns().countMailed(mailedKey("all", now)); err != nil {
			t.Fatal(err)
		}
	}
	if status, _ := w.ask(t, w.atEmail(t), "grace@acme.com"); status != 200 {
		t.Fatalf("the last code: %d", status)
	}
	m.code(t, "grace@acme.com")
	if status, _ := w.ask(t, w.atEmail(t), "heidi@acme.com"); status != http.StatusTooManyRequests {
		t.Fatalf("one more: %d", status)
	}
	m.none(t)
	now = now.Add(mailedWindow)
	if status, _ := w.ask(t, w.atEmail(t), "heidi@acme.com"); status != 200 {
		t.Fatalf("the next hour: %d", status)
	}
	m.code(t, "heidi@acme.com")
	// An hour's counts go once it is over.
	w.authn.signIns().sweep(now.Add(mailedWindow))
	left, _, err := w.st.List(t.Context(), mailedNamespace, signInTenant, state.Query{Limit: 100})
	if err != nil || len(left) != 0 {
		t.Fatalf("%d counts left, %v", len(left), err)
	}
}

func TestAnAddressIsAddedAndSignsTheSamePersonIn(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	w.authn.console = true
	c := browser(t)
	w.viaMain(t, c, "00u-ada")
	_, out := w.do(t, c, "POST", "/api/v1/me/sign-ins/email", "", "")
	q := from(t, out["url"].(string), w.iss.URL+"/authorize")
	w.issuerSigns(t, "00u-ada", q.Get("nonce"))
	_, _, page := w.visit(t, c, "/auth/callback?code=c&state="+url.QueryEscape(q.Get("state")))
	if to := onward(t, page).String(); to != "/auth/email" {
		t.Fatalf("goes on to %q", to)
	}
	if _, _, page := w.visit(t, c, "/auth/email"); !strings.Contains(page, "Add an email address") {
		t.Fatalf("the form says %s", page)
	}
	w.ask(t, c, "ada@acme.com")
	msg := <-m.sent
	if !strings.Contains(msg.Body, "add this address to an account at") {
		t.Fatalf("the message does not say what the code is for: %s", msg.Body)
	}
	code := mailedCode.FindStringSubmatch(msg.Body)
	if status, to, _ := w.enter(t, c, code[1]+code[2]); status != http.StatusSeeOther || to != "/settings/profile?sign_in=added" {
		t.Fatalf("added: %d to %q", status, to)
	}
	other := w.atEmail(t)
	w.ask(t, other, "ada@acme.com")
	w.enter(t, other, m.code(t, "ada@acme.com"))
	if _, who, held := w.me(t, other); who != w.ada || held == 0 {
		t.Fatalf("the address signs in %s with %d permissions, not Ada", who, held)
	}
	// What needs the server's own issuer still does.
	if res, _ := w.do(t, other, "POST", "/api/v1/me/sign-ins/github", "", ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a sign-in by email adds another: %d", res.StatusCode)
	}
}

func TestACommandSignsInByEmail(t *testing.T) {
	w := newWaysIn(t)
	m := byEmail(t, w)
	c := browser(t)
	_, _, body := w.post(t, c, "/auth/cli?"+cliQuery("43210").Encode(), url.Values{"provider": {"email"}})
	if to := onward(t, body).String(); to != "/auth/email" {
		t.Fatalf("goes on to %q", to)
	}
	w.ask(t, c, "grace@acme.com")
	msg := <-m.sent
	if !strings.Contains(msg.Body, "sign humagenctl in to") {
		t.Fatalf("the message does not say what the code is for: %s", msg.Body)
	}
	found := mailedCode.FindStringSubmatch(msg.Body)
	_, _, body = w.enter(t, c, found[1]+found[2])
	code := onward(t, body).Query().Get("code")
	res, out := w.do(t, nil, "POST", "/auth/cli/token", "", fmt.Sprintf(`{"code":%q,"code_verifier":%q}`, code, cliVerifier))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("token = %d %v", res.StatusCode, out)
	}
}

func TestSignInByEmailIsOffUnlessOffered(t *testing.T) {
	w := newWaysIn(t)
	c := browser(t)
	if status, _, _ := w.visit(t, c, "/auth/login?provider=email"); status != http.StatusBadRequest {
		t.Fatalf("login = %d", status)
	}
	if status, _ := w.ask(t, c, "grace@acme.com"); status != http.StatusBadRequest {
		t.Fatalf("ask = %d", status)
	}
	// On a server that offers it, a sign-in at another provider is not one.
	byEmail(t, w)
	w.authn.console = true
	w.visit(t, c, "/auth/login?provider=github")
	if status, to, _ := w.visit(t, c, "/auth/email"); status != http.StatusSeeOther || to != "/?signin=expired" {
		t.Fatalf("GitHub's sign-in by email: %d to %q", status, to)
	}
	if status, to, _ := w.enter(t, c, "00000000"); status != http.StatusSeeOther || to != "/?signin=expired" {
		t.Fatalf("a code for it: %d to %q", status, to)
	}
}
