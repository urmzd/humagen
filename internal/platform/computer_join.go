package platform

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// The computer a person has by joining a session. It is on without anyone
// starting it: JoinComputer answers the one they already have, or starts it.
// It is theirs alone. Several people in one session each have their own,
// with their own browser sign-ins, and talk to the same agents beside it.
//
// It belongs to the top session, so the person's side threads and the
// sessions of the agents it called show the same one. It starts with what the
// person can read of that session: its files in the work directory, its
// repositories in the project directory and its conversation as text in the
// person's own (ComputerLoaded). Nothing in it is copied back.
//
// Being on costs a sandbox while nobody looks at it, so it ends when nobody
// has been connected for computerIdle, and gives way sooner when someone
// needs its place.

const (
	computerIdle = 15 * time.Minute
	// computerGrace is how long an idle computer is kept for its owner while
	// another waits for room: a reload, or a look at another session.
	computerGrace = time.Minute
	// computerLoad bounds putting the session in a computer.
	computerLoad = 2 * time.Minute
	// maxComputerTalk bounds the conversation's text in a computer, in bytes.
	maxComputerTalk = 512 * 1024

	// ComputerConversation is where a joined computer has the conversation.
	ComputerConversation = isolation.MeDir + "/" + computerTalk
	computerTalk         = "conversation.md"
)

// ComputerLoaded is what of its session a computer started with, and what
// could not be put in it.
type ComputerLoaded struct {
	Conversation bool `json:"conversation"`
	Files        bool `json:"files"`
	// Repositories are the session's repositories, with the directory of
	// each that was checked out.
	Repositories []ComputerRepository `json:"repositories"`
	Problems     []string             `json:"problems"`
}

// ComputerRepository is one of the session's repositories in a computer. Dir
// is empty when it could not be checked out, and Reason says why.
type ComputerRepository struct {
	Repo   string `json:"repo"`
	Dir    string `json:"dir,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// errComputerJoined reports that the person already has the session's
// computer.
var errComputerJoined = errors.New("platform: the person's computer in this session is already on")

// joinedBy reports whether r is the computer owner has by joining session,
// one that failed to start left out.
func (r computerRecord) joinedBy(owner, session string) bool {
	return r.Automatic && r.Owner == owner && r.Session == session && r.Status != ComputerFailed
}

// shown is a record's computer as its owner is shown it.
func (r computerRecord) shown() Computer {
	if r.Ready {
		r.Status = ComputerReady
	}
	return r.Computer
}

// longestIdle is the automatic computer among those that match which nobody
// has been connected to for longest, or -1.
func longestIdle(records []computerRecord, match func(computerRecord) bool) int {
	at := -1
	for i, r := range records {
		if !r.Automatic || r.IdleSince.IsZero() || r.Status == ComputerFailed || !match(r) {
			continue
		}
		if at < 0 || r.IdleSince.Before(records[at].IdleSince) {
			at = i
		}
	}
	return at
}

// JoinComputer answers the caller's own computer in a session, and starts it
// when it is not on. It is what the console calls when a person opens a
// session, however often.
func (p *Platform) JoinComputer(ctx context.Context, who auth.Principal, session string) (Computer, error) {
	th, err := p.computerSession(ctx, who, session)
	if err != nil {
		return Computer{}, err
	}
	if th, err = p.computerHome(ctx, who, th); err != nil {
		return Computer{}, err
	}
	if c, ok, err := p.joinedComputer(who, th.ID); err != nil || ok {
		return c, err
	}
	return p.startComputer(ctx, who, th, ComputerInput{Name: "My Computer"}, true)
}

// joinedComputer is the computer a person already has by joining a session.
func (p *Platform) joinedComputer(who auth.Principal, home string) (Computer, bool, error) {
	item, err := p.computerDirectory().Lookup(who.Tenant, "leases")
	if errors.Is(err, state.ErrNotFound) {
		return Computer{}, false, nil
	}
	if err != nil {
		return Computer{}, false, err
	}
	now := p.now()
	for _, r := range item.Value {
		if r.current(now) && r.joinedBy(who.Subject, home) {
			return r.shown(), true, nil
		}
	}
	return Computer{}, false, nil
}

// computerHome is the session a person's automatic computer belongs to: the
// one at the top, which they read and post in too.
func (p *Platform) computerHome(ctx context.Context, who auth.Principal, th threads.Thread) (threads.Thread, error) {
	for depth := 0; threads.SessionParent(th.Session.Parent); depth++ {
		if depth > 64 {
			return threads.Thread{}, threads.ErrNotFound
		}
		up, err := p.computerSession(ctx, who, th.Session.Parent)
		if err != nil {
			return threads.Thread{}, err
		}
		th = up
	}
	return th, nil
}

// joinedHome is computerHome's ID, or "" for a session whose top one the
// person may not use.
func (p *Platform) joinedHome(ctx context.Context, who auth.Principal, th threads.Thread) string {
	home, err := p.computerHome(ctx, who, th)
	if err != nil {
		return ""
	}
	return home.ID
}

// computerAt is the session a computer is kept under, for a caller who named
// it from session: the top session for the automatic one, else session.
func (p *Platform) computerAt(ctx context.Context, who auth.Principal, session, id string) string {
	item, err := p.computerDirectory().Lookup(who.Tenant, "leases")
	if err != nil {
		return session
	}
	i := slices.IndexFunc(item.Value, func(r computerRecord) bool { return r.ID == id && r.Automatic && r.Owner == who.Subject })
	if i < 0 || item.Value[i].Session == session {
		return session
	}
	th, err := p.computerSession(ctx, who, session)
	if err != nil {
		return session
	}
	return cmp.Or(p.joinedHome(ctx, who, th), session)
}

// computerOn is the ID of the computer a person has on by joining the session
// at the top of session, or "". It opens nothing: computerFor decides who
// may use it.
func (p *Platform) computerOn(tenant, owner, session string) string {
	for depth := 0; ; depth++ {
		th, err := p.Threads.Get(tenant, session)
		if err != nil || th.Session == nil || depth > 64 {
			return ""
		}
		if !threads.SessionParent(th.Session.Parent) {
			break
		}
		session = th.Session.Parent
	}
	c, ok, err := p.joinedComputer(auth.Principal{Tenant: tenant, Subject: owner}, session)
	if err != nil || !ok || c.Status != ComputerReady {
		return ""
	}
	return c.ID
}

// computerUse counts the connections to an automatic computer.
type computerUse struct {
	mu    sync.Mutex
	count int
	idle  time.Time // since when there are none; zero while there is one
}

// start begins the wait for a first connection once the computer is ready.
func (u *computerUse) start(now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.count == 0 && !u.idle.IsZero() {
		u.idle = now
	}
}

// over reports whether nobody has been connected for too long. A computer
// that is not automatic is never counted, and never over.
func (u *computerUse) over(now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.idle.IsZero() && now.Sub(u.idle) >= computerIdle
}

// UseComputer holds a computer as connected to until the returned function
// is called, so an automatic one is not taken for idle.
func (p *Platform) UseComputer(ctx context.Context, who auth.Principal, session, id string) (func(), error) {
	c, err := p.computerFor(ctx, who, session, id)
	if err != nil {
		return nil, err
	}
	return p.useComputer(c), nil
}

func (p *Platform) useComputer(c *computerLease) func() {
	if !c.record.Automatic {
		return func() {}
	}
	change := func(by int) {
		c.use.mu.Lock()
		was := c.use.count > 0
		c.use.count += by
		is := c.use.count > 0
		if c.use.idle = (time.Time{}); !is {
			c.use.idle = p.now()
		}
		c.use.mu.Unlock()
		if was == is {
			return
		}
		// What is written is the state as it stands at the write, so two
		// changes that cross leave the later one.
		err := p.updateComputer(c, func(r *computerRecord) {
			c.use.mu.Lock()
			defer c.use.mu.Unlock()
			r.IdleSince = c.use.idle
		})
		if err != nil && !errors.Is(err, threads.ErrNotFound) {
			p.log.Warn("computer: recording that it is in use", "id", c.record.ID, "error", err)
		}
	}
	change(1)
	return sync.OnceFunc(func() { change(-1) })
}

// makeComputerRoom has the tenant's longest idle computer give way to one
// that waits for room. Each waiting computer takes one place at most.
func (p *Platform) makeComputerRoom(c *computerLease) {
	if c.madeRoom.Load() {
		return
	}
	freed := ""
	_, err := p.computerDirectory().Update(c.who.Tenant, "leases", func(records []computerRecord, _ bool) ([]computerRecord, error) {
		freed = ""
		now := p.now()
		if !slices.ContainsFunc(records, func(r computerRecord) bool { return r.ID == c.record.ID && r.Status == ComputerQueued }) {
			return nil, state.ErrUnchanged
		}
		i := longestIdle(records, func(r computerRecord) bool {
			return r.Ready && r.current(now) && now.Sub(r.IdleSince) >= computerGrace
		})
		if i < 0 {
			return nil, state.ErrUnchanged
		}
		freed = records[i].ID
		return slices.Delete(records, i, i+1), nil
	})
	switch {
	case err != nil && !errors.Is(err, state.ErrUnchanged) && !errors.Is(err, state.ErrNotFound):
		p.log.Warn("computer: making room", "id", c.record.ID, "error", err)
	case freed != "":
		// The process that has it finds its record gone at its next look.
		c.madeRoom.Store(true)
		p.log.Info("computer: an idle one gave its place to one that waits", "idle", freed, "id", c.record.ID)
	}
}

// loadComputer puts the session in a computer. A part that cannot be put
// there is left out and said (ComputerLoaded.Problems); the computer opens.
func (p *Platform) loadComputer(c *computerLease) *ComputerLoaded {
	ctx, cancel := context.WithTimeout(c.asked, computerLoad)
	defer cancel()
	tenant, session := c.who.Tenant, c.record.Session
	out := &ComputerLoaded{Repositories: []ComputerRepository{}, Problems: []string{}}
	failed := func(what string, err error) {
		p.log.Warn("computer: part of the session was not loaded", "id", c.record.ID, "part", what, "error", err)
		out.Problems = append(out.Problems, what)
	}
	if err := p.loadComputerFiles(ctx, c); err != nil {
		failed("The session's files could not be copied in.", err)
	} else {
		out.Files = true
	}
	if err := p.loadComputerTalk(ctx, c); err != nil {
		failed("The conversation could not be copied in.", err)
	} else {
		out.Conversation = true
	}
	var placed int64
	var checked []runs.RepoCheckout
	for _, w := range p.sessionRepos(tenant, session) {
		got := p.checkoutRepo(ctx, tenant, w, "", c.instance, &placed)
		checked = append(checked, got)
		repo := ComputerRepository{Repo: got.Repo}
		if got.Status == runs.RepoCheckedOut {
			repo.Dir = got.Dir
		} else {
			repo.Reason = got.Reason
		}
		out.Repositories = append(out.Repositories, repo)
	}
	if len(checked) > 0 {
		if raw, err := json.MarshalIndent(checked, "", "  "); err == nil {
			if err := c.instance.Project().Write(ctx, RepoCheckoutManifest, strings.NewReader(string(raw)+"\n")); err != nil {
				p.log.Info("computer: the repository list was not written", "id", c.record.ID, "error", err)
			}
		}
	}
	return out
}

// loadComputerFiles copies the session's files, as they are now, into the
// computer's work directory.
func (p *Platform) loadComputerFiles(ctx context.Context, c *computerLease) error {
	tenant, session := c.who.Tenant, c.record.Session
	if !p.sharedWorkingFiles() {
		return (&runFiles{p: p, tenant: tenant, of: session}).Load(ctx, c.instance)
	}
	if _, err := p.workingTreeArea(ctx, tenant, session); err != nil {
		return err
	}
	return (&personWorkingFiles{store: p.Drive, tenant: tenant, thread: session}).Load(ctx, c.instance)
}

// loadComputerTalk writes the conversation as its owner reads it, the newest
// of it that fits. An answer made with a person's private context is left
// out, its owner's own included: what runs in the computer can read the file.
func (p *Platform) loadComputerTalk(ctx context.Context, c *computerLease) error {
	th, err := p.Threads.Get(c.who.Tenant, c.record.Session)
	if err != nil {
		return err
	}
	turns, _ := p.sessionWords(ctx, c.who.Tenant, p.Seer(c.who).Ordinary(), th, c.who.Subject, th.Project, true)
	turns, left := newestTurns(turns, maxComputerTalk)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", cmp.Or(boundedTitle(th.Title), "Conversation"))
	if left > 0 {
		fmt.Fprintf(&b, "%d earlier messages are left out.\n\n", left)
	}
	for _, t := range turns {
		fmt.Fprintf(&b, "## %s, %s\n\n%s\n\n", t.By, t.At.Format("2006-01-02 15:04 MST"), t.Text)
	}
	return c.instance.Me().Write(ctx, computerTalk, strings.NewReader(b.String()))
}
