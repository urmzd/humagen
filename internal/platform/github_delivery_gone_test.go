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

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/pkg/clients"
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
	// readStatus, when set, answers every read of reactions.
	readStatus int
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
	f := &githubFake{counts: map[string]int{}, comment: deletedReply - 1, reactions: map[string][]githubFakeReaction{}, gone: map[string]bool{}}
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
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[]`))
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
		if f.readStatus != 0 {
			w.WriteHeader(f.readStatus)
			_, _ = w.Write([]byte(`{"message":"Server Error"}`))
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
	targetSubject    = "/repos/org/repo/issues/42"
	deleteOnTarget   = "DELETE " + targetSubject + "/reactions/"
	replyGoneLogLine = "platform: a delivered message is gone from its surface"
)

func pollRows(t *testing.T, p *Platform, c clients.Client) int {
	t.Helper()
	rows, _, err := p.surfaceRecords.table.List(c.Tenant, state.Query{Prefix: "poll:" + surfaceHash(c.ID) + ":", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// The defect: humagen[bot]'s reply on a pull request was deleted. Its
// feedback poll read the reply's reactions, GitHub answered 404, and the
// poll returned before it moved its cursor, so every tick of the flush loop
// read the same deleted comment again, for as long as the process ran and
// after every restart. Now the first 404 drops the reply from polling, with
// one log line, and nothing reads it again.
func TestADeletedReplyIsDroppedFromFeedbackPollingAfterOneRead(t *testing.T) {
	eachBackend(t, func(t *testing.T, open func() Backends) {
		fake := newGitHubFake(t)
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		logs := &logBuffer{}
		c := githubClient(true)
		backends := open()
		p := githubFakePlatform(t, backends, fake, clock, logs)
		st := seatOf(t, p, c, githubTarget, "run")
		deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
		if fake.count("POST /repos/org/repo/issues/42/comments") != 1 {
			t.Fatalf("the run's reply was not posted: %v", fake.counts)
		}
		before := pollRows(t, p, c)
		if before == 0 {
			t.Fatal("the reply is not polled for feedback")
		}
		// Someone deletes the reply.
		fake.set(func(f *githubFake) { f.gone[replySubject] = true })

		// Ten minutes of the flush loop's ticks, one a second.
		for range 600 {
			clock.advance(time.Second)
			if err := p.pollSurfaceFeedback(t.Context(), st); err != nil {
				t.Fatalf("a deleted reply is an error of the poll: %v", err)
			}
		}
		if got := fake.count(replyReactions); got != 1 {
			t.Fatalf("the deleted reply was read %d times in ten minutes; want 1", got)
		}
		if got := pollRows(t, p, c); got != before-1 {
			t.Fatalf("poll rows: %d, want %d: the deleted reply is still polled", got, before-1)
		}
		if lines := logs.lines(replyGoneLogLine, "client=app", "run=run", "status=404"); len(lines) != 1 {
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
		for range 120 {
			clock.advance(time.Second)
			if err := restarted.pollSurfaceFeedback(t.Context(), again); err != nil {
				t.Fatal(err)
			}
		}
		if got := fake.count(replyReactions); got != 1 {
			t.Fatalf("after a restart the deleted reply was read %d times in all; want 1", got)
		}
	})
}

// A delivery that was already stuck when the fix is deployed: the reply was
// deleted while the old process polled it, so its poll row is in the store.
// The first poll of the new process reads it once and drops it.
func TestAReplyDeletedBeforeTheDeployIsClearedByTheFirstPoll(t *testing.T) {
	eachBackend(t, func(t *testing.T, open func() Backends) {
		fake := newGitHubFake(t)
		clock := &testClock{at: time.Unix(1_800_000_000, 0)}
		logs := &logBuffer{}
		c := githubClient(true)
		backends := open()
		old := githubFakePlatform(t, backends, fake, clock, logs)
		deliverAll(t, seatOf(t, old, c, githubTarget, "run"), githubTarget, runEvents("run", githubTarget))
		fake.set(func(f *githubFake) { f.gone[replySubject] = true })
		rows := pollRows(t, old, c)

		deployed := githubFakePlatform(t, backends, fake, clock, logs)
		st := seatOf(t, deployed, c, githubTarget)
		for range 60 {
			clock.advance(time.Second)
			if err := deployed.pollSurfaceFeedback(t.Context(), st); err != nil {
				t.Fatal(err)
			}
		}
		if got := fake.count(replyReactions); got != 1 {
			t.Fatalf("the reply deleted before the deploy was read %d times; want 1", got)
		}
		if got := pollRows(t, deployed, c); got != rows-1 {
			t.Fatalf("poll rows: %d, want %d", got, rows-1)
		}
	})
}

// A read GitHub answers with a 5xx may succeed later. It is tried again
// after a backoff that doubles, not on the next tick, and the reply stays
// polled. After six failures in a row the cursor moves on, so one reply
// cannot hold the client's other polls.
func TestAFeedbackPollServerErrorIsRetriedWithBackoff(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	logs := &logBuffer{}
	c := githubClient(false)
	p := githubFakePlatform(t, Backends{}, fake, clock, logs)
	st := seatOf(t, p, c, githubTarget, "run")
	deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
	rows := pollRows(t, p, c)
	if rows != 1 {
		t.Fatalf("poll rows: %d, want the reply alone", rows)
	}
	fake.set(func(f *githubFake) { f.readStatus = http.StatusBadGateway })

	tick := func() error { clock.advance(time.Second); return p.pollSurfaceFeedback(t.Context(), st) }
	reads := func() int { return fake.count(replyReactions) }
	// The cursor's 15 second spacing comes first.
	for range 16 {
		if reads() > 0 {
			break
		}
		_ = tick()
	}
	if got := reads(); got != 1 {
		t.Fatalf("first poll: %d reads", got)
	}
	// 30 seconds, then a minute, then two: no read in between.
	for attempt, wait := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute} {
		for range int(wait/time.Second) - 1 {
			if err := tick(); err != nil {
				t.Fatalf("attempt %d: a poll inside the backoff failed again: %v", attempt+1, err)
			}
		}
		if got := reads(); got != attempt+1 {
			t.Fatalf("attempt %d: %d reads inside the backoff of %s", attempt+1, got, wait)
		}
		err := tick()
		if got := reads(); got != attempt+2 || err == nil || !strings.Contains(err.Error(), "502 Bad Gateway") {
			t.Fatalf("attempt %d: after the backoff of %s: %d reads, error %v", attempt+1, wait, got, err)
		}
	}
	if got := pollRows(t, p, c); got != 1 {
		t.Fatalf("a 5xx dropped the reply from polling: %d rows", got)
	}
	if gone := logs.lines(replyGoneLogLine); len(gone) != 0 {
		t.Fatalf("a 5xx was taken for a deleted reply: %s", gone[0])
	}

	// An hour of failures is a bounded number of reads, and the reply is
	// still polled.
	for range 3600 {
		_ = tick()
	}
	if got := reads(); got > 30 {
		t.Fatalf("%d reads of a failing reply in an hour", got)
	}
	if skipped := logs.lines("skipped until the next pass", "attempts=6"); len(skipped) == 0 {
		t.Fatal("the cursor never moved past a reply that kept failing")
	}

	// GitHub recovers: the next poll reads it, and the cursor's count of
	// failures starts again.
	fake.set(func(f *githubFake) { f.readStatus = 0 })
	n := reads()
	for range 16 * 60 {
		if err := tick(); err != nil {
			t.Fatalf("a poll after recovery failed: %v", err)
		}
	}
	if reads() <= n {
		t.Fatal("the reply was not read again once GitHub recovered")
	}
	cursor, err := p.surfaceRecords.table.Lookup(c.Tenant, "cursor:"+surfaceHash(c.ID))
	if err != nil || cursor.Value.Failures != 0 || !cursor.Value.Retry.IsZero() {
		t.Fatalf("cursor after recovery: %+v, %v", cursor.Value, err)
	}
	if got := pollRows(t, p, c); got != 1 {
		t.Fatalf("poll rows after recovery: %d", got)
	}
}

type failingPeer struct {
	Peer
	calls chan struct{}
}

func (p failingPeer) Flush(context.Context) error {
	p.calls <- struct{}{}
	return errors.New("sink: restore state: unsupported state format 9")
}

// A flush that fails with an error the egress guard did not take care of
// (here a row that does not decode) is tried again after a backoff, not on
// every tick of the loop.
func TestTheFlushLoopDoesNotSpinOnAFailingDelivery(t *testing.T) {
	peer := failingPeer{calls: make(chan struct{}, 16)}
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	logs := &logBuffer{}
	p := &Platform{log: slog.New(slog.NewTextHandler(logs, nil)), now: clock.now, surfaces: map[string]*surface{
		"github": {seats: []*seat{{client: clients.Client{ID: "app"}, peer: peer}}},
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.flushConnections(ctx) }()
	calls := 0
	logged := func() int { return len(logs.lines("connector flush", "unsupported state format 9")) }
	wait := func(within time.Duration) bool {
		select {
		case <-peer.calls:
			calls++
		case <-time.After(within):
			return false
		}
		// The loop sets the backoff before it logs the failure. The clock
		// moves only after that, so the backoff is measured from the call.
		for deadline := time.Now().Add(5 * time.Second); logged() < calls; {
			if time.Now().After(deadline) {
				t.Fatalf("failed flush %d was not logged", calls)
			}
			time.Sleep(10 * time.Millisecond)
		}
		return true
	}
	if !wait(3 * time.Second) {
		t.Fatal("the loop never flushed")
	}
	// Three ticks on a clock that has not moved: the backoff holds them.
	if wait(3500 * time.Millisecond) {
		t.Fatalf("a failing flush was tried again on the next tick: %d calls", calls)
	}
	// The backoff (two seconds) passes, and the flush is tried once more.
	clock.advance(2 * time.Second)
	if !wait(3 * time.Second) {
		t.Fatal("the flush was not tried again after its backoff")
	}
	// The second failure waits twice as long.
	clock.advance(2 * time.Second)
	if wait(2500 * time.Millisecond) {
		t.Fatal("the second backoff did not double")
	}
	clock.advance(2 * time.Second)
	if !wait(3 * time.Second) {
		t.Fatal("the flush was not tried after its doubled backoff")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := len(logs.lines("connector flush", "unsupported state format 9")); got != calls {
		t.Fatalf("%d log lines for %d failed flushes", got, calls)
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
		others := func() {
			t.Helper()
			got := fake.on(targetSubject)
			if !slices.Equal(got["octocat"], []string{"eyes", "rocket"}) || !slices.Equal(got["other[bot]"], []string{"-1", "eyes"}) {
				t.Fatalf("someone else's reactions changed: %v", got)
			}
		}
		ours := func(when string, want ...string) {
			t.Helper()
			slices.Sort(want)
			if got := fake.on(targetSubject)[appLogin]; !slices.Equal(got, want) {
				t.Fatalf("%s: the App's reactions are %v, want %v", when, got, want)
			}
			others()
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

// Reactions on an answer that are not a status are feedback, read as GitHub
// lists them: the API keeps owners only inside a status delivery.
func TestFeedbackReadsEveryReactionOnTheAnswer(t *testing.T) {
	fake := newGitHubFake(t)
	clock := &testClock{at: time.Unix(1_800_000_000, 0)}
	logs := &logBuffer{}
	c := githubClient(true)
	p := githubFakePlatform(t, Backends{}, fake, clock, logs)
	st := seatOf(t, p, c, githubTarget, "run")
	deliverAll(t, st, githubTarget, runEvents("run", githubTarget))
	fake.seed(replySubject, "+1", "octocat", "User", 1)
	fake.seed(replySubject, "+1", "other[bot]", "Bot", 2)
	fake.seed(replySubject, "-1", appLogin, "Bot", appUserID)
	for range 120 {
		clock.advance(time.Second)
		if err := p.pollSurfaceFeedback(t.Context(), st); err != nil {
			t.Fatal(err)
		}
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
