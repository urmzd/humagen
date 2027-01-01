package platform

import (
	"context"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/push"
	"github.com/urmzd/humagen/pkg/push/pushtest"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// keptMail is a relay that accepts every message and counts them.
type keptMail struct{ n int }

func (r *keptMail) Send(context.Context, notifications.EmailMessage) error { r.n++; return nil }

// asked is a person an agent asks something of, reached in the console, by
// email and on a device, at a time the test sets.
type asked struct {
	*testing.T
	p        *Platform
	who      auth.Principal
	now      time.Time
	mail     *keptMail
	services *pushtest.Services
	question event.Question
}

func newAsked(t *testing.T, st state.Store, kind string, choose func(*prefs.Personal)) *asked {
	t.Helper()
	f := &asked{T: t, now: time.Date(2026, 12, 31, 3, 40, 0, 0, time.UTC), mail: &keptMail{}, services: &pushtest.Services{}}
	pol, err := auth.ParsePolicy("asked", `role admin { allow * on * } grant admin to subject "ada"`)
	if err != nil {
		t.Fatal(err)
	}
	f.p, err = New(Config{Workspace: t.TempDir(), Backends: Backends{State: st}, Policy: pol, Now: func() time.Time { return f.now },
		Email: &EmailConfig{Sender: f.mail, PublicURL: "https://humagen.example.test", Recipients: map[string]map[string]string{"acme": {"ada": "ada@example.test"}}},
		Push:  &PushConfig{Contact: "https://humagen.example.test", Transport: f.services}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.p.Close() })
	if _, err := f.p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "lead", Model: "offline", Provider: "offline", SystemPrompt: "Help"}, "test"); err != nil {
		t.Fatal(err)
	}
	f.who = f.p.byPolicy("acme", "ada")
	f.prefer(choose)
	phone := pushtest.NewBrowser("https://web.push.apple.com/phone")
	if _, err := f.p.AddPushDevice(t.Context(), f.who, push.Subscription{Endpoint: phone.Endpoint, Keys: push.SubscriptionKeys{P256dh: phone.P256dh, Auth: phone.Auth}}); err != nil {
		t.Fatal(err)
	}
	sid := alertTestSession(t, f.p, "a", f.now)
	f.now = f.now.Add(9 * time.Minute)
	tag := wire.NewEvent(wire.Raise{ID: "ask", Tenant: "acme", Agent: "lead", Actor: event.Actor{ID: "ada", User: "ada"}, At: f.now, Text: "Write it", Context: map[string]string{wire.MetaSession: sid}})
	if err := f.p.Runs.Record("r1", tag, 1); err != nil {
		t.Fatal(err)
	}
	f.question = event.Question{ID: "q1", Kind: kind, Agent: "lead", Prompt: "May I write the file?", At: f.now}
	if kind == event.QuestionApproval {
		f.question.Approvers, f.question.SelfApproval = []string{"ada"}, true
	}
	run, err := f.p.Runs.Get("acme", "r1")
	if err != nil {
		t.Fatal(err)
	}
	m, err := f.p.raiseQuestion(t.Context(), run, f.question, "")
	if err != nil {
		t.Fatal(err)
	}
	// It stands for a Normal session alert.
	if a, err := f.p.Alerts.Alerts("acme"); err != nil || len(a) != 1 || a[0].Priority != "normal" || a[0].Projection != m.ID || string(a[0].Kind) != string(m.Kind) {
		t.Fatalf("%s raised %+v, %v", kind, a, err)
	}
	return f
}

func (f *asked) prefer(choose func(*prefs.Personal)) {
	f.Helper()
	own := prefs.DefaultPersonal()
	own.Email = true
	choose(&own)
	if _, err := f.p.Prefs.SetPersonal("acme", "ada", own); err != nil {
		f.Fatal(err)
	}
}

// reached polls the console and runs one pass of email and push, and says
// how the question reached the person at this moment: in the console, as
// mode; and how many emails and pushes went.
func (f *asked) reached() (mode prefs.Delivery, mail, pushed int) {
	f.Helper()
	rows, err := f.p.NativeNotifications(f.who)
	if err != nil || len(rows) > 1 {
		f.Fatalf("console: %+v %v", rows, err)
	}
	if len(rows) == 1 {
		mode = rows[0].Mode
	}
	if mail, err = f.p.DeliverEmailNotifications(f.Context()); err != nil {
		f.Fatal(err)
	}
	if pushed, err = f.p.DeliverPushNotifications(f.Context()); err != nil {
		f.Fatal(err)
	}
	return mode, mail, pushed
}

// An approval or a question an agent asks reaches a person as their own
// setting for approvals or questions says, in the console, by email and on
// their devices, whatever they set for the Normal alert it stands on. Off is
// off, and quiet hours hold it until they end.
func TestWhatAnAgentAsksReachesThePersonAsTheySetForIt(t *testing.T) {
	const none = prefs.Delivery("")
	for kind, setting := range map[string]string{event.QuestionApproval: "approval", event.QuestionChoice: "clarification", event.QuestionReply: "clarification"} {
		for _, c := range []struct {
			name   string
			choose func(*prefs.Personal)
			// now is how it arrives as it is raised, at 03:49, and later
			// when, if then is set, by that time.
			now, later prefs.Delivery
			then       time.Duration
		}{
			{name: "the defaults", choose: func(*prefs.Personal) {}, now: prefs.Immediate},
			{name: "at once with Normal alerts off", choose: func(own *prefs.Personal) { own.Notifications["normal"] = prefs.Off }, now: prefs.Immediate},
			{name: "a digest with Normal alerts at once", choose: func(own *prefs.Personal) {
				own.Notifications[setting], own.Notifications["normal"] = prefs.Digest, prefs.Immediate
			}, now: none, later: prefs.Digest, then: 11 * time.Minute},
			{name: "off with Normal alerts at once", choose: func(own *prefs.Personal) {
				own.Notifications[setting], own.Notifications["normal"] = prefs.Off, prefs.Immediate
			}, now: none, later: none, then: 3 * time.Hour},
			{name: "quiet hours", choose: func(own *prefs.Personal) { own.QuietStart, own.QuietEnd = "03:00", "05:30" }, now: none, later: prefs.Immediate, then: 101 * time.Minute},
			{name: "off in quiet hours", choose: func(own *prefs.Personal) {
				own.Notifications[setting], own.QuietStart, own.QuietEnd = prefs.Off, "03:00", "05:30"
			}, now: none, later: none, then: 3 * time.Hour},
			// Preferences an earlier release saved may name no such setting:
			// the alert's priority decides, as it did for them.
			{name: "not set", choose: func(own *prefs.Personal) { delete(own.Notifications, setting) }, now: none, later: prefs.Digest, then: 11 * time.Minute},
			{name: "not set with Normal alerts off", choose: func(own *prefs.Personal) {
				delete(own.Notifications, setting)
				own.Notifications["normal"] = prefs.Off
			}, now: none, later: none, then: 3 * time.Hour},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
					f := newAsked(t, open(t), kind, c.choose)
					check := func(when string, want prefs.Delivery) {
						t.Helper()
						sends := 0
						if want != none {
							sends = 1
						}
						if mode, mail, pushed := f.reached(); mode != want || mail != sends || pushed != sends {
							t.Errorf("%s: console %q, %d emails, %d pushes; want %q and %d each", when, mode, mail, pushed, want, sends)
						}
					}
					check("as it is asked", c.now)
					if c.then != 0 {
						f.now = f.now.Add(c.then - time.Second)
						if mode, mail, pushed := f.reached(); c.later != none && (mode != none || mail+pushed != 0) {
							t.Errorf("before it is due: console %q, %d emails, %d pushes", mode, mail, pushed)
						}
						f.now = f.now.Add(time.Second)
						check("once it is due", c.later)
					}
				})
			})
		}
	}
}

// Turning approvals or questions off, while one waits for its digest or for
// quiet hours to end, holds it back everywhere, one kept from before the
// person had such a setting included.
func TestWhatAnAgentAskedIsHeldBackOnceTurnedOff(t *testing.T) {
	for kind, setting := range map[string]string{event.QuestionApproval: "approval", event.QuestionReply: "clarification"} {
		for name, choose := range map[string]func(*prefs.Personal){
			"digest":  func(own *prefs.Personal) { own.Notifications[setting] = prefs.Digest },
			"quiet":   func(own *prefs.Personal) { own.QuietStart, own.QuietEnd = "03:00", "05:30" },
			"not set": func(own *prefs.Personal) { delete(own.Notifications, setting) },
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				f := newAsked(t, state.NewMemory(), kind, choose)
				if mode, mail, pushed := f.reached(); mode != "" || mail+pushed != 0 {
					t.Fatalf("early: console %q, %d emails, %d pushes", mode, mail, pushed)
				}
				f.prefer(func(own *prefs.Personal) { own.Notifications[setting] = prefs.Off })
				f.now = f.now.Add(3 * time.Hour)
				if mode, mail, pushed := f.reached(); mode != "" || mail+pushed != 0 {
					t.Fatalf("after it was turned off: console %q, %d emails, %d pushes", mode, mail, pushed)
				}
			})
		}
	}
}
