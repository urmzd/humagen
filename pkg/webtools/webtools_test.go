package webtools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLive asks the real search and reads a real page. It runs only with
// HUMAGEN_WEB_LIVE=1, since it needs the internet and the search may refuse
// a client it takes for a program.
func TestLive(t *testing.T) {
	if os.Getenv("HUMAGEN_WEB_LIVE") != "1" {
		t.Skip("set HUMAGEN_WEB_LIVE=1 to reach the real web")
	}
	c := New()
	results, err := c.Search(context.Background(), "golang net/netip package documentation", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("the search returned nothing")
	}
	for _, r := range results {
		t.Logf("%s\n  %s\n  %s", r.Title, r.URL, r.Snippet)
	}
	page, err := c.Fetch(context.Background(), "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s (%s): %q", page.Title, page.URL, page.Text)
	if page.Title != "Example Domain" || !strings.Contains(page.Text, "documentation examples") {
		t.Errorf("page = %+v", page)
	}
}

func TestPublicRefusesInternalAddresses(t *testing.T) {
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"93.184.216.34", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"::1", false},
		{"10.1.2.3", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false}, // a cloud's metadata address
		{"100.64.0.1", false},
		{"0.0.0.0", false},
		{"fd00::1", false},
		{"fe80::1", false},
		{"::ffff:127.0.0.1", false},
		{"64:ff9b::7f00:1", false},
		{"224.0.0.1", false},
	} {
		if got := public(netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("public(%s) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

// The guard runs when the connection is dialled, so a server on this host
// is refused however it is named.
func TestFetchRefusesThisHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "secret")
	}))
	defer srv.Close()
	_, err := New().Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("fetching %s: %v, want a refusal", srv.URL, err)
	}
}

func TestFetchRefusesWhatIsNotAWebAddress(t *testing.T) {
	c := New(allowInternal())
	for _, address := range []string{"", "file:///etc/passwd", "ftp://example.com/x", "http://", "https://user:pass@example.com/", "gopher://example.com"} {
		if _, err := c.Fetch(context.Background(), address); !errors.Is(err, ErrRefused) {
			t.Errorf("Fetch(%q): %v, want a refusal", address, err)
		}
	}
}

func TestFetchReadsAPageAsText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><head><title> The  Title </title><style>p{color:red}</style></head>
<body><nav>Menu</nav><h1>Heading</h1><p>First   paragraph with a <a href="/x">link</a>.</p>
<script>alert("no")</script><ul><li>One</li><li>Two</li></ul><form><button>Buy</button><p>In a form</p></form></body></html>`)
		case "/moved":
			http.Redirect(w, r, "/page", http.StatusFound)
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"a":1}`)
		case "/binary":
			w.Header().Set("Content-Type", "application/pdf")
			fmt.Fprint(w, "%PDF")
		case "/long":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, strings.Repeat("x", MaxText+10))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(allowInternal())
	ctx := context.Background()

	page, err := c.Fetch(ctx, srv.URL+"/moved")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "The Title" || page.URL != srv.URL+"/page" {
		t.Errorf("title %q at %q", page.Title, page.URL)
	}
	want := "Menu\nHeading\nFirst paragraph with a link.\nOne\nTwo\nIn a form"
	if page.Text != want {
		t.Errorf("text = %q, want %q", page.Text, want)
	}

	if page, err = c.Fetch(ctx, srv.URL+"/json"); err != nil || page.Text != `{"a":1}` {
		t.Errorf("json: %q, %v", page.Text, err)
	}
	if _, err = c.Fetch(ctx, srv.URL+"/binary"); !errors.Is(err, ErrRefused) {
		t.Errorf("binary: %v, want a refusal", err)
	}
	if _, err = c.Fetch(ctx, srv.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing: %v, want the status", err)
	}
	if page, err = c.Fetch(ctx, srv.URL+"/long"); err != nil || !page.Truncated || len(page.Text) != MaxText {
		t.Errorf("long: %d bytes, truncated %v, %v", len(page.Text), page.Truncated, err)
	}
}

// A redirect is checked like the first address.
func TestFetchRefusesARedirectOffTheWeb(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()
	if _, err := New(allowInternal()).Fetch(context.Background(), srv.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("%v, want a refusal", err)
	}
}

const resultsPage = `<html><body><form action="/html/" method="post"></form>
<div class="result results_links"><h2 class="result__title">
<a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2F&amp;rut=abc">The Go <b>Programming</b> Language</a></h2>
<a class="result__snippet" href="x">Docs for  <b>Go</b>.</a></div>
<div class="result result--ad"><a class="result__a" href="//duckduckgo.com/y.js?ad_provider=x">An ad</a></div>
<div class="result"><a class="result__a" href="https://example.org/direct">Direct</a>
<a class="result__snippet">Second snippet</a></div>
<div class="result"><a class="result__a" href="//duckduckgo.com/l/?uddg=javascript%3Aalert(1)">Bad</a></div>
</body></html>`

func TestSearchReadsResults(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		asked = r.Method + " " + r.Form.Get("q")
		switch r.Form.Get("q") {
		case "nothing":
			fmt.Fprint(w, `<html><body><form action="/html/"></form><div class="no-results">No results.</div></body></html>`)
		case "challenge":
			fmt.Fprint(w, `<html><body><div class="anomaly-modal">Select all squares</div></body></html>`)
		default:
			fmt.Fprint(w, resultsPage)
		}
	}))
	defer srv.Close()
	c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(noWait))
	ctx := context.Background()

	got, err := c.Search(ctx, "  go   docs ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if asked != "POST go docs" {
		t.Errorf("asked %q", asked)
	}
	want := []Result{
		{Title: "The Go Programming Language", URL: "https://go.dev/doc/", Snippet: "Docs for Go."},
		{Title: "Direct", URL: "https://example.org/direct", Snippet: "Second snippet"},
	}
	if len(got) != len(want) {
		t.Fatalf("results = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got, err = c.Search(ctx, "go docs", 1); err != nil || len(got) != 1 {
		t.Errorf("limit 1: %d results, %v", len(got), err)
	}
	if got, err = c.Search(ctx, "nothing", 5); err != nil || len(got) != 0 {
		t.Errorf("no results: %+v, %v", got, err)
	}
	if _, err = c.Search(ctx, "challenge", 5); err == nil {
		t.Error("a challenge page was read as results")
	}
	if _, err = c.Search(ctx, "   ", 5); !errors.Is(err, ErrRefused) {
		t.Errorf("empty query: %v, want a refusal", err)
	}
}

// noWait is a backoff a test does not sleep through.
func noWait(int) time.Duration { return time.Microsecond }

// litePage is the shape of DuckDuckGo's lite page, as it answered on
// 2026-11-28: a table, the title in a result-link and the snippet in a cell.
const litePage = `<html><body><form action="/lite/" method="post"></form><table>
<tr><td>1.&nbsp;</td><td>
<a rel="nofollow" href="https://pkg.go.dev/net/netip" class='result-link'>netip package - net/netip - Go Packages</a></td></tr>
<tr><td>&nbsp;&nbsp;&nbsp;</td><td class='result-snippet'>
<b>Package</b> netip defines an IP address type that&#x27;s a small value type.</td></tr>
<tr><td>&nbsp;&nbsp;&nbsp;</td><td><span class='link-text'>pkg.go.dev/net/netip</span></td></tr>
<tr><td>2.&nbsp;</td><td>
<a rel="nofollow" href="//duckduckgo.com/y.js?ad_provider=x" class='result-link'>An ad</a></td></tr>
<tr><td>3.&nbsp;</td><td>
<a rel="nofollow" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fblog%2F&amp;rut=abc" class='result-link'>The Go Blog</a></td></tr>
<tr><td>&nbsp;&nbsp;&nbsp;</td><td class='result-snippet'>News  about Go.</td></tr>
</table></body></html>`

// searchServer answers each request with the next status of answers, and
// with the last one from then on. A 200 carries page.
func searchServer(t *testing.T, page string, answers ...int) (srv *httptest.Server, asked func() int) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		status := answers[min(n, len(answers)-1)]
		n++
		mu.Unlock()
		w.WriteHeader(status)
		if status == http.StatusOK {
			fmt.Fprint(w, page)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() int {
		mu.Lock()
		defer mu.Unlock()
		return n
	}
}

// A search the service does not answer for a passing reason is asked again
// before the agent is told of it.
func TestSearchAsksAgainAfterAPassingFault(t *testing.T) {
	for _, status := range []int{http.StatusAccepted, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		srv, asked := searchServer(t, resultsPage, status, status, http.StatusOK)
		waits := 0
		c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(func(int) time.Duration { waits++; return time.Microsecond }))
		got, err := c.Search(context.Background(), "go docs", 5)
		if err != nil {
			t.Fatalf("%d: %v", status, err)
		}
		if len(got) != 2 || got[0].URL != "https://go.dev/doc/" {
			t.Errorf("%d: results = %+v", status, got)
		}
		if asked() != 3 || waits != 2 {
			t.Errorf("%d: asked %d times and waited %d, want 3 and 2", status, asked(), waits)
		}
	}
}

// The second try goes to the other page, which is read by the same parser.
func TestSearchFallsBackToTheOtherPage(t *testing.T) {
	first, askedFirst := searchServer(t, resultsPage, http.StatusAccepted)
	second, askedSecond := searchServer(t, litePage, http.StatusOK)
	c := New(allowInternal(), WithSearchURL(first.URL), WithFallbackSearchURL(second.URL), withBackoff(noWait))
	got, err := c.Search(context.Background(), "netip", 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []Result{
		{Title: "netip package - net/netip - Go Packages", URL: "https://pkg.go.dev/net/netip", Snippet: "Package netip defines an IP address type that's a small value type."},
		{Title: "The Go Blog", URL: "https://go.dev/blog/", Snippet: "News about Go."},
	}
	if len(got) != len(want) {
		t.Fatalf("results = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if askedFirst() != 1 || askedSecond() != 1 {
		t.Errorf("asked the first page %d times and the second %d, want 1 and 1", askedFirst(), askedSecond())
	}
}

// When every try fails, the agent is told the service is busy and what to
// do, not a status that reads as a reason to ask again at once.
func TestSearchSaysTheServiceIsBusy(t *testing.T) {
	srv, asked := searchServer(t, resultsPage, http.StatusAccepted)
	c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(noWait))
	_, err := c.Search(context.Background(), "go docs", 5)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("%v, want ErrBusy", err)
	}
	if asked() != searchTries {
		t.Errorf("asked %d times, want %d", asked(), searchTries)
	}
	for _, say := range []string{"busy", "202 Accepted", "Answer from what you already have", "try once later"} {
		if !strings.Contains(err.Error(), say) {
			t.Errorf("the error does not say %q: %v", say, err)
		}
	}
}

// A challenge to prove the client is a person is a passing fault too.
func TestSearchTakesAChallengeForBusy(t *testing.T) {
	srv, asked := searchServer(t, `<html><body><div class="anomaly-modal">Select all squares</div></body></html>`, http.StatusOK)
	c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(noWait))
	if _, err := c.Search(context.Background(), "go docs", 5); !errors.Is(err, ErrBusy) {
		t.Fatalf("%v, want ErrBusy", err)
	}
	if asked() != searchTries {
		t.Errorf("asked %d times, want %d", asked(), searchTries)
	}
}

// A refusal is not asked again: the next try would be refused too.
func TestSearchDoesNotRepeatARefusal(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound} {
		srv, asked := searchServer(t, resultsPage, status)
		c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(noWait))
		_, err := c.Search(context.Background(), "go docs", 5)
		if err == nil || errors.Is(err, ErrBusy) || !strings.Contains(err.Error(), http.StatusText(status)) || !strings.Contains(err.Error(), "Answer from what you already have") {
			t.Errorf("%d: %v, want a refusal that names the status and says what to do", status, err)
		}
		if asked() != 1 {
			t.Errorf("%d: asked %d times, want 1", status, asked())
		}
	}
}

// A run that is stopped while the search waits ends the search at once,
// with the caller's reason.
func TestSearchStopsWaitingWhenTheCallerStops(t *testing.T) {
	srv, asked := searchServer(t, resultsPage, http.StatusAccepted)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(func(int) time.Duration { cancel(); return time.Hour }))
	_, err := c.Search(ctx, "go docs", 5)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v, want the caller's cancellation", err)
	}
	if asked() != 1 {
		t.Errorf("asked %d times, want 1", asked())
	}
}

// A wait that would outlast the search's time is not started.
func TestSearchDoesNotWaitPastItsTime(t *testing.T) {
	srv, asked := searchServer(t, resultsPage, http.StatusAccepted)
	c := New(allowInternal(), WithSearchURL(srv.URL), withBackoff(func(int) time.Duration { return Timeout + time.Second }))
	began := time.Now()
	_, err := c.Search(context.Background(), "go docs", 5)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("%v, want ErrBusy", err)
	}
	if asked() != 1 || time.Since(began) > 5*time.Second {
		t.Errorf("asked %d times in %s, want 1 and no wait", asked(), time.Since(began))
	}
}

// The waits between tries are short and never the same twice in a row by
// design: half of each is fixed and half is drawn.
func TestBackoffIsBounded(t *testing.T) {
	var most time.Duration
	for retry := 1; retry < searchTries; retry++ {
		top := searchBackoff << (retry - 1)
		most += top
		for range 200 {
			if d := backoff(retry); d < top/2 || d > top {
				t.Fatalf("backoff(%d) = %s, want between %s and %s", retry, d, top/2, top)
			}
		}
	}
	if most > 3*time.Second {
		t.Errorf("the tries wait up to %s in all, want at most 3s", most)
	}
}

// Without options the client asks DuckDuckGo's two pages, and a host that
// names its own page has no fallback unless it names one.
func TestNewChoosesTheSearchPages(t *testing.T) {
	if got := New().searchURLs; len(got) != 2 || got[0] != DefaultSearchURL || got[1] != DefaultFallbackSearchURL {
		t.Errorf("default pages = %v", got)
	}
	if got := New(WithSearchURL("https://search.example/")).searchURLs; len(got) != 1 || got[0] != "https://search.example/" {
		t.Errorf("a host's page = %v, want it alone", got)
	}
}
