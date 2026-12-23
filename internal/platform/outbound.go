package platform

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/threads"
)

// Bounds of the workers that reach people away from the console.
const (
	// outboundEvery is how often the leader looks for people with something due.
	outboundEvery = 5 * time.Second
	// outboundSweepEvery is how long a person may go unchecked: each pass
	// checks a slice of them, so all are checked within it, which catches
	// what no inbox change announces (a snooze that ended) and a change
	// notice that was missed.
	outboundSweepEvery = 15 * time.Minute
	// outboundClaim is how long a process holds a person it sends to.
	outboundClaim = 5 * time.Minute
	// maxOutboundWakes is the most changed messages kept for a workspace
	// between passes; past it, the next pass checks everyone there.
	maxOutboundWakes = 4096
	// outboundWakeAllEvery is how often a change no one person is named for
	// (a message to a role, a project or everyone, outside a private
	// session) may check everyone in its workspace.
	outboundWakeAllEvery = time.Minute
)

// outbound is one way an update reaches a person who is not in the console,
// such as email or push. Each keeps its own queue (pkg/notifications) and
// says who it may send to and how one delivery is sent. What they share is
// here: who is checked and when, one process a person at a time, and a last
// look at the person's access, settings and quiet hours before each send.
type outbound struct {
	p *Platform
	// name says which in a log line, a claim and the read audit.
	name    string
	store   *notifications.Store
	workers int
	// people is everyone it may send to now, by workspace.
	people func() (map[string]map[string]bool, error)
	// allowed is whether a person takes what it sends: their standing
	// permissions and their own setting.
	allowed func(who auth.Principal, own prefs.Personal) bool
	// since is the oldest update it tells a person of. Nil is all that is kept.
	since func(tenant, subject string) (time.Time, error)
	// send sends one delivery, holding only what the person may still see. An
	// error leaves it due again; errNobody says there is nowhere to send to.
	send func(ctx context.Context, who auth.Principal, d Notification) error

	mu    sync.Mutex
	owner string
	// known is who the last pass could send to; someone new is checked at once.
	known  map[string]map[string]bool
	cursor int
	// allAt is when a change no one person was named for last checked
	// everyone in a workspace, and allPending one waiting to.
	allAt      map[string]time.Time
	allPending map[string]bool
	// retry is when someone a send failed for is tried again. The sweep
	// comes round to a few people every pass, and must not bring it forward.
	retry  map[outboundPerson]time.Time
	wakes  outboundWakes
	stops  map[string]func()
	closed bool
}

// errNobody reports a person with nowhere to be sent to any more.
var errNobody = errors.New("platform: nowhere to send to")

// outboundPerson is one of the people a worker sends to.
type outboundPerson struct{ tenant, subject string }

// outboundWakes is what the inbox's notices said changed since the worker
// last looked, by workspace: the messages, or, past maxOutboundWakes, that
// everyone there is to be checked.
type outboundWakes struct {
	mu  sync.Mutex
	ids map[string]map[string]bool
	all map[string]bool
}

func (w *outboundWakes) add(tenant, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.all[tenant] {
		return
	}
	if len(w.ids[tenant]) >= maxOutboundWakes {
		w.all[tenant] = true
		delete(w.ids, tenant)
		return
	}
	if w.ids[tenant] == nil {
		w.ids[tenant] = map[string]bool{}
	}
	w.ids[tenant][id] = true
}

// take returns what was collected and starts again.
func (w *outboundWakes) take() (map[string][]string, map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ids := make(map[string][]string, len(w.ids))
	for tenant, set := range w.ids {
		for id := range set {
			ids[tenant] = append(ids[tenant], id)
		}
		slices.Sort(ids[tenant])
	}
	all := w.all
	w.ids, w.all = map[string]map[string]bool{}, map[string]bool{}
	return ids, all
}

// open makes a worker ready. It watches a workspace's inbox from its first
// pass with someone to send to there, so only the leader, which runs the
// passes, collects anything.
func (o *outbound) open() {
	o.owner = o.name + "-" + rand.Text()
	o.known = map[string]map[string]bool{}
	o.allAt, o.allPending = map[string]time.Time{}, map[string]bool{}
	o.wakes.ids, o.wakes.all = map[string]map[string]bool{}, map[string]bool{}
	o.stops = map[string]func(){}
	o.retry = map[outboundPerson]time.Time{}
}

// close stops watching. A pass under way ends first.
func (o *outbound) close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	for _, stop := range o.stops {
		stop()
	}
	clear(o.stops)
	return nil
}

// watch collects the notices of a workspace's inbox for the next pass.
func (o *outbound) watch(tenant string) {
	if o.stops[tenant] != nil || o.closed {
		return
	}
	notices, stop := o.p.Inbox.Watch(tenant)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case n := <-notices:
				o.wakes.add(tenant, n.ID)
			case <-done:
				return
			}
		}
	}()
	o.stops[tenant] = func() {
		stop()
		close(done)
	}
}

// outboundAudience is who a message may be for: the people it names; for one
// to nobody in particular in a private session, the people in that session;
// or everyone, when it is addressed to a role, a project or nobody in
// particular elsewhere. Whether each may read it is their poll's to decide;
// this only picks whom to check.
func (p *Platform) outboundAudience(tenant string, m inbox.Message) ([]string, bool) {
	if m.To != "" {
		return []string{m.To}, false
	}
	if len(m.Audience) == 0 {
		if m.Source.Thread == "" {
			return nil, true
		}
		th, err := p.Threads.Get(tenant, m.Source.Thread)
		if err != nil || th.Visibility != threads.Private {
			return nil, true
		}
		out := []string{th.CreatedBy}
		for _, part := range th.Participants {
			if part.Kind == threads.Person {
				out = append(out, part.Name)
			}
		}
		return out, false
	}
	out := make([]string, 0, len(m.Audience))
	for _, a := range m.Audience {
		if strings.HasPrefix(a, "role:") || strings.HasPrefix(a, "project:") || strings.HasPrefix(a, "owners:") {
			return nil, true
		}
		out = append(out, a)
	}
	return out, false
}

// wake marks due, in the shared due index, the people the changed messages
// may concern, anyone new, and a slice of everyone in turn
// (outboundSweepEvery), so a pass sends to whoever has something due and
// never checks everyone.
func (o *outbound) wake(people map[string]map[string]bool, now time.Time) error {
	for tenant, here := range people {
		if len(here) > 0 {
			o.watch(tenant)
		}
	}
	ids, all := o.wakes.take()
	var errs []error
	for tenant, here := range people {
		wake := []string{}
		for subject := range here {
			if !o.known[tenant][subject] {
				wake = append(wake, subject)
			}
		}
		everyone := all[tenant] || o.allPending[tenant]
		if !all[tenant] && len(ids[tenant]) > 0 {
			msgs, err := o.p.Inbox.ByIDs(tenant, ids[tenant])
			if err != nil {
				errs = append(errs, err)
				everyone = true
			}
			for _, m := range msgs {
				named, all := o.p.outboundAudience(tenant, m)
				everyone = everyone || all
				for _, subject := range named {
					if here[subject] {
						wake = append(wake, subject)
					}
				}
			}
		}
		// Everyone is checked for such a change at most once a minute; a
		// change in between waits for that check.
		if everyone {
			if now.Sub(o.allAt[tenant]) >= outboundWakeAllEvery {
				for subject := range here {
					wake = append(wake, subject)
				}
				o.allAt[tenant] = now
				delete(o.allPending, tenant)
			} else {
				o.allPending[tenant] = true
			}
		}
		if len(wake) > 0 {
			if err := o.store.Wake(tenant, wake, now); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		o.known[tenant] = maps.Clone(here)
	}
	for tenant := range o.known {
		if people[tenant] == nil {
			delete(o.known, tenant)
		}
	}
	// The sweep: each pass a slice of everyone, in turn.
	everyone := []outboundPerson{}
	for _, tenant := range slices.Sorted(maps.Keys(people)) {
		for _, subject := range slices.Sorted(maps.Keys(people[tenant])) {
			everyone = append(everyone, outboundPerson{tenant, subject})
		}
	}
	if n := len(everyone); n > 0 {
		slice := max(1, (n*int(outboundEvery/time.Second)+int(outboundSweepEvery/time.Second)-1)/int(outboundSweepEvery/time.Second))
		byTenant := map[string][]string{}
		for range min(slice, n) {
			r := everyone[o.cursor%n]
			o.cursor = (o.cursor + 1) % n
			byTenant[r.tenant] = append(byTenant[r.tenant], r.subject)
		}
		for tenant, subjects := range byTenant {
			if err := o.store.Wake(tenant, subjects, now); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// deliver sends what is due: to each person with work in the due index
// (wake), at most workers at once, whatever how many people there are. A
// person is claimed in the shared state while they are sent to, so two
// processes never send to one person at once, and released with their next
// due time. A delivery keeps its identity across replays, and one that failed
// stays unacknowledged and due. A nil worker sends nothing.
func (o *outbound) deliver(ctx context.Context) (int, error) {
	if o == nil {
		return 0, nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	people, err := o.people()
	if err != nil {
		return 0, err
	}
	now := o.p.now()
	var errs []error
	if err := o.wake(people, now); err != nil {
		errs = append(errs, err)
	}
	jobs := []outboundPerson{}
	for _, tenant := range slices.Sorted(maps.Keys(people)) {
		due, err := o.store.Due(tenant, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, subject := range due {
			if r := (outboundPerson{tenant, subject}); people[tenant][subject] {
				if !now.Before(o.retry[r]) {
					jobs = append(jobs, r)
				}
				continue
			}
			// Nobody it sends to any more: nothing is due for them.
			if err := o.store.Release(tenant, subject, o.owner, now, true); err != nil {
				errs = append(errs, err)
			}
		}
	}
	var mu sync.Mutex
	sent := 0
	queue := make(chan outboundPerson)
	var wg sync.WaitGroup
	for range min(o.workers, len(jobs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range queue {
				n, err := o.one(ctx, r)
				mu.Lock()
				sent += n
				delete(o.retry, r)
				if err != nil {
					errs = append(errs, err)
					o.retry[r] = now.Add(notifications.RetryEvery)
				}
				mu.Unlock()
			}
		}()
	}
	for _, r := range jobs {
		if ctx.Err() != nil {
			break
		}
		queue <- r
	}
	close(queue)
	wg.Wait()
	if ctx.Err() != nil {
		errs = append(errs, ctx.Err())
	}
	return sent, errors.Join(errs...)
}

// one sends one person what is due to them, under a claim, and releases them
// with when they are next due.
func (o *outbound) one(ctx context.Context, r outboundPerson) (int, error) {
	claimed, err := o.store.Claim(r.tenant, r.subject, o.owner, o.p.now(), outboundClaim)
	if err != nil || !claimed {
		return 0, err
	}
	sent, forget, err := o.sendAll(ctx, r)
	if rerr := o.store.Release(r.tenant, r.subject, o.owner, o.p.now(), forget && err == nil); rerr != nil {
		err = errors.Join(err, rerr)
	}
	return sent, err
}

// sendAll sends one person each delivery their queue holds now. It reports
// whether the person may not be sent to at all (forget).
func (o *outbound) sendAll(ctx context.Context, r outboundPerson) (int, bool, error) {
	p := o.p
	who := o.reader(r.tenant, r.subject)
	own, err := p.Prefs.Get(r.tenant, r.subject)
	if err != nil {
		return 0, false, err
	}
	if !o.allowed(who, own.Personal) {
		return 0, true, nil
	}
	var since time.Time
	if o.since != nil {
		if since, err = o.since(r.tenant, r.subject); err != nil {
			return 0, errors.Is(err, errNobody), quietly(err)
		}
	}
	if err := o.store.RecheckPolicy(r.tenant, r.subject, own.Personal, p.now()); err != nil {
		return 0, false, err
	}
	queue, err := p.notificationsFor(who, o.store, since)
	if err != nil {
		return 0, false, err
	}
	sent := 0
	for _, delivery := range queue {
		if ctx.Err() != nil {
			return sent, false, ctx.Err()
		}
		fresh := o.reader(r.tenant, r.subject)
		current, err := p.Prefs.Get(r.tenant, r.subject)
		if err != nil {
			return sent, false, err
		}
		if !o.allowed(fresh, current.Personal) {
			break
		}
		dispatch := current.Personal
		if !notifications.QuietUntil(dispatch, p.now()).IsZero() {
			continue
		}
		reader := p.inboxReader(p.Projects.Tree(r.tenant), fresh)
		// The delivery's messages and the session alerts they stand
		// for are read together, never every alert of the workspace.
		ids := make([]string, 0, len(delivery.Items))
		for _, item := range delivery.Items {
			ids = append(ids, item.Inbox)
		}
		msgs, err := p.Inbox.GetManyAs(r.tenant, ids, reader, nil)
		if err != nil {
			return sent, false, err
		}
		att := newAttention()
		read := make([]inbox.Message, 0, len(msgs))
		for _, m := range msgs {
			read = append(read, m)
		}
		if err := p.attend(r.tenant, read, att); err != nil {
			return sent, false, err
		}
		visible := func(id string) bool {
			m, ok := msgs[id]
			if !ok {
				var err error
				if m, err = p.Inbox.GetAs(r.tenant, id, reader); err != nil {
					return false
				}
				msgs[id] = m
				if err := p.attend(r.tenant, []inbox.Message{m}, att); err != nil {
					return false
				}
			}
			kind, allowed := p.attentionPolicy(p.Seer(fresh), fresh, m, p.now(), att)
			mode := dispatch.NotificationDelivery(kind, p.now())
			return allowed && mode != prefs.Off && (mode != prefs.Digest || delivery.Mode != prefs.Immediate)
		}
		still := delivery
		still.Items = slices.DeleteFunc(slices.Clone(delivery.Items), func(item NotificationItem) bool { return !visible(item.Inbox) })
		if len(still.Items) == 0 {
			continue
		}
		if err := o.send(ctx, fresh, still); err != nil {
			return sent, errors.Is(err, errNobody), quietly(err)
		}
		sent++
		if err := o.store.Ack(r.tenant, r.subject, delivery.ID, visible); err != nil {
			return sent, false, err
		}
	}
	return sent, false, nil
}

// quietly is err, or nil for errNobody: a person who turned it off is no failure.
func quietly(err error) error {
	if errors.Is(err, errNobody) {
		return nil
	}
	return err
}

// run delivers until ctx is done.
func (o *outbound) run(ctx context.Context) error {
	if o == nil {
		return nil
	}
	tick := time.NewTicker(outboundEvery)
	defer tick.Stop()
	for {
		if _, err := o.deliver(ctx); err != nil && ctx.Err() == nil {
			o.p.log.Warn(o.name+" notification delivery failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// reader is a person as the workspace's policy knows them, with nobody signed
// in. It attributes exceptional reads to this worker, while preserving Seer's
// own membership-first and fail-closed governance rule.
func (o *outbound) reader(tenant, subject string) auth.Principal {
	who := o.p.byPolicy(tenant, subject)
	reader := who
	seen := map[[2]string]bool{}
	reader.AuditRead = func(actor, project, thread string) bool {
		if actor != subject {
			return false
		}
		at := Place{Project: project, Thread: thread}
		key := [2]string{project, thread}
		if allowed, ok := seen[key]; ok {
			return allowed
		}
		if len(seen) >= 1000 {
			return false
		}
		allowed := o.p.recordRead(who, at, "worker:"+o.name+"-notifications")
		seen[key] = allowed
		return allowed
	}
	return reader
}
