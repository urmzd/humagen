package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/push"
)

// Push delivery bounds.
const (
	// pushWorkers is how many people are sent push notifications at once.
	pushWorkers = 8
	// pushPeopleEvery is how often the leader reads again who has a device.
	// A device registered with this process is seen at its next pass.
	pushPeopleEvery = time.Minute
	// pushFresh is how old an update may be and still be pushed: past quiet
	// hours and a digest, and short enough that a push service that was
	// down for days is not made up for all at once.
	pushFresh = 48 * time.Hour
	// pushTTL is how long a push service keeps a notification for a device
	// that is off.
	pushTTL = 24 * time.Hour
	// maxPushText is the most of an update's subject a notification says,
	// in bytes.
	maxPushText = 200
	// maxWaiting is the most the badge counts of what waits for an answer:
	// one bounded read, as the console's own count is.
	maxWaiting = 99
)

// Errors.
var (
	// ErrPushUnavailable reports push notifications asked for where the
	// deployment, or the person's standing permissions, give none.
	ErrPushUnavailable = errors.New("push notifications are not available")
	// ErrPushRefused reports a device its push service would not reach.
	ErrPushRefused = errors.New("the push service refused this device")
)

// PushConfig is how push notifications are sent.
type PushConfig struct {
	// Contact is who a push service may write to about this server: an https
	// URL or a mailto: address.
	Contact string
	// Transport is what messages are sent through. Nil is Go's default.
	Transport http.RoundTripper
}

func validatePush(cfg *PushConfig) error {
	if cfg == nil {
		return nil
	}
	if err := push.CheckContact(cfg.Contact); err != nil {
		return fmt.Errorf("platform: %w", err)
	}
	return nil
}

// pushMessage is what the console's service worker is sent
// (apps/console/src/swPush.ts). Badge is what the app's icon shows once it arrives.
type pushMessage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Badge int    `json:"badge"`
}

// pushPeople is who has a device, read again every pushPeopleEvery.
type pushPeople struct {
	mu   sync.Mutex
	held map[string]map[string]bool
	at   time.Time
}

// newPushOut is how push notifications reach the people who turned them on:
// on the shared worker (outbound.go), to every device of theirs. Nil when the
// deployment sends none.
func (p *Platform) newPushOut() *outbound {
	if p.cfg.Push == nil {
		return nil
	}
	return &outbound{
		p: p, name: "push", store: p.PushNotifications, workers: pushWorkers,
		people:  p.pushAudience,
		allowed: func(who auth.Principal, _ prefs.Personal) bool { return p.PushAvailable(who) },
		since:   p.pushSince,
		send:    p.sendPush,
	}
}

// DeliverPushNotifications sends the push notifications that are due and
// returns how many deliveries reached a device (outbound.deliver).
func (p *Platform) DeliverPushNotifications(ctx context.Context) (int, error) {
	return p.pushOut.deliver(ctx)
}

// PushAvailable reports whether push notifications can reach a person: the
// deployment sends them, and the person's standing permissions are known
// without them being signed in, which is how each one is checked before it is
// sent.
func (p *Platform) PushAvailable(who auth.Principal) bool {
	if p.cfg.Push == nil || who.Kind != auth.User || who.Subject == "" {
		return false
	}
	return len(p.byPolicy(who.Tenant, who.Subject).Granted()) > 0
}

// pushClient signs and sends with the deployment's one key.
func (p *Platform) pushClient() (*push.Client, error) {
	p.pushMu.Lock()
	defer p.pushMu.Unlock()
	if p.pushVia != nil {
		return p.pushVia, nil
	}
	key, err := p.PushDevices.Key()
	if err != nil {
		return nil, err
	}
	p.pushVia, err = push.NewClient(key, p.cfg.Push.Contact, p.cfg.Push.Transport)
	return p.pushVia, err
}

// PushKey is what a person's browser subscribes with, or ErrPushUnavailable.
func (p *Platform) PushKey(who auth.Principal) (string, error) {
	if !p.PushAvailable(who) {
		return "", ErrPushUnavailable
	}
	c, err := p.pushClient()
	if err != nil {
		return "", err
	}
	return c.PublicKey(), nil
}

// AddPushDevice turns push notifications on for a person's device and
// returns its ID. A device new to them is sent one at once that says so,
// which proves the whole way there; one its push service will not reach is
// not kept (ErrPushRefused).
func (p *Platform) AddPushDevice(ctx context.Context, who auth.Principal, to push.Subscription) (string, error) {
	if !p.PushAvailable(who) {
		return "", ErrPushUnavailable
	}
	c, err := p.pushClient()
	if err != nil {
		return "", err
	}
	device, added, err := p.PushDevices.Put(who.Tenant, who.Subject, to, p.now())
	if err != nil || !added {
		return device.ID, err
	}
	w := p.wording(who.Tenant)
	waiting, err := p.Waiting(who)
	if err == nil {
		err = sendTo(ctx, c, to, pushMessage{ID: "on", Title: w.Name, Body: w.PushOn, URL: "/", Badge: waiting}, true)
		if err != nil {
			p.log.Warn("a device could not be sent its first push notification", "error", err)
			err = ErrPushRefused
		}
	}
	if err != nil {
		return "", errors.Join(err, p.PushDevices.Remove(who.Tenant, who.Subject, device.ID))
	}
	p.pushTo.forget()
	return device.ID, nil
}

// RemovePushDevice turns push notifications off for one of a person's devices.
func (p *Platform) RemovePushDevice(who auth.Principal, id string) error {
	if who.Kind != auth.User || who.Subject == "" {
		return ErrForbidden
	}
	return p.PushDevices.Remove(who.Tenant, who.Subject, id)
}

func (a *pushPeople) forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.held = nil
}

// pushAudience is everyone with a device, by workspace.
func (p *Platform) pushAudience() (map[string]map[string]bool, error) {
	a := &p.pushTo
	a.mu.Lock()
	defer a.mu.Unlock()
	now := p.now()
	if a.held != nil && now.Sub(a.at) < pushPeopleEvery {
		return a.held, nil
	}
	held := map[string]map[string]bool{}
	err := p.PushDevices.EachTenant(func(tenant string) error {
		people, err := p.PushDevices.People(tenant)
		held[tenant] = people
		return err
	})
	if err != nil {
		return nil, err
	}
	a.held, a.at = held, now
	return held, nil
}

// pushSince is the oldest update a person is pushed: nothing from before
// they turned it on, and nothing older than pushFresh.
func (p *Platform) pushSince(tenant, subject string) (time.Time, error) {
	devices, err := p.PushDevices.Of(tenant, subject)
	if err != nil {
		return time.Time{}, err
	}
	if len(devices) == 0 {
		return time.Time{}, errNobody
	}
	since := p.now().Add(-pushFresh)
	if first := devices[0].Since; first.After(since) {
		since = first
	}
	return since, nil
}

// sendPush sends one delivery to every device a person has. It is delivered
// once one of them has it; a device that is gone is forgotten.
func (p *Platform) sendPush(ctx context.Context, who auth.Principal, d Notification) error {
	c, err := p.pushClient()
	if err != nil {
		return err
	}
	devices, err := p.PushDevices.Of(who.Tenant, who.Subject)
	if err != nil {
		return err
	}
	waiting, err := p.Waiting(who)
	if err != nil {
		return err
	}
	w := p.wording(who.Tenant)
	m := pushMessage{ID: d.ID, Title: w.Name, URL: "/alerts/updates", Badge: waiting}
	if len(d.Items) == 1 {
		m.Body = pushText(w, d.Items[0], p.PreferencesOf(who.Tenant, who.Subject).Personal.NotificationDetails)
		m.URL += "?message=" + url.QueryEscape(d.Items[0].Inbox)
	} else {
		m.Body = strings.ReplaceAll(w.PushMultiple, "{count}", fmt.Sprint(len(d.Items)))
	}
	failed := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, device := range devices {
		wg.Go(func() { failed[i] = sendTo(ctx, c, device.Subscription, m, d.Mode == prefs.Immediate) })
	}
	wg.Wait()
	reached := false
	var errs []error
	for i, err := range failed {
		switch {
		case err == nil:
			reached = true
		case errors.Is(err, push.ErrGone):
			if err := p.PushDevices.Remove(who.Tenant, who.Subject, devices[i].ID); err != nil {
				errs = append(errs, err)
			}
		default:
			errs = append(errs, err)
		}
	}
	switch {
	case reached:
		// Sending it again for a device that failed would show it twice on
		// the ones that have it.
		if len(errs) > 0 {
			p.log.Warn("a push notification did not reach every device", "error", errors.Join(errs...))
		}
		return nil
	case len(errs) == 0:
		return errNobody
	}
	return errors.Join(errs...)
}

// pushText is what a notification says of one update. A locked screen shows
// it to whoever is near, and a subject may hold an agent's own words, so it
// is the update's kind alone unless the person asked for details.
func pushText(w Wording, item NotificationItem, details bool) string {
	if !details {
		if kind, ok := w.PushKinds[item.Kind]; ok {
			return kind
		}
		return w.PushOther
	}
	subject := strings.Join(strings.Fields(item.Subject), " ")
	if len(subject) > maxPushText {
		subject = clip(subject, maxPushText) + "…"
	}
	return subject
}

func sendTo(ctx context.Context, c *push.Client, to push.Subscription, m pushMessage, urgent bool) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.Send(ctx, to, body, push.Options{TTL: pushTTL, Topic: m.ID, Urgent: urgent})
}

// Waiting is how many things wait on a person: the number beside Inbox in the
// console, and on its icon. A held call usually raises an alert too, so the
// two are not added: the larger is the least that surely waits.
func (p *Platform) Waiting(who auth.Principal) (int, error) {
	open := 0
	if who.Can(auth.AlertsRead) {
		var err error
		if open, err = p.WaitingAlerts(who); err != nil {
			return 0, err
		}
	}
	held, _, err := p.InboxPage(who, inbox.Query{Kind: inbox.KindApproval, State: inbox.Open, Limit: maxWaiting})
	if err != nil {
		return 0, err
	}
	asked := 0
	for _, m := range held {
		for _, part := range m.Parts {
			if part.Question != nil && len(part.Actions) > 0 {
				asked++
				break
			}
		}
	}
	return max(open, asked), nil
}

// WaitingAlerts counts the open session alerts addressed to a person, urgent
// or normal, that they may read: one read of the workspace's alerts, which
// hold at most a thousand, and one of the sessions the open ones name.
func (p *Platform) WaitingAlerts(who auth.Principal) (int, error) {
	all, err := p.Alerts.Alerts(who.Tenant)
	if err != nil {
		return 0, err
	}
	now := p.now()
	open := all[:0]
	var sessions, raised []string
	for _, a := range all {
		a = a.View(now)
		if a.Session == "" || a.State != alerts.OpenState || a.Priority == alerts.Low || !AlertFor(a, who) {
			continue
		}
		open = append(open, a)
		sessions, raised = append(sessions, a.Session), append(raised, a.RunID)
	}
	// A count states a fact of every alert in it, so a reader who reads one
	// by exception is recorded for it as it is counted.
	seer := p.Seer(who).Snapshot()
	seer.Read(sessions...)
	seer.ReadRuns(raised...)
	waiting := 0
	for _, a := range open {
		if seer.Alert(a) {
			waiting++
		}
	}
	return waiting, nil
}

// AlertFor reports whether an alert is addressed to a person: by name, by a
// role of theirs, or to everyone.
func AlertFor(a alerts.Alert, who auth.Principal) bool {
	if len(a.Who) == 0 {
		return true
	}
	for _, to := range a.Who {
		if to == who.Subject {
			return true
		}
		for _, role := range who.Roles {
			if to == alerts.RolePrefix+string(role) {
				return true
			}
		}
	}
	return false
}
