package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	"github.com/urmzd/humagen-sdk/orchestration/deliverystate"
	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// githubFake answers as GitHub does for a run's comment and its reactions:
// one reaction per account, content and subject, a create of one that is
// there already answering it with 200, and a subject that was deleted
// answering 404.
type githubFake struct {
	*httptest.Server
	mu        sync.Mutex
	counts    map[string]int
	comment   int64
	reaction  int64
	reactions map[string][]githubFakeReaction
	gone      map[string]bool
	// readFail answers the reads of one subject's reactions with a status,
	// and commentStatus, when set, every create of a comment.
	readFail      map[string]int
	commentStatus int
}

type githubFakeReaction struct {
	ID      int64  `json:"id"`
	Content string `json:"content"`
	User    struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

const (
	appLogin  = "humagen[bot]"
	appUserID = 9001
	// deletedReply is the comment of the production log, here the first
	// comment the fake creates.
	deletedReply = 7603699736
)

func newGitHubFake(t *testing.T) *githubFake {
	t.Helper()
	f := &githubFake{counts: map[string]int{}, comment: deletedReply - 1, reactions: map[string][]githubFakeReaction{}, gone: map[string]bool{}, readFail: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *githubFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts[r.Method+" "+r.URL.Path]++
	path := r.URL.Path
	i := strings.Index(path, "/reactions")
	if i < 0 {
		switch {
		case r.Method == http.MethodGet && path == "/users/"+appLogin:
			_, _ = fmt.Fprintf(w, `{"id":%d,"login":%q,"type":"Bot"}`, appUserID, appLogin)
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments") && f.commentStatus != 0:
			w.WriteHeader(f.commentStatus)
			_, _ = w.Write([]byte(`{"message":"Server Error"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments"):
			f.comment++
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":%d,"html_url":"https://github.com/org/repo/issues/42#issuecomment-%d"}`, f.comment, f.comment)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
		return
	}
	subject, rest := path[:i], strings.TrimPrefix(path[i+len("/reactions"):], "/")
	if f.gone[subject] {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found","documentation_url":"https://docs.github.com/rest/reactions/reactions","status":"404"}`))
		return
	}
	switch r.Method {
	case http.MethodGet:
		if status := f.readFail[subject]; status != 0 {
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"message":%q}`, http.StatusText(status))
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		all := f.reactions[subject]
		start := (max(page, 1) - 1) * 100
		out := []githubFakeReaction{}
		if start < len(all) {
			out = all[start:min(start+100, len(all))]
		}
		_ = json.NewEncoder(w).Encode(out)
	case http.MethodPost:
		var in struct{ Content string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		for _, old := range f.reactions[subject] {
			if old.User.ID == appUserID && old.Content == in.Content {
				_ = json.NewEncoder(w).Encode(old)
				return
			}
		}
		v := f.add(subject, in.Content, appLogin, "Bot", appUserID)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(v)
	case http.MethodDelete:
		id, _ := strconv.ParseInt(rest, 10, 64)
		before := len(f.reactions[subject])
		f.reactions[subject] = slices.DeleteFunc(f.reactions[subject], func(v githubFakeReaction) bool { return v.ID == id })
		if len(f.reactions[subject]) == before {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// add puts a reaction on subject. The caller holds f.mu.
func (f *githubFake) add(subject, content, login, kind string, user int64) githubFakeReaction {
	f.reaction++
	v := githubFakeReaction{ID: f.reaction, Content: content}
	v.User.ID, v.User.Login, v.User.Type = user, login, kind
	f.reactions[subject] = append(f.reactions[subject], v)
	return v
}

func (f *githubFake) seed(subject, content, login, kind string, user int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add(subject, content, login, kind, user)
}

func (f *githubFake) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[key]
}

func (f *githubFake) set(fn func(f *githubFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// on is the contents on subject by each account, sorted.
func (f *githubFake) on(subject string) map[string][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]string{}
	for _, v := range f.reactions[subject] {
		out[v.User.Login] = append(out[v.User.Login], v.Content)
	}
	for login := range out {
		slices.Sort(out[login])
	}
	return out
}

func (f *githubFake) client() *http.Client {
	return (&fakeProvider{Server: f.Server}).client()
}

func githubFakePlatform(t *testing.T, b Backends, f *githubFake, clock *testClock, logs *logBuffer) *Platform {
	t.Helper()
	p, err := New(Config{
		Workspace: t.TempDir(), Backends: b, ClientInterval: -1, ClientHTTP: f.client(), Now: clock.now,
		Log: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

const (
	replySubject     = "/repos/org/repo/issues/comments/7603699736"
	replyReactions   = "GET " + replySubject + "/reactions"
	secondReplies    = "GET /repos/org/repo/issues/comments/7603699737/reactions"
	targetSubject    = "/repos/org/repo/issues/42"
	deleteOnTarget   = "DELETE " + targetSubject + "/reactions/"
	replyGoneLogLine = "platform: a delivered answer is gone from GitHub"
)

func pollRowsOf(t *testing.T, p *Platform, c clients.Client) []state.Item[surfaceRecord] {
	t.Helper()
	rows, _, err := p.surfaceRecords.table.List(c.Tenant, state.Query{Prefix: "poll:" + surfaceHash(c.ID) + ":", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func pollRows(t *testing.T, p *Platform, c clients.Client) int { return len(pollRowsOf(t, p, c)) }

// ticks runs the feedback poll once a second for n seconds of the clock and
// returns the errors it gave.
func ticks(t *testing.T, p *Platform, st *seat, clock *testClock, n int) []error {
	t.Helper()
	var errs []error
	for range n {
		clock.advance(time.Second)
		if err := p.pollSurfaceFeedback(t.Context(), st); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// The defect: humagen[bot]'s reply on a pull request was deleted. Its
// feedback poll read the reply's reactions, GitHub answered 404, and the
// poll returned before it moved its cursor, so every tick of the flush loop
// read the same deleted comment again, for as long as the process ran and
// after every restart. Now three reads that GitHub answers 404 drop the
// reply from polling, with one log line, and nothing reads it again.
func TestADeletedReplyIsDroppedFromFeedbackPolling(t *testing.T) {
	eachBackend(t, func(t *testing.T, open func() Backends) {
		fake := newGitHubFake(t)
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		logs := &logBuffer{}
		c := githubClient(true)
		backends := open()
		p := githubFakePlatform(t, backends, fake, clock, logs)
		st := seatOf(t, p, c, githubTarget, "run")
		deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
		before := pollRows(t, p, c)
		if fake.count("POST /repos/org/repo/issues/42/comments") != 1 || before == 0 {
			t.Fatalf("the run's reply was not posted and polled: %v, %d rows", fake.counts, before)
		}
		// Someone deletes the reply.
		fake.set(func(f *githubFake) { f.gone[replySubject] = true })

		// Ten minutes of the flush loop's ticks, one a second.
		if errs := ticks(t, p, st, clock, 600); len(errs) != 0 {
			t.Fatalf("a deleted reply is an error of the poll: %v", errs[0])
		}
		if got := fake.count(replyReactions); got != feedbackGoneAfter {
			t.Fatalf("the deleted reply was read %d times in ten minutes; want %d", got, feedbackGoneAfter)
		}
		if got := pollRows(t, p, c); got != before-1 {
			t.Fatalf("poll rows: %d, want %d: the deleted reply is still polled", got, before-1)
		}
		if lines := logs.lines(replyGoneLogLine, "client=app", "run=run", "reads=3"); len(lines) != 1 {
			t.Fatalf("want one log line for the deleted reply, got %d:\n%s", len(lines), strings.Join(logs.lines("platform:"), "\n"))
		}

		// The platform's own loop, on the wall clock.
		p.surfaces["github"].put(st)
		ctx, cancel := context.WithTimeout(t.Context(), 2200*time.Millisecond)
		_ = p.flushConnections(ctx)
		cancel()
		if noise := logs.lines("connector flush"); len(noise) != 0 {
			t.Fatalf("the flush loop logs the deleted reply: %d lines, first %s", len(noise), noise[0])
		}

		// A restart, as after a deploy: nothing reads the reply again.
		restarted := githubFakePlatform(t, backends, fake, clock, logs)
		again := seatOf(t, restarted, c, githubTarget)
		if errs := ticks(t, restarted, again, clock, 120); len(errs) != 0 {
			t.Fatal(errs[0])
		}
		if got := fake.count(replyReactions); got != feedbackGoneAfter {
			t.Fatalf("after a restart the deleted reply was read %d times in all; want %d", got, feedbackGoneAfter)
		}
	})
}

// The production state at the deploy: the reply was deleted while the old
// process polled it. Its poll row is in the store, and the client's cursor
// is where the old code left it, in front of that row, written before the
// reply was deleted and never again. The new process reads the deleted reply
// three times and drops it, and the client's other reply is read all along.
func TestAReplyStuckBeforeTheDeployIsClearedAfterIt(t *testing.T) {
	eachBackend(t, func(t *testing.T, open func() Backends) {
		fake := newGitHubFake(t)
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		logs := &logBuffer{}
		c := githubClient(true)
		backends := open()
		old := githubFakePlatform(t, backends, fake, clock, logs)
		st := seatOf(t, old, c, githubTarget, "run", "next")
		deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
		deliverAll(t, st, githubTarget, runEvents("next", githubTarget))
		rows := pollRowsOf(t, old, c)
		if len(rows) != 2 {
			t.Fatalf("poll rows: %d", len(rows))
		}
		stuck := slices.IndexFunc(rows, func(r state.Item[surfaceRecord]) bool { return strings.Contains(r.Value.Message, "comment=7603699736") })
		if stuck < 0 {
			t.Fatalf("no poll row for the reply: %+v", rows)
		}
		// The old code wrote its cursor in front of the row, then never again.
		front := ""
		if stuck > 0 {
			front = rows[stuck-1].Key
		}
		if err := old.surfaceRecords.table.Put(c.Tenant, "cursor:"+surfaceHash(c.ID), surfaceRecord{Updated: clock.now().Add(-time.Hour), Cursor: front}); err != nil {
			t.Fatal(err)
		}
		fake.set(func(f *githubFake) { f.gone[replySubject] = true })

		deployed := githubFakePlatform(t, backends, fake, clock, logs)
		again := seatOf(t, deployed, c, githubTarget)
		if errs := ticks(t, deployed, again, clock, 600); len(errs) != 0 {
			t.Fatal(errs[0])
		}
		if got := fake.count(replyReactions); got != feedbackGoneAfter {
			t.Fatalf("the reply deleted before the deploy was read %d times; want %d", got, feedbackGoneAfter)
		}
		if got := pollRows(t, deployed, c); got != 1 {
			t.Fatalf("poll rows: %d, want the live reply alone", got)
		}
		if got := fake.count(secondReplies); got < 15 {
			t.Fatalf("the live reply was read %d times in ten minutes", got)
		}
		if lines := logs.lines(replyGoneLogLine); len(lines) != 1 {
			t.Fatalf("gone lines: %d", len(lines))
		}
	})
}

// suggestionReadPeer polls feedback as the connector does for a review
// comment with a suggestion: the reactions page, then a read of the
// suggested file at the pull request's head, which GitHub answers 404 when a
// later commit renamed the file.
type suggestionReadPeer struct {
	Peer
	hc  *http.Client
	url string
}

func (s suggestionReadPeer) PollFeedback(ctx context.Context, a address.Address, page int) (int, error) {
	inner := s.Peer.(interface {
		PollFeedback(context.Context, address.Address, int) (int, error)
	})
	n, err := inner.PollFeedback(ctx, a, page)
	if err != nil {
		return n, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/repos/org/repo/contents/renamed.go?ref=0123456789012345678901234567890123456789", nil)
	resp, err := s.hc.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("github: read file: %d", resp.StatusCode)
	}
	return 0, nil
}

// A 404 for anything but the answer's own reactions says nothing of the
// answer: a live reply is never dropped for it.
func TestA404ForAnotherReadDoesNotDropALiveReply(t *testing.T) {
	fake := newGitHubFake(t)
	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer notFound.Close()
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	logs := &logBuffer{}
	c := githubClient(false)
	p := githubFakePlatform(t, Backends{}, fake, clock, logs)
	st := seatOf(t, p, c, githubTarget, "run")
	deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
	before := pollRows(t, p, c)
	st.peer = suggestionReadPeer{Peer: st.peer, hc: &http.Client{Transport: st.guard.Transport(http.DefaultTransport, github.Classifier{})}, url: notFound.URL}
	errs := ticks(t, p, st, clock, 3600)
	if got := pollRows(t, p, c); got != before {
		t.Fatalf("poll rows %d, want %d: a live reply was dropped for another read's 404", got, before)
	}
	if lines := logs.lines(replyGoneLogLine); len(lines) != 0 {
		t.Fatalf("a live reply was taken for deleted: %s", lines[0])
	}
	if len(errs) == 0 || !strings.Contains(errs[0].Error(), "read file: 404") {
		t.Fatalf("errors: %v", errs)
	}
}

// A read of one reply that fails waits out a backoff on that reply's row
// (30 seconds, doubling to 15 minutes), and the cursor moves on: the
// client's other reply is read all along. The failing reply stays polled,
// and is read again once GitHub recovers.
func TestAFailingReplyBacksOffAloneAndTheOthersAreStillRead(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusForbidden} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			fake := newGitHubFake(t)
			clock := &testClock{at: time.Unix(1_800_000_000, 0)}
			logs := &logBuffer{}
			c := githubClient(false)
			p := githubFakePlatform(t, Backends{}, fake, clock, logs)
			st := seatOf(t, p, c, githubTarget, "r1", "r2")
			deliverAll(t, st, githubTarget, runEvents("r1", githubTarget))
			deliverAll(t, st, githubTarget, runEvents("r2", githubTarget))
			if n := pollRows(t, p, c); n != 2 {
				t.Fatalf("poll rows %d", n)
			}
			fake.set(func(f *githubFake) { f.readFail[replySubject] = status })

			errs := ticks(t, p, st, clock, 3600)
			failing, healthy := fake.count(replyReactions), fake.count(secondReplies)
			t.Logf("in an hour: the failing reply was read %d times, the other %d times", failing, healthy)
			// 0, 30s, 1m30s, 3m30s, 7m30s, 15m30s, 30m30s, 45m30s.
			if failing < 5 || failing > 10 {
				t.Fatalf("the failing reply was read %d times in an hour", failing)
			}
			if healthy < 100 {
				t.Fatalf("the failing reply held the other to %d reads in an hour", healthy)
			}
			if len(errs) != failing || !strings.Contains(errs[0].Error(), "attempt 1, next in 30s") || !strings.Contains(errs[1].Error(), "attempt 2, next in 1m0s") {
				t.Fatalf("%d errors for %d failed reads: %v", len(errs), failing, errs)
			}
			if got := pollRows(t, p, c); got != 2 {
				t.Fatalf("a %d dropped the reply from polling: %d rows", status, got)
			}
			if gone := logs.lines(replyGoneLogLine); len(gone) != 0 {
				t.Fatalf("a %d was taken for a deleted reply: %s", status, gone[0])
			}

			// GitHub recovers: the reply is read again and its row forgets
			// its failures.
			fake.set(func(f *githubFake) { delete(f.readFail, replySubject) })
			n := fake.count(replyReactions)
			if errs := ticks(t, p, st, clock, 16*60); len(errs) != 0 {
				t.Fatalf("a poll after recovery failed: %v", errs[0])
			}
			if fake.count(replyReactions) <= n {
				t.Fatal("the reply was not read again once GitHub recovered")
			}
			for _, row := range pollRowsOf(t, p, c) {
				if row.Value.Failures != 0 || row.Value.Gone != 0 || !row.Value.Retry.IsZero() {
					t.Fatalf("a row after recovery: %+v", row.Value)
				}
			}
		})
	}
}

// One delivery whose state does not decode fails every flush it is part
// of, with an error no provider call explains. It is held alone, for a
// backoff that doubles, and the client's other deliveries are written all
// the while.
func TestOnePoisonedDeliveryIsHeldAloneAndNotTriedOnEveryFlush(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	logs := &logBuffer{}
	inner := deliverystate.NewMemory()
	p := githubFakePlatform(t, Backends{State: state.NewMemory(), DeliveryState: inner}, fake, clock, logs)
	c := githubClient(false)
	st := seatOf(t, p, c, githubTarget, "ok", "poison")
	scope, err := json.Marshal([]string{"github", c.Tenant, clientDeliveryScope(c)})
	if err != nil {
		t.Fatal(err)
	}
	poison := deliverystate.Key{Tenant: c.Tenant, Scope: "comments:" + string(scope), Run: "poison", Channel: githubTarget.String(), Target: githubTarget.String()}
	if err := inner.Update(t.Context(), poison, func([]byte) ([]byte, bool, error) { return []byte(`{"Format":9}`), true, nil }); err != nil {
		t.Fatal(err)
	}
	attempts := func() int { return len(logs.lines("delivery state could not be updated", "run=poison")) }
	created := func() int64 {
		var n int64
		fake.set(func(f *githubFake) { n = f.comment - (deletedReply - 1) })
		return n
	}

	if err := st.flush(t.Context()); err == nil || !strings.Contains(err.Error(), "unsupported state format 9") {
		t.Fatalf("the poisoned delivery's first flush: %v", err)
	}
	// A minute of flushes on a clock that has not moved: held.
	for range 60 {
		if err := st.flush(t.Context()); err != nil {
			t.Fatalf("a held delivery was tried: %v", err)
		}
	}
	if got := attempts(); got != 1 {
		t.Fatalf("the poisoned delivery was tried %d times", got)
	}
	// Its backoff (2s) passes: tried once more, then held for 4s.
	clock.advance(2 * time.Second)
	if err := st.flush(t.Context()); err == nil {
		t.Fatal("the poisoned delivery was not tried after its backoff")
	}

	// Another run's reply is refused once with a 502 and waits its own 2s.
	fake.set(func(f *githubFake) { f.commentStatus = http.StatusBadGateway })
	deliverAll(t, st, githubTarget, runEvents("ok", githubTarget))
	fake.set(func(f *githubFake) { f.commentStatus = 0 })
	if got := created(); got != 0 {
		t.Fatalf("%d comments", got)
	}
	clock.advance(2 * time.Second)
	if err := st.flush(t.Context()); err != nil {
		t.Fatalf("the flush that writes the other reply: %v", err)
	}
	if got := created(); got != 1 {
		t.Fatalf("the other reply was not written while the poisoned one was held: %d comments", got)
	}

	// The platform's own loop, on a clock inside the backoff.
	p.surfaces["github"].put(st)
	ctx, cancel := context.WithTimeout(t.Context(), 2200*time.Millisecond)
	_ = p.flushConnections(ctx)
	cancel()
	if got := attempts(); got != 2 {
		t.Fatalf("the poisoned delivery was tried %d times; want 2", got)
	}
	if got := len(logs.lines("connector flush")); got != 0 {
		t.Fatalf("the loop logged %d failed flushes inside the backoff", got)
	}
}

// A run's status reactions are its own. Another run, another client of the
// same App, a person and another App all react on the same issue; none of
// their reactions is taken for the run's, and the end of one run does not
// remove a reaction another run still shows.
func TestStatusReactionsAreEachDeliverysOwn(t *testing.T) {
	eachBackend(t, func(t *testing.T, open func() Backends) {
		fake := newGitHubFake(t)
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		logs := &logBuffer{}
		backends := open()
		p := githubFakePlatform(t, backends, fake, clock, logs)
		// A person and another App react first, with the same contents.
		fake.seed(targetSubject, "eyes", "octocat", "User", 1)
		fake.seed(targetSubject, "rocket", "octocat", "User", 1)
		fake.seed(targetSubject, "eyes", "other[bot]", "Bot", 2)
		fake.seed(targetSubject, "-1", "other[bot]", "Bot", 2)
		ours := func(when string, want ...string) {
			t.Helper()
			slices.Sort(want)
			got := fake.on(targetSubject)
			if !slices.Equal(got[appLogin], want) {
				t.Fatalf("%s: the App's reactions are %v, want %v", when, got[appLogin], want)
			}
			if !slices.Equal(got["octocat"], []string{"eyes", "rocket"}) || !slices.Equal(got["other[bot]"], []string{"-1", "eyes"}) {
				t.Fatalf("%s: someone else's reactions changed: %v", when, got)
			}
		}
		c := githubClient(true)
		second := githubClient(true)
		second.ID = "second"
		st := seatOf(t, p, c, githubTarget, "a", "b", "c")
		other := seatOf(t, p, second, githubTarget, "x")
		a, b, x := runEvents("a", githubTarget), runEvents("b", githubTarget), runEvents("x", githubTarget)

		deliverAll(t, st, githubTarget, a[:2])
		ours("run a started", "eyes")
		deliverAll(t, st, githubTarget, b[:2])
		deliverAll(t, other, githubTarget, x[:2])
		ours("runs a, b and x started", "eyes")

		// Run a ends. Runs b and x still work: their eyes stay.
		deliverAll(t, st, githubTarget, a[2:])
		ours("run a done, b and x working", "eyes", "rocket")
		if got := fake.count(deleteOnTarget + "1"); got != 0 {
			t.Fatalf("a person's reaction was deleted %d times", got)
		}

		// Run b ends; x still works.
		deliverAll(t, st, githubTarget, b[2:])
		ours("runs a and b done, x working", "eyes", "rocket")

		// x, on the other client, ends: the eyes go, the rocket is shared.
		deliverAll(t, other, githubTarget, x[2:])
		ours("runs a, b and x done", "rocket")

		// Run c fails. Its -1 does not take the rocket of a, b and x.
		cEvents := runEvents("c", githubTarget)
		deliverAll(t, st, githubTarget, cEvents[:2])
		failed := event.Envelope{Tenant: "t", Run: "c", Agent: "reviewer", Channel: githubTarget.String(), Seq: 3, Type: event.TypeFailed, Data: event.Failed{Error: "boom", Terminal: true}, Time: time.Now()}
		deliverAll(t, st, githubTarget, []event.Envelope{failed})
		ours("run c failed", "-1", "rocket")

		// A redelivery and a restart change nothing.
		restarted := githubFakePlatform(t, backends, fake, clock, logs)
		again := seatOf(t, restarted, c, githubTarget)
		deliverAll(t, again, githubTarget, a)
		deliverAll(t, again, githubTarget, []event.Envelope{failed})
		for range 5 {
			flushTimes(t, again, 1)
		}
		ours("after a restart and a redelivery", "-1", "rocket")
	})
}

// A server with no state store configured keeps the owners in memory, as
// it keeps everything else.
func TestStatusReactionsWithNoStateStoreConfigured(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	p := githubFakePlatform(t, Backends{}, fake, clock, &logBuffer{})
	st := seatOf(t, p, githubClient(true), githubTarget, "a")
	deliverAll(t, st, githubTarget, runEvents("a", githubTarget))
	if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"rocket"}) {
		t.Fatalf("a finished run shows %v, want [rocket]", got)
	}
}

// lostOnce forwards every request, and for the first create of a reaction
// returns an error after GitHub created it: the answer is lost.
type lostOnce struct {
	base http.RoundTripper
	mu   sync.Mutex
	done bool
}

func (l *lostOnce) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.base.RoundTrip(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.done && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/reactions") {
		l.done = true
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, errors.New("read: connection reset by peer")
	}
	return resp, err
}

// An eyes of the App that no delivery owns is stale: no run ends on eyes.
// The next delivery on the subject takes it, keeps it while it works and
// removes it when it ends. A final status no delivery owns, an eyes another
// delivery owns, and an eyes of any other account are left alone.
func TestAStaleEyesOfTheAppIsTakenByTheNextDelivery(t *testing.T) {
	newPlatform := func(t *testing.T, fake *githubFake, transport http.RoundTripper) (*Platform, *testClock) {
		t.Helper()
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		p, err := New(Config{Workspace: t.TempDir(), ClientInterval: -1, ClientHTTP: &http.Client{Transport: transport}, Now: clock.now, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Close() })
		return p, clock
	}
	completed := func(run string) []event.Envelope { return runEvents(run, githubTarget)[5:] }

	t.Run("the answer to its create was lost", func(t *testing.T) {
		fake := newGitHubFake(t)
		p, clock := newPlatform(t, fake, &lostOnce{base: fake.client().Transport})
		st := seatOf(t, p, githubClient(true), githubTarget, "a")
		a := runEvents("a", githubTarget)
		deliverAll(t, st, githubTarget, a[:2])
		deliverAll(t, st, githubTarget, a[2:])
		for range 30 {
			clock.advance(time.Minute)
			_ = st.flush(t.Context())
		}
		if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"rocket"}) {
			t.Fatalf("the run ended with %v, want [rocket]", got)
		}
	})

	t.Run("left by a process that stopped or by a run working at the deploy", func(t *testing.T) {
		fake := newGitHubFake(t)
		fake.seed(targetSubject, "eyes", appLogin, "Bot", appUserID)
		fake.seed(targetSubject, "confused", appLogin, "Bot", appUserID)
		fake.seed(targetSubject, "eyes", "octocat", "User", 1)
		// An account that names itself as the App but is not it.
		fake.seed(targetSubject, "eyes", appLogin, "Bot", 777)
		p, _ := newPlatform(t, fake, fake.client().Transport)
		st := seatOf(t, p, githubClient(true), githubTarget, "o")
		deliverAll(t, st, githubTarget, completed("o"))
		got := fake.on(targetSubject)
		if !slices.Equal(got[appLogin], []string{"confused", "eyes", "rocket"}) || !slices.Equal(got["octocat"], []string{"eyes"}) {
			t.Fatalf("reactions: %v; want the stale eyes gone and the rest kept", got)
		}
		if fake.count(deleteOnTarget+"1") != 1 {
			t.Fatalf("the App's stale eyes was not the one removed: %v", fake.counts)
		}
	})

	t.Run("another live delivery's eyes is kept", func(t *testing.T) {
		fake := newGitHubFake(t)
		fake.seed(targetSubject, "eyes", appLogin, "Bot", appUserID)
		p, _ := newPlatform(t, fake, fake.client().Transport)
		st := seatOf(t, p, githubClient(true), githubTarget, "b", "o")
		b := runEvents("b", githubTarget)
		deliverAll(t, st, githubTarget, b[:2])
		if got := fake.count("POST " + targetSubject + "/reactions"); got != 0 {
			t.Fatalf("run b created %d reactions; it should take the stale eyes", got)
		}
		deliverAll(t, st, githubTarget, completed("o"))
		if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"eyes", "rocket"}) {
			t.Fatalf("run o done, run b working: %v", got)
		}
		deliverAll(t, st, githubTarget, b[2:])
		if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"rocket"}) {
			t.Fatalf("runs o and b done: %v", got)
		}
	})
}

// deleteHook runs fn just before the first removal of a reaction reaches
// GitHub.
type deleteHook struct {
	base http.RoundTripper
	mu   sync.Mutex
	fn   func()
}

func (d *deleteHook) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/reactions/") {
		d.mu.Lock()
		fn := d.fn
		d.fn = nil
		d.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	return d.base.RoundTrip(r)
}

// A run that starts while another removes the eyes they share, between its
// release and its removal, gets the eyes back.
func TestARunThatTakesAReactionBeingRemovedGetsItBack(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	hook := &deleteHook{base: fake.client().Transport}
	p, err := New(Config{Workspace: t.TempDir(), Backends: Backends{State: state.NewMemory()}, ClientInterval: -1, ClientHTTP: &http.Client{Transport: hook}, Now: clock.now, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	st := seatOf(t, p, githubClient(true), githubTarget, "a", "b")
	a, b := runEvents("a", githubTarget), runEvents("b", githubTarget)
	deliverAll(t, st, githubTarget, a[:2])
	hook.fn = func() { deliverAll(t, st, githubTarget, b[:2]) }
	deliverAll(t, st, githubTarget, a[2:])
	if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"eyes", "rocket"}) {
		t.Fatalf("run a done, run b working: %v", got)
	}
	deliverAll(t, st, githubTarget, b[2:])
	if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"rocket"}) {
		t.Fatalf("runs a and b done: %v", got)
	}
}

// A scheduled answer goes out through the client's seat, so its status
// reaction is its own like any other delivery's: it does not remove the
// eyes of a run still working on the issue.
func TestAScheduledAnswerKeepsAWorkingRunsReaction(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	p := githubFakePlatform(t, Backends{}, fake, clock, &logBuffer{})
	c, err := p.Clients.Create("t", clients.Client{ID: "app", Name: "GitHub", Surface: clients.GitHub, Enabled: true,
		Identity: clients.Identity{Owners: []string{"org"}}, GitHub: &clients.GitHubOptions{Login: appLogin}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	st := seatOf(t, p, c, githubTarget, "b")
	p.surfaces["github"].put(st)
	deliverAll(t, st, githubTarget, runEvents("b", githubTarget)[:2])

	rev, err := p.Agents.Create(t.Context(), "t", wire.AgentSpec{Name: "reporter", Provider: "offline", Model: "offline", SystemPrompt: "Report."}, "test")
	if err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "schedule-s", Tenant: "t", Agent: "reporter", Origin: runs.OriginManual, Text: "Report.", Actor: event.Actor{ID: "ada"}, At: time.Now(),
		Context: map[string]string{"created_by": "ada", MetaDeliver: DeliverGitHub, MetaDeliverClient: c.ID, MetaDeliverTo: "org/repo#42"}})
	if err := p.Runs.Record("s", tag, rev.Rev); err != nil {
		t.Fatal(err)
	}
	run, ended := p.Runs.End("t", "s", runs.Completed, "Nightly: all green.", "", time.Now())
	if !ended {
		t.Fatal("the scheduled run did not end")
	}
	if err := p.deliverToConnection(t.Context(), run, DeliverGitHub); err != nil {
		t.Fatal(err)
	}
	if got := fake.count("POST /repos/org/repo/issues/42/comments"); got != 1 {
		t.Fatalf("the scheduled answer was not posted: %d comments", got)
	}
	if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, []string{"eyes", "rocket"}) {
		t.Fatalf("scheduled answer posted, run b working: %v", got)
	}
}

// Reactions on an answer that are not a status are feedback, read as GitHub
// lists them: the API keeps owners only inside a status delivery.
func TestFeedbackReadsEveryReactionOnTheAnswer(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	c := githubClient(true)
	p := githubFakePlatform(t, Backends{}, fake, clock, &logBuffer{})
	st := seatOf(t, p, c, githubTarget, "run")
	deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
	fake.seed(replySubject, "+1", "octocat", "User", 1)
	fake.seed(replySubject, "+1", "other[bot]", "Bot", 2)
	fake.seed(replySubject, "-1", appLogin, "Bot", appUserID)
	if errs := ticks(t, p, st, clock, 120); len(errs) != 0 {
		t.Fatal(errs[0])
	}
	if fake.count(replyReactions) == 0 {
		t.Fatal("the answer's reactions were never read")
	}
	ratings, err := p.Feedback.List("t", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ratings) != 1 || ratings[0].Rating != "up" {
		t.Fatalf("ratings: %+v; want the person's +1 alone", ratings)
	}
}
