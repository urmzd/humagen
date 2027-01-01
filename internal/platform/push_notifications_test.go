package platform_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/push"
	"github.com/urmzd/humagen/pkg/push/pushtest"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

const pushPolicy = `role reader { allow read on * } role answers { allow * on * } grant reader to subject "ada" grant reader to subject "ben" grant answers to subject "boss"`

// pushFixture is a deployment that sends push notifications to services a
// test answers for, at a time the test sets.
type pushFixture struct {
	*testing.T
	p        *platform.Platform
	cfg      platform.Config
	services *pushtest.Services
	now      time.Time
}

func newPushFixture(t *testing.T, st state.Store, policy string) *pushFixture {
	t.Helper()
	f := &pushFixture{T: t, services: &pushtest.Services{}, now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	pol, err := auth.ParsePolicy("push-test", policy)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg = platform.Config{Workspace: t.TempDir(), Backends: platform.Backends{State: st}, Now: func() time.Time { return f.now }, Policy: pol,
		Push: &platform.PushConfig{Contact: "https://humagen.example.test", Transport: f.services}}
	f.p = f.open()
	return f
}

// open is another process on the same state.
func (f *pushFixture) open() *platform.Platform {
	f.Helper()
	p, err := platform.New(f.cfg)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = p.Close() })
	return p
}

func (f *pushFixture) who(subject string, roles ...auth.Role) auth.Principal {
	return auth.Principal{Kind: auth.User, Tenant: tenant, Subject: subject, Roles: roles}.WithPolicy(f.cfg.Policy)
}

func subscribed(b pushtest.Browser) push.Subscription {
	return push.Subscription{Endpoint: b.Endpoint, Keys: push.SubscriptionKeys{P256dh: b.P256dh, Auth: b.Auth}}
}

// turnOn registers a browser for a person and drops the message that says so.
func (f *pushFixture) turnOn(who auth.Principal, b pushtest.Browser) string {
	f.Helper()
	id, err := f.p.AddPushDevice(f.Context(), who, subscribed(b))
	if err != nil {
		f.Fatal(err)
	}
	f.services.Take()
	return id
}

func (f *pushFixture) raise(id, to, subject string) string {
	f.Helper()
	m, _, err := f.p.Inbox.Raise(tenant, id, inbox.Message{Kind: inbox.KindAlert, To: to, Subject: subject, Parts: []inbox.Part{{Type: inbox.PartAlert, Alert: &inbox.AlertPart{ID: id, Rule: "rule", Kind: "run_failed", Severity: "warning", Title: "Alert"}}}}, f.now)
	if err != nil {
		f.Fatal(err)
	}
	return m.ID
}

func (f *pushFixture) prefer(subject string, change func(*prefs.Personal)) {
	f.Helper()
	own := prefs.DefaultPersonal()
	own.Notifications["alert"] = prefs.Immediate
	// What a test reads is which update came, so it asks for details.
	own.NotificationDetails = true
	change(&own)
	if _, err := f.p.Prefs.SetPersonal(tenant, subject, own); err != nil {
		f.Fatal(err)
	}
}

// deliver runs one pass and says how many deliveries reached someone.
func (f *pushFixture) deliver(want int) []pushtest.Sent {
	f.Helper()
	n, err := f.p.DeliverPushNotifications(f.Context())
	if err != nil || n != want {
		f.Fatalf("delivered %d, %v, want %d", n, err, want)
	}
	return f.services.Take()
}

type shown struct {
	ID, Title, Body, URL string
	Badge                int
}

func (f *pushFixture) read(b pushtest.Browser, s pushtest.Sent) shown {
	f.Helper()
	text, err := b.Read(s.Body)
	if err != nil {
		f.Fatal(err)
	}
	var out shown
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		f.Fatal(err)
	}
	return out
}

func everyPreference(*prefs.Personal) {}

func TestAPushReachesEveryDeviceOnceAndSaysWhatHappened(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		f := newPushFixture(t, open(t), pushPolicy)
		ada := f.who("ada", "reader")
		f.prefer("ada", everyPreference)
		phone, laptop := pushtest.NewBrowser("https://web.push.apple.com/phone"), pushtest.NewBrowser("https://fcm.googleapis.com/fcm/send/laptop")

		// What waited before they turned it on stays in the inbox.
		f.raise("before", "ada", "Old news")
		f.now = f.now.Add(time.Minute)
		if _, err := f.p.AddPushDevice(t.Context(), ada, subscribed(phone)); err != nil {
			t.Fatal(err)
		}
		hello := f.services.Take()
		if len(hello) != 1 {
			t.Fatalf("turning it on sent %d messages, want the one that says so", len(hello))
		}
		if got := f.read(phone, hello[0]); got.Title != "Humagen" || got.Body != "Notifications are on for this device." || got.URL != "/" {
			t.Fatalf("the first notification: %+v", got)
		}
		f.turnOn(ada, laptop)
		// Saying it is still there sends nothing.
		if _, err := f.p.AddPushDevice(t.Context(), ada, subscribed(phone)); err != nil || len(f.services.Take()) != 0 {
			t.Fatal("a known device was told again")
		}
		if sent := f.deliver(0); len(sent) != 0 {
			t.Fatal("an update from before was pushed")
		}

		f.now = f.now.Add(time.Minute)
		id := f.raise("one", "ada", "The nightly report\nfailed")
		f.raise("not-hers", "ben", "Ben's own")
		sent := f.deliver(1)
		if len(sent) != 2 {
			t.Fatalf("%d messages, want one a device", len(sent))
		}
		for _, s := range sent {
			b := phone
			if s.Endpoint == laptop.Endpoint {
				b = laptop
			}
			got := f.read(b, s)
			if got.Body != "The nightly report failed" || got.URL != "/alerts/updates?message="+id || got.ID == "" || s.Header.Get("Topic") != got.ID || s.Header.Get("Urgency") != "high" {
				t.Fatalf("%+v %v", got, s.Header)
			}
		}
		// Another process, and a restart, send nothing again.
		f.p = f.open()
		f.now = f.now.Add(time.Hour)
		if sent := f.deliver(0); len(sent) != 0 {
			t.Fatal("sent twice")
		}
		// It is still in the console, unread.
		if rows, err := f.p.NativeNotifications(ada); err != nil || len(rows) != 2 {
			t.Fatalf("the console holds %d, %v", len(rows), err)
		}
	})
}

func TestAPushIsHeldByQuietHoursAndADigestIsOne(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	phone := pushtest.NewBrowser("https://web.push.apple.com/phone")
	f.turnOn(f.who("ada", "reader"), phone)
	f.now = f.now.Add(time.Minute)
	f.prefer("ada", func(own *prefs.Personal) { own.Timezone, own.QuietStart, own.QuietEnd = "UTC", "11:00", "14:00" })
	f.raise("quiet", "ada", "While they sleep")
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("pushed in quiet hours")
	}
	f.now = f.now.Add(2*time.Hour + time.Minute)
	if sent := f.deliver(1); len(sent) != 1 || f.read(phone, sent[0]).Body != "While they sleep" {
		t.Fatalf("after quiet hours: %d messages", len(sent))
	}

	f.prefer("ada", func(own *prefs.Personal) { own.Notifications["alert"] = prefs.Digest })
	f.raise("a", "ada", "First")
	f.raise("b", "ada", "Second")
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("a digest was sent early")
	}
	f.now = f.now.Add(2 * time.Hour)
	sent := f.deliver(1)
	if len(sent) != 1 {
		t.Fatalf("a digest is %d messages", len(sent))
	}
	if got := f.read(phone, sent[0]); got.Body != "2 updates" || got.URL != "/alerts/updates" || sent[0].Header.Get("Urgency") != "" {
		t.Fatalf("the digest: %+v %v", got, sent[0].Header)
	}
	f.prefer("ada", func(own *prefs.Personal) { own.Notifications["alert"] = prefs.Off })
	f.raise("off", "ada", "Not wanted")
	f.now = f.now.Add(2 * time.Hour)
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("pushed what they turned off")
	}
}

func TestAPushThatFailsIsTriedAgainAndADeviceThatIsGoneIsForgotten(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	ada := f.who("ada", "reader")
	f.prefer("ada", everyPreference)
	phone, laptop := pushtest.NewBrowser("https://web.push.apple.com/phone"), pushtest.NewBrowser("https://fcm.googleapis.com/fcm/send/laptop")
	f.turnOn(ada, phone)
	f.now = f.now.Add(time.Minute)
	f.raise("one", "ada", "Try again")
	f.services.Answer = func(string) (int, string, error) { return http.StatusServiceUnavailable, "", nil }
	if n, err := f.p.DeliverPushNotifications(t.Context()); err == nil || n != 0 {
		t.Fatalf("a refused push was delivered: %d %v", n, err)
	}
	first := f.read(phone, f.services.Take()[0])
	// Not hammered: the next try is a minute later, under the same ID.
	f.now = f.now.Add(5 * time.Second)
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("tried again at once")
	}
	f.services.Answer = nil
	f.now = f.now.Add(2 * time.Minute)
	if sent := f.deliver(1); len(sent) != 1 || f.read(phone, sent[0]).ID != first.ID {
		t.Fatalf("the second try sent %d", len(sent))
	}

	// One device is gone and the other has it: delivered, and only the other
	// is sent the next.
	f.turnOn(ada, laptop)
	f.now = f.now.Add(time.Minute)
	f.raise("two", "ada", "Second")
	f.services.Answer = func(endpoint string) (int, string, error) {
		if endpoint == phone.Endpoint {
			return http.StatusGone, "", nil
		}
		return http.StatusCreated, "", nil
	}
	if sent := f.deliver(1); len(sent) != 2 {
		t.Fatalf("%d messages", len(sent))
	}
	f.now = f.now.Add(time.Minute)
	f.raise("three", "ada", "Third")
	if sent := f.deliver(1); len(sent) != 1 || sent[0].Endpoint != laptop.Endpoint {
		t.Fatalf("the device that is gone was sent to: %d", len(sent))
	}
	// The last one goes too: nothing is due and nothing is an error.
	f.services.Answer = func(string) (int, string, error) { return http.StatusNotFound, "", nil }
	f.now = f.now.Add(time.Minute)
	f.raise("four", "ada", "Fourth")
	f.deliver(0)
	f.now = f.now.Add(time.Hour)
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("sent to nobody's device")
	}
}

func TestAPushServiceDownForDaysIsNotMadeUpForAllAtOnce(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	f.prefer("ada", everyPreference)
	f.turnOn(f.who("ada", "reader"), pushtest.NewBrowser("https://web.push.apple.com/phone"))
	f.now = f.now.Add(time.Minute)
	f.services.Answer = func(string) (int, string, error) { return 0, "", errors.New("no route") }
	f.raise("one", "ada", "Days ago")
	if _, err := f.p.DeliverPushNotifications(t.Context()); err == nil {
		t.Fatal("want the failure")
	}
	f.services.Take()
	f.services.Answer = nil
	f.now = f.now.Add(72 * time.Hour)
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("a three-day-old update was pushed")
	}
}

func TestADeviceItsServiceRefusesIsNotKept(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	ada := f.who("ada", "reader")
	for _, status := range []int{http.StatusForbidden, http.StatusGone} {
		f.services.Answer = func(string) (int, string, error) { return status, "", nil }
		if _, err := f.p.AddPushDevice(t.Context(), ada, subscribed(pushtest.NewBrowser("https://web.push.apple.com/phone"))); !errors.Is(err, platform.ErrPushRefused) {
			t.Fatalf("%d: %v", status, err)
		}
	}
	if held, err := f.p.PushDevices.Of(tenant, "ada"); err != nil || len(held) != 0 {
		t.Fatalf("kept %d, %v", len(held), err)
	}
	if _, err := f.p.AddPushDevice(t.Context(), ada, subscribed(pushtest.NewBrowser("https://internal.example.test/hook"))); !errors.Is(err, push.ErrInvalid) {
		t.Fatalf("an address of the caller's choosing: %v", err)
	}
}

func TestPushFollowsTheDeviceAndStopsWhenTurnedOff(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	ada, ben := f.who("ada", "reader"), f.who("ben", "reader")
	f.prefer("ada", everyPreference)
	f.prefer("ben", everyPreference)
	shared := pushtest.NewBrowser("https://web.push.apple.com/shared")
	f.turnOn(ada, shared)
	// Ben signs in on the same phone: Ada's updates never reach it again.
	id := f.turnOn(ben, shared)
	f.now = f.now.Add(time.Minute)
	f.raise("ada", "ada", "For Ada")
	f.raise("ben", "ben", "For Ben")
	if sent := f.deliver(1); len(sent) != 1 || f.read(shared, sent[0]).Body != "For Ben" {
		t.Fatalf("%d messages reached the phone", len(sent))
	}
	// Ada cannot turn Ben's off, and Ben can.
	if err := f.p.RemovePushDevice(ada, id); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	f.raise("ben-2", "ben", "Still on")
	f.deliver(1)
	if err := f.p.RemovePushDevice(ben, id); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	f.raise("ben-3", "ben", "Off")
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("pushed after it was turned off")
	}
}

func TestPushNeedsStandingPermissionsAndADeploymentThatSends(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	phone := subscribed(pushtest.NewBrowser("https://web.push.apple.com/phone"))
	// Someone whose role came with their sign-in alone cannot be checked
	// again once they are away.
	for name, who := range map[string]auth.Principal{
		"by sign-in only": f.who("grace", "reader"),
		"a machine":       {Kind: auth.Machine, Tenant: tenant, Subject: "ada"},
	} {
		if _, err := f.p.PushKey(who); !errors.Is(err, platform.ErrPushUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := f.p.AddPushDevice(t.Context(), who, phone); !errors.Is(err, platform.ErrPushUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	one, err := f.p.PushKey(f.who("ada", "reader"))
	if err != nil {
		t.Fatal(err)
	}
	if two, err := f.open().PushKey(f.who("ben", "reader")); err != nil || (two == one) != (f.cfg.Backends.State != nil) {
		t.Fatalf("keys %s and %s, %v", one, two, err)
	}

	f.cfg.Push = nil
	off := f.open()
	if _, err := off.PushKey(f.who("ada", "reader")); !errors.Is(err, platform.ErrPushUnavailable) {
		t.Fatalf("a deployment that sends none: %v", err)
	}
	if n, err := off.DeliverPushNotifications(t.Context()); n != 0 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	f.cfg.Push = &platform.PushConfig{Contact: "http://localhost:8080"}
	if p, err := platform.New(f.cfg); err == nil {
		_ = p.Close()
		t.Fatal("a contact no push service takes was accepted")
	}
}

func TestSomeoneRemovedIsSentNothingMore(t *testing.T) {
	st := state.NewMemory()
	directory, err := people.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	id, err := directory.SignIn(t.Context(), tenant, "https://id.example.test", "ada")
	if err != nil {
		t.Fatal(err)
	}
	f := newPushFixture(t, st, `role reader { allow read on * } grant reader to subject "`+id+`"`)
	f.cfg.RequirePrimaryPerson = true
	f.p = f.open()
	f.prefer(id, everyPreference)
	f.turnOn(f.who(id, "reader"), pushtest.NewBrowser("https://web.push.apple.com/phone"))
	f.raise("before", id, "Before")
	if sent := f.deliver(1); len(sent) != 1 {
		t.Fatalf("sent %d while they were active", len(sent))
	}

	// The policy still names them: it is the sign-in that was disabled.
	if err := people.DisableSignIn(t.Context(), st, tenant, id); err != nil {
		t.Fatal(err)
	}
	f.raise("after", id, "After")
	f.now = f.now.Add(time.Hour)
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatalf("someone removed was sent %d", len(sent))
	}
	if _, err := f.p.PushKey(f.who(id, "reader")); !errors.Is(err, platform.ErrPushUnavailable) {
		t.Fatalf("someone removed may still turn it on: %v", err)
	}
}

func TestAPushIsNeverSentPastWhatThePersonMayStillSee(t *testing.T) {
	st := state.NewMemory()
	f := newPushFixture(t, st, pushPolicy)
	f.prefer("ada", everyPreference)
	f.turnOn(f.who("ada", "reader"), pushtest.NewBrowser("https://web.push.apple.com/phone"))
	f.now = f.now.Add(time.Minute)
	f.raise("one", "ada", "Secret")
	// The grant is taken away before the pass.
	pol, err := auth.ParsePolicy("push-test", `role reader { allow read on * } grant reader to subject "ben"`)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.Policy = pol
	f.p = f.open()
	if sent := f.deliver(0); len(sent) != 0 {
		t.Fatal("pushed to someone with no permissions")
	}
	// Nothing an update says is kept by the queue, and no device in the clear
	// outside its own store.
	rows, err := st.Load(t.Context(), "push_notifications")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if text := string(row.Value); strings.Contains(text, "Secret") || strings.Contains(text, "push.apple.com") {
			t.Fatalf("the queue holds %s", text)
		}
	}
}

// Anyone near a locked phone reads what a push says, and a subject may hold
// an agent's own words: unless the person asked for details, no push says
// more than what kind of update came.
func TestAPushSaysOnlyItsKindUnlessThePersonAsksForDetails(t *testing.T) {
	const secret = "deployer wants to run terraform_apply"
	kinds := map[inbox.Kind]string{
		inbox.KindAlert:         "An alert needs a look",
		inbox.KindAnnouncement:  "There is a new announcement",
		inbox.KindApproval:      "An approval is waiting",
		inbox.KindArtifact:      "A file is ready",
		inbox.KindBudget:        "A limit needs a look",
		inbox.KindClarification: "A question is waiting",
		inbox.KindFailure:       "Something failed",
		inbox.KindMemory:        "A memory is waiting for review",
		inbox.KindMention:       "Someone mentioned you",
		inbox.KindOperation:     "Work needs a person",
		inbox.KindResult:        "A result is ready",
		inbox.KindSource:        "A source needs a look",
		"new-kind":              "There is a new update",
	}
	own := platform.WordingOf(platform.Wording{})
	for kind, want := range kinds {
		item := platform.NotificationItem{Kind: kind, Subject: secret}
		if got := platform.PushText(own, item, false); got != want {
			t.Errorf("%s says %q, want %q", kind, got, want)
		}
		if got := platform.PushText(own, item, true); got != secret {
			t.Errorf("%s with details says %q", kind, got)
		}
	}

	f := newPushFixture(t, nil, pushPolicy)
	phone := pushtest.NewBrowser("https://web.push.apple.com/phone")
	f.turnOn(f.who("ada", "reader"), phone)
	f.prefer("ada", func(own *prefs.Personal) { own.NotificationDetails = prefs.DefaultPersonal().NotificationDetails })
	f.now = f.now.Add(time.Minute)
	id := f.raise("one", "ada", secret)
	sent := f.deliver(1)
	text, err := phone.Read(sent[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "deployer") || strings.Contains(text, "terraform") {
		t.Fatalf("the push gives the subject away: %s", text)
	}
	// It still opens the update itself.
	if got := f.read(phone, sent[0]); got.Body != "An alert needs a look" || got.URL != "/alerts/updates?message="+id {
		t.Fatalf("%+v", got)
	}
}

func TestALongSubjectIsCutToFit(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	f.prefer("ada", everyPreference)
	phone := pushtest.NewBrowser("https://web.push.apple.com/phone")
	f.turnOn(f.who("ada", "reader"), phone)
	f.now = f.now.Add(time.Minute)
	f.raise("long", "ada", strings.Repeat("\U0001f600<", 80))
	sent := f.deliver(1)
	if got := f.read(phone, sent[0]).Body; len(got) > 210 || !strings.HasSuffix(got, "…") {
		t.Fatalf("%d bytes: %s", len(got), got)
	}
}

func TestTheBadgeCountsWhatWaitsForThem(t *testing.T) {
	f := newPushFixture(t, nil, pushPolicy)
	boss := f.who("boss", "answers")
	f.prefer("boss", everyPreference)
	phone := pushtest.NewBrowser("https://web.push.apple.com/phone")
	f.turnOn(boss, phone)
	f.now = f.now.Add(time.Minute)
	for i := range 3 {
		_, _, err := f.p.Inbox.Raise(tenant, fmt.Sprintf("ask-%d", i), inbox.Message{Kind: inbox.KindApproval, To: "boss", Subject: "May I?", Parts: []inbox.Part{
			{Type: inbox.PartApproval, Question: &inbox.QuestionPart{ID: fmt.Sprintf("q-%d", i), Run: fmt.Sprintf("run-%d", i), Kind: "approval", Agent: "lead", Prompt: "May I?", AskedAt: f.now}}}}, f.now)
		if err != nil {
			t.Fatal(err)
		}
	}
	waiting, err := f.p.Waiting(boss)
	if err != nil || waiting != 3 {
		t.Fatalf("waiting %d, %v", waiting, err)
	}
	sent := f.services.Take()
	n, err := f.p.DeliverPushNotifications(t.Context())
	if err != nil || n == 0 {
		t.Fatalf("%d %v", n, err)
	}
	sent = append(sent, f.services.Take()...)
	for _, s := range sent {
		if got := f.read(phone, s); got.Badge != 3 {
			t.Fatalf("badge %d, want 3", got.Badge)
		}
	}
}
