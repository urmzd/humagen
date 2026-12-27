package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/client"
	"github.com/urmzd/humagen/pkg/credref"
)

const loginUsage = `usage: humagenctl login [--server URL] [--store keychain|file|print] [--no-browser]

Signs you in to a server through its own sign-in in your browser, and keeps the
token it gives. humagenctl's other commands then use it for that server.
humagenctl logout ends it.`

// Where a sign-in's token is kept.
const (
	storeKeychain = "keychain"
	storeFile     = "file"
	storePrint    = "print"
)

// loginService names a sign-in's token in the keychain.
const loginService = "humagen-login"

// defaultToken is --token's default: an unset variable is no reference, and
// leaves the command to the sign-in kept for its server.
const defaultToken = "env:HUMAGEN_TOKEN"

const (
	tokenUsage = "API bearer token reference; unset uses the sign-in humagenctl login kept, and empty disables authentication"
	signInHint = "; sign in with humagenctl login, or set an API token with --token REF or HUMAGEN_TOKEN"
)

// savedLogin is one server's sign-in, kept in a file of its own under logins/
// in the configuration directory. Token is set only by --store file.
type savedLogin struct {
	Server  string    `json:"server"`
	Ref     string    `json:"token_ref,omitempty"`
	Token   string    `json:"token,omitempty"`
	Expires time.Time `json:"expires_at"`
}

// logins is what the sign-in commands read of the world, so a test can give
// its own.
type logins struct {
	in *bufio.Reader
	// out is the command's answer, and say what it tells the person.
	out, say io.Writer
	dir      string
	open     func(url string) error
	// desktop is whether a browser opened here is one the person sees.
	desktop bool
	http    *http.Client
	// keychain is whether this machine has one, keep writes to it, forget
	// removes from it, and read resolves a reference.
	keychain func() error
	keep     func(ctx context.Context, service, account, value string) (string, error)
	forget   func(ctx context.Context, service, account string) error
	read     func(ctx context.Context, ref string) (string, error)
	now      func() time.Time
	// wait is how long the person has in the browser.
	wait time.Duration
}

func newLogins(in io.Reader, out, say io.Writer) logins {
	return logins{
		in: bufio.NewReader(in), out: out, say: say, dir: loginsDir(os.Getenv),
		open: openBrowser, desktop: atDesktop(os.Getenv, goruntime.GOOS),
		http:     &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect},
		keychain: haveKeychain, keep: keepInKeychain, forget: forgetInKeychain, read: credref.Default.Resolve,
		now: time.Now, wait: 10 * time.Minute,
	}
}

// noRedirect hands a redirect back, so a token goes to the server named and
// no other.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func loginsDir(getenv func(string) string) string {
	if home := strings.TrimSpace(getenv("HUMAGEN_HOME")); home != "" {
		return filepath.Join(home, "logins")
	}
	return filepath.Join(configHome(getenv), "logins")
}

// haveKeychain says why this machine has no keychain, before a person is
// sent to sign in for a token there is nowhere to put.
func haveKeychain() error {
	tool := ""
	switch goruntime.GOOS {
	case "darwin":
		tool = "security"
	case "linux", "freebsd", "openbsd":
		tool = "secret-tool"
	default:
		return fmt.Errorf("humagenctl reads no keychain on %s", goruntime.GOOS)
	}
	if _, err := exec.LookPath(tool); err != nil {
		return fmt.Errorf("the keychain needs %s, which is not installed", tool)
	}
	return nil
}

// apiServer checks a server's address and writes it one way, so a sign-in is
// found again however the address was typed.
func apiServer(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("--server (or HUMAGEN_URL) must be an http or https URL without credentials, query or fragment")
	}
	u.Host = strings.ToLower(u.Host)
	if port := u.Port(); (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		u.Host = strings.TrimSuffix(u.Host, ":"+port)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

var notAccount = regexp.MustCompile(`[^A-Za-z0-9.-]+`)

// loginAccount names a server's sign-in in the keychain and on disk: its host
// for a person to read, and a digest that tells apart two that read the same.
func loginAccount(server string) string {
	_, host, _ := strings.Cut(server, "://")
	host = strings.Trim(notAccount.ReplaceAllString(host, "-"), ".-")
	sum := sha256.Sum256([]byte(server))
	return host[:min(len(host), 80)] + "-" + hex.EncodeToString(sum[:4])
}

func (l logins) path(server string) string {
	return filepath.Join(l.dir, loginAccount(server)+".json")
}

// load is the sign-in kept for server, or false when there is none.
func (l logins) load(server string) (savedLogin, bool, error) {
	var s savedLogin
	raw, err := os.ReadFile(l.path(server))
	if errors.Is(err, os.ErrNotExist) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	if json.Unmarshal(raw, &s) != nil || s.Server != server || (s.Token == "") == (s.Ref == "") {
		return savedLogin{}, false, fmt.Errorf("%s is not a sign-in humagenctl wrote; remove it and run %s", l.path(server), loginCommand(server))
	}
	return s, true, nil
}

func loginCommand(server string) string { return "humagenctl login --server " + server }

// token is the token of a sign-in.
func (l logins) token(ctx context.Context, s savedLogin) (string, error) {
	if s.Token != "" {
		return s.Token, nil
	}
	return l.read(ctx, s.Ref)
}

// current is the token kept for server, "" when there is no sign-in, and an
// error when there is one that cannot be used: a command the person signed in
// for must not go out as nobody.
func (l logins) current(ctx context.Context, server string) (string, error) {
	server, err := apiServer(server)
	if err != nil {
		return "", err
	}
	s, found, err := l.load(server)
	if err != nil || !found {
		return "", err
	}
	if !l.now().Before(s.Expires) {
		return "", fmt.Errorf("your sign-in to %s has ended; run %s", server, loginCommand(server))
	}
	token, err := l.token(ctx, s)
	if err != nil {
		return "", fmt.Errorf("your sign-in to %s could not be read (%w); run %s", server, err, loginCommand(server))
	}
	return token, nil
}

// apiToken is the bearer a command sends to server: what --token or
// HUMAGEN_TOKEN names, else the sign-in kept for that server, else the token of
// a development server on this machine, else none. An unset default is the
// dev-mode path. An explicit reference must resolve, so a typo cannot silently
// become an anonymous request.
func apiToken(ctx context.Context, server, ref string, explicit bool) (string, error) {
	if ref == "" {
		return "", nil
	}
	if explicit || ref != defaultToken || strings.TrimSpace(os.Getenv("HUMAGEN_TOKEN")) != "" {
		token, err := credref.Default.Resolve(ctx, ref)
		if err != nil {
			return "", fmt.Errorf("resolve --token: %w", err)
		}
		return token, nil
	}
	token, err := newLogins(strings.NewReader(""), io.Discard, io.Discard).current(ctx, server)
	if token != "" || err != nil {
		return token, err
	}
	if base, err := url.Parse(server); err == nil {
		return client.DevToken(base), nil
	}
	return "", nil
}

// save keeps token for server in store.
func (l logins) save(ctx context.Context, server, store, token string, ends time.Time) (string, error) {
	s := savedLogin{Server: server, Expires: ends}
	where := l.path(server)
	if store == storeKeychain {
		ref, err := l.keep(ctx, loginService, loginAccount(server), token)
		if err != nil {
			return "", fmt.Errorf("%w; --store file keeps it in a file only you can read, and --store print prints it", err)
		}
		s.Ref, where = ref, "the keychain ("+ref+")"
	} else {
		s.Token = token
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return "", err
	}
	// A new file in the same directory takes the old one's place in one
	// step, and is the person's alone from the start.
	f, err := os.CreateTemp(l.dir, ".login-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(raw, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return where, os.Rename(f.Name(), l.path(server))
}

// call sends one request to server as token and decodes its answer into v.
func (l logins) call(ctx context.Context, method, address, token string, body, v any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := l.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w; is the server running? Set its address with --server URL or HUMAGEN_URL", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &createAPIError{method: method, path: req.URL.Path, status: resp.StatusCode, body: string(raw)}
	}
	if v == nil {
		return nil
	}
	if json.Unmarshal(raw, v) != nil {
		return errNotHumagen
	}
	return nil
}

var errNotHumagen = errors.New("that is not an answer from a Humagen server; check --server or HUMAGEN_URL")

// caller is the part of GET /api/v1/me a sign-in says.
type caller struct {
	Principal struct {
		Subject string   `json:"subject"`
		Name    string   `json:"name"`
		Roles   []string `json:"roles"`
	} `json:"principal"`
}

func (c caller) String() string {
	return or(c.Principal.Name, c.Principal.Subject)
}

// secretText is 32 random bytes in base64url.
func secretText() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func loginCmd(args []string, in io.Reader, out, say io.Writer) error {
	return newLogins(in, out, say).login(args)
}

func (l logins) login(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	address := fs.String("server", or(os.Getenv("HUMAGEN_URL"), "http://localhost:8080"), "Humagen server URL (HUMAGEN_URL)")
	store := fs.String("store", storeKeychain, "where the token is kept: keychain; file, a file only you can read; or print, which keeps nothing and prints it")
	noBrowser := fs.Bool("no-browser", false, "print a link to open on any computer, and paste the code it ends with here")
	server, err := parseLogin(fs, args, l.out, loginUsage, address)
	if err != nil {
		return err
	}
	u, err := url.Parse(server)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme != "https" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("--server must be https, or your token would cross the network in the clear")
	}
	switch *store {
	case storeKeychain:
		if err := l.keychain(); err != nil {
			return fmt.Errorf("%w; --store file keeps the token in a file only you can read, and --store print prints it", err)
		}
	case storeFile, storePrint:
	default:
		return errors.New("--store is keychain, file or print")
	}
	ctx, cancel := context.WithTimeout(context.Background(), l.wait)
	defer cancel()

	// A server that takes this caller as they are has nothing to sign in to.
	var me caller
	err = l.call(ctx, http.MethodGet, server+"/api/v1/me", "", nil, &me)
	var refused *createAPIError
	switch {
	case err == nil:
		// One kept from when it did ask would go on being sent, or refused
		// here once it has ended.
		if _, err := l.end(ctx, server); err != nil {
			return err
		}
		fmt.Fprintf(l.say, "%s takes you as %s with no token: there is nothing to sign in to.\n", server, me)
		return nil
	case !errors.As(err, &refused):
		return err
	case refused.status >= 300 && refused.status < 400:
		return fmt.Errorf("%s sent this command on to another address: a proxy in front of it, such as Identity-Aware Proxy, signs people in, and humagenctl login cannot sign in through one", server)
	case refused.status != http.StatusUnauthorized:
		return err
	}

	token, ends, err := l.signIn(ctx, server, *noBrowser || !l.desktop)
	if err != nil {
		return err
	}
	// From here a failure ends the session too, so none is left that nobody holds.
	drop := func(err error) error {
		_ = l.call(ctx, http.MethodPost, server+"/auth/logout", token, nil, nil)
		return err
	}
	if err := l.call(ctx, http.MethodGet, server+"/api/v1/me", token, nil, &me); err != nil {
		return drop(fmt.Errorf("the server did not take the token it gave: %w", err))
	}
	where := ""
	if *store != storePrint {
		// Read before it is replaced: a sign-in nobody holds is ended below.
		old := ""
		if s, found, err := l.load(server); err == nil && found {
			old, _ = l.token(ctx, s)
		}
		if where, err = l.save(ctx, server, *store, token, ends); err != nil {
			return drop(fmt.Errorf("the token could not be kept: %w", err))
		}
		if old != "" && old != token {
			_ = l.call(ctx, http.MethodPost, server+"/auth/logout", old, nil, nil)
		}
	}
	fmt.Fprintf(l.say, "Signed in to %s as %s", server, me)
	if len(me.Principal.Roles) > 0 {
		fmt.Fprintf(l.say, " (%s)", strings.Join(me.Principal.Roles, ", "))
	}
	fmt.Fprintf(l.say, ", until %s or 8 hours without use.\n", ends.Local().Format("Jan 2 15:04 MST"))
	if len(me.Principal.Roles) == 0 {
		fmt.Fprintf(l.say, "You hold no role there yet. An admin grants one to %s in the authorization policy.\n", me.Principal.Subject)
	}
	if *store == storePrint {
		fmt.Fprintln(l.out, token)
		return nil
	}
	fmt.Fprintf(l.say, "The token is in %s. Commands use it with --server %s, or HUMAGEN_URL set to it.\n", where, server)
	return nil
}

// signIn has the person sign in, in a browser here or on another machine, and
// returns the token the server gives for it.
func (l logins) signIn(ctx context.Context, server string, elsewhere bool) (string, time.Time, error) {
	none := func(err error) (string, time.Time, error) { return "", time.Time{}, err }
	verifier, err := secretText()
	if err != nil {
		return none(err)
	}
	state, err := secretText()
	if err != nil {
		return none(err)
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "state": {state}}
	var back <-chan url.Values
	if !elsewhere {
		port, got, stop, err := listenForCode(state)
		if err != nil {
			return none(err)
		}
		defer stop()
		back = got
		q.Set("port", strconv.Itoa(port))
	}
	link := server + "/auth/cli?" + q.Encode()

	// Asked before a browser opens: an older server has no such page, and one
	// behind a proxy says so here rather than in a tab.
	var able struct {
		SignIn string `json:"sign_in"`
	}
	var refused *createAPIError
	switch err := l.call(ctx, http.MethodGet, link, "", nil, &able); {
	case errors.As(err, &refused) && refused.status != http.StatusNotFound:
		return none(errors.New(problemText(refused.body)))
	case errors.As(err, &refused), errors.Is(err, errNotHumagen), err == nil && able.SignIn != "browser":
		return none(fmt.Errorf("%s does not know humagenctl login: upgrade the server, or set an access token in HUMAGEN_TOKEN", server))
	case err != nil:
		return none(err)
	}

	code := ""
	if elsewhere {
		fmt.Fprintf(l.say, "Open this link in a browser, on any computer, and sign in:\n\n%s\n\nPaste the code it ends with: ", link)
		line, err := l.line(ctx)
		if err != nil {
			return none(err)
		}
		if code = strings.TrimSpace(line); code == "" {
			return none(errors.New("no code was given"))
		}
	} else {
		fmt.Fprintf(l.say, "Opening your browser to sign in to %s.\n", server)
		if l.open(link) != nil {
			fmt.Fprintf(l.say, "Open this link in a browser on this computer:\n\n%s\n\n", link)
		}
		select {
		case <-ctx.Done():
			return none(errors.New("timed out waiting for the browser; if it is on another computer, use --no-browser"))
		case got := <-back:
			if code = got.Get("code"); code == "" {
				return none(signInRefusal(got.Get("error")))
			}
		}
	}
	var given struct {
		Token   string    `json:"token"`
		Expires time.Time `json:"expires_at"`
	}
	if err := l.call(ctx, http.MethodPost, server+"/auth/cli/token", "", map[string]string{"code": code, "code_verifier": verifier}, &given); err != nil {
		if errors.As(err, &refused) {
			return none(errors.New(problemText(refused.body)))
		}
		return none(err)
	}
	if given.Token == "" || given.Expires.IsZero() {
		return none(errNotHumagen)
	}
	return given.Token, given.Expires, nil
}

// line reads one line, or gives up when ctx ends.
func (l logins) line(ctx context.Context) (string, error) {
	type read struct {
		text string
		err  error
	}
	got := make(chan read, 1)
	go func() {
		text, err := l.in.ReadString('\n')
		got <- read{text, err}
	}()
	select {
	case <-ctx.Done():
		return "", errors.New("timed out waiting for the code")
	case r := <-got:
		if r.err != nil && r.text == "" {
			return "", errors.New("signing in needs a person at a terminal; a machine sets its access token in HUMAGEN_TOKEN")
		}
		return r.text, nil
	}
}

func signInRefusal(code string) error {
	switch code {
	case "refused":
		return errors.New("the identity provider refused the sign-in")
	case "unverified":
		return errors.New("the server could not verify the sign-in")
	case "outsider":
		return errors.New("that account may not sign in there")
	}
	return errors.New("sign-in is unavailable on the server; try again")
}

// listenForCode listens on this machine's loopback for the one answer that
// carries state.
func listenForCode(state string) (port int, got <-chan url.Values, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil, nil, err
	}
	answers := make(chan url.Values, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		d, status := pageData{Title: "You can close this tab", Text: "Return to the terminal."}, http.StatusOK
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			d, status = pageData{Title: "That link is not from this sign-in", Text: "Run humagenctl login again."}, http.StatusBadRequest
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = page.Execute(w, d)
		if status == http.StatusOK {
			select {
			case answers <- q:
			default:
			}
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return ln.Addr().(*net.TCPAddr).Port, answers, func() {
		// Stopped gently, so the page that says it is done reaches the browser.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			_ = srv.Close()
		}
	}, nil
}

// parseLogin reads the flags of a command that takes no arguments, and the
// server it names.
func parseLogin(fs *flag.FlagSet, args []string, out io.Writer, usage string, address *string) (string, error) {
	fs.Usage = func() {
		fs.SetOutput(out)
		fmt.Fprintln(out, usage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() != 0 {
		return "", fmt.Errorf("unexpected arguments; use humagenctl %s --help", fs.Name())
	}
	return apiServer(*address)
}

func logoutCmd(args []string, in io.Reader, out, say io.Writer) error {
	return newLogins(in, out, say).logout(args)
}

// logout ends a sign-in on the server and forgets it here. It is forgotten
// here even when the server cannot be told, and says so.
func (l logins) logout(args []string) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	address := fs.String("server", or(os.Getenv("HUMAGEN_URL"), "http://localhost:8080"), "Humagen server URL (HUMAGEN_URL)")
	server, err := parseLogin(fs, args, l.out, "usage: humagenctl logout [--server URL]\n\nEnds your sign-in on the server and forgets its token here.", address)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	found, err := l.end(ctx, server)
	if err != nil {
		return err
	}
	if !found {
		fmt.Fprintf(l.say, "You are not signed in to %s.\n", server)
		return nil
	}
	fmt.Fprintf(l.say, "Signed out of %s.\n", server)
	return nil
}

// end ends the sign-in kept for server, there and here, and says whether
// there was one.
func (l logins) end(ctx context.Context, server string) (bool, error) {
	s, found, err := l.load(server)
	if err != nil || !found {
		return false, err
	}
	token, told := l.token(ctx, s)
	if told == nil {
		told = l.call(ctx, http.MethodPost, server+"/auth/logout", token, nil, nil)
	}
	if err := os.Remove(l.path(server)); err != nil {
		return true, err
	}
	// A token that could not be read has nothing to remove.
	if s.Ref != "" && token != "" {
		if err := l.forget(ctx, loginService, loginAccount(server)); err != nil {
			return true, fmt.Errorf("%w; remove %s by hand", err, s.Ref)
		}
	}
	if told != nil && l.now().Before(s.Expires) {
		return true, fmt.Errorf("the token is forgotten here, but the server was not told (%w): it ends by itself by %s", told, s.Expires.Local().Format("Jan 2 15:04 MST"))
	}
	return true, nil
}

// tokenCmd prints a sign-in's token, for a program that calls the API itself.
func tokenCmd(args []string, out, say io.Writer) error {
	l := newLogins(strings.NewReader(""), out, say)
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	address := fs.String("server", or(os.Getenv("HUMAGEN_URL"), "http://localhost:8080"), "Humagen server URL (HUMAGEN_URL)")
	server, err := parseLogin(fs, args, out, "usage: humagenctl token [--server URL]\n\nPrints the token humagenctl login keeps for the server.", address)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token, err := l.current(ctx, server)
	if err != nil {
		return err
	}
	if token == "" {
		return fmt.Errorf("you are not signed in to %s; run %s", server, loginCommand(server))
	}
	_, err = fmt.Fprintln(out, token)
	return err
}
