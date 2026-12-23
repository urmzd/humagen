package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen/internal/computer"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/images"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A computer belongs to one person in one session. Its lifetime covers many
// connections. Nothing in it is copied back, and no agent's memory is in it.
// Each person who joins a session has one of their own there, on without
// asking, with the session's files, repositories and conversation in it
// (computer_join.go). One they start themselves starts empty, and an agent
// operates that one only from a side thread it was opened in, by a separate
// choice at creation.
const (
	computerTTL        = time.Hour
	computerReview     = 5 * time.Second
	maxOwnerComputers  = 4
	maxTenantComputers = 32
	// A tenant's running and waiting computers together.
	maxTenantQueue = 2 * maxTenantComputers
	// How long a request to start is held for its computer before it is
	// answered with one still starting. One that must wait is answered at once.
	computerAnswer = 10 * time.Second
	// How long a computer waits for room, and how long it may take to start
	// once there is some: its image and a cluster's new node included.
	computerWait  = time.Hour
	computerStart = 10 * time.Minute
	// How long a start that failed after its request was answered stays
	// listed, so its owner learns of it.
	computerFailedFor = 10 * time.Minute
	// A process says its computers are alive. One whose process died leaves
	// the list, and gives back its place, this long after.
	computerAlive = 90 * time.Second
	// How often a computer waiting for its tenant's room looks again.
	computerTurn = 2 * time.Second
)

// What a computer is doing.
const (
	ComputerQueued   = "queued"   // waiting for room
	ComputerStarting = "starting" // its instance is being started
	ComputerReady    = "ready"    // connections are accepted
	ComputerFailed   = "failed"   // it did not start
)

// ComputerClass is an operator-approved set of limits for a computer.
type ComputerClass struct {
	Name      string `json:"name"`
	CPUMillis int64  `json:"cpuMillis"`
	MemoryMiB int64  `json:"memoryMiB"`
	DiskMiB   int64  `json:"diskMiB"`
	PIDs      int64  `json:"pids"`
}

// ErrNoComputers reports a sandbox too small for private computers: what it
// has is kept for runs, so waiting would never end.
var ErrNoComputers error = computersBusy("this deployment's sandbox has no room for private computers; an administrator can raise its max to 2 or more")

// computersBusy is an ErrWorkspaceBusy in words for the person who asked.
type computersBusy string

func (e computersBusy) Error() string { return string(e) }
func (computersBusy) Is(target error) bool {
	return target == ErrWorkspaceBusy || target == ErrWorkspaceConflict
}

// A leaser that tells computers from runs, so that computers, which hold an
// instance while idle, cannot take all of them. It leases the complete
// approved class, including its bounds, or the deployment's default size for
// the zero class. It waits for room, and tells waiting when a wait begins
// (true) and when it is over (false).
type computerClassLeaser interface {
	ComputerClasses() []ComputerClass
	LeaseComputer(ctx context.Context, req isolation.Request, class ComputerClass, waiting func(bool)) (isolation.Instance, error)
}

// ComputerClasses lists optional sizes in the operator's display order.
func (p *Platform) ComputerClasses() []ComputerClass {
	if l, ok := p.cfg.Sandbox.Leaser.(computerClassLeaser); ok && p.PersonCommands() {
		return append([]ComputerClass{}, l.ComputerClasses()...)
	}
	return []ComputerClass{}
}

func (p *Platform) computerLeaser(name string, waiting func(bool)) (isolation.Leaser, *ComputerClass, error) {
	l, ok := p.cfg.Sandbox.Leaser.(computerClassLeaser)
	if !ok {
		if name == "" {
			return p.cfg.Sandbox.Leaser, nil, nil
		}
		return nil, nil, fmt.Errorf("%w: choose an available computer size", ErrSandbox)
	}
	sized := func(class ComputerClass) isolation.Leaser {
		return isolation.LeaserFunc(func(ctx context.Context, req isolation.Request) (isolation.Instance, error) {
			return l.LeaseComputer(ctx, req, class, waiting)
		})
	}
	if name == "" {
		return sized(ComputerClass{}), nil, nil
	}
	for _, class := range l.ComputerClasses() {
		if class.Name == name {
			return sized(class), &class, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: choose an available computer size", ErrSandbox)
}

// ComputerInput selects an approved image by ID. Empty uses the session's
// selection. Omit Agent for a computer only the person can operate.
type ComputerInput struct {
	Class string `json:"class,omitempty"`
	Name  string `json:"name,omitempty"`
	Image string `json:"image,omitempty"`
	Agent bool   `json:"agent,omitempty"`
}

// Computer is a lease's private description, from when it is asked for. No
// service address, login material, command history or browser state is part
// of the record. Until it is ready, ExpiresAt is when it stops waiting.
type Computer struct {
	Status     string         `json:"status"`
	Resources  *ComputerClass `json:"resources,omitempty"`
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Image      string         `json:"image"`
	Digest     string         `json:"digest"`
	CreatedAt  time.Time      `json:"createdAt"`
	ExpiresAt  time.Time      `json:"expiresAt"`
	SSHHostKey string         `json:"sshHostKey"`
	Agent      bool           `json:"agent"`
	// Automatic is the computer its owner has by joining the session.
	Automatic bool `json:"automatic,omitempty"`
	// Loaded is what of the session was put in it when it started.
	Loaded *ComputerLoaded `json:"loaded,omitempty"`
}

type computerRecord struct {
	Computer
	Owner   string `json:"owner"`
	Session string `json:"session"`
	Ready   bool   `json:"ready"`
	// Admitted says it has one of its tenant's places. Those without wait in
	// the directory's order.
	Admitted bool `json:"admitted,omitempty"`
	// Alive is until when its process vouches for it. Zero is not asked.
	Alive time.Time `json:"alive,omitzero"`
	// IdleSince is when an automatic computer was last connected to, zero
	// while it is.
	IdleSince time.Time `json:"idleSince,omitzero"`
}

func (r computerRecord) current(now time.Time) bool {
	return r.ExpiresAt.After(now) && (r.Alive.IsZero() || r.Alive.After(now))
}

// One capped, versioned directory per tenant reserves capacity across API
// replicas before a slow image pull. A stop may land on any replica. Only
// the process with the actual SDK lease can attach to it. Losing that
// process never recreates a different instance behind an existing ID.
type computerRegistry struct {
	once      sync.Once
	directory *state.Table[[]computerRecord]
	mu        sync.Mutex
	closed    bool
	live      map[string]*computerLease
	// Computers waiting or starting. Nothing can attach to one.
	pending map[string]*computerLease
	wait    sync.WaitGroup
}

type computerLease struct {
	record    computerRecord
	who       auth.Principal
	project   string
	egress    []string
	asked     context.Context // from the request until release
	lifetime  context.Context // from ready until release, at most computerTTL
	cancel    context.CancelFunc
	end       context.CancelFunc
	alive     time.Time
	instance  isolation.Instance
	terminals *computer.Terminals
	done      chan struct{}

	budget *time.Timer   // ends a start that takes too long; stopped while it waits
	queued chan struct{} // closed when it first has to wait
	first  sync.Once
	opened chan struct{} // closed when the start is over, with its outcome in info and err
	info   Computer
	err    error
	// told is set by whichever comes first: the request answered with a
	// computer still starting, or a failed start the request can report.
	told atomic.Bool

	use computerUse // connections to an automatic computer (computer_join.go)
	// madeRoom says it has already taken an idle computer's place.
	madeRoom atomic.Bool
}

func (p *Platform) computerDirectory() *state.Table[[]computerRecord] {
	r := &p.computers
	r.once.Do(func() {
		st := p.sharedState()
		if st == nil {
			st = state.NewMemory()
		}
		r.directory = state.NewTable[[]computerRecord](st, "computers")
	})
	return r.directory
}

func (r *computerRegistry) shutdown() {
	r.mu.Lock()
	r.closed = true
	for _, leases := range []map[string]*computerLease{r.live, r.pending} {
		for _, lease := range leases {
			lease.cancel()
		}
	}
	r.mu.Unlock()
	r.wait.Wait()
}

func (r *computerRegistry) find(tenant, owner, session, id string) *computerLease {
	return r.findIn(func() *computerLease { return r.live[id] }, tenant, owner, session)
}

// findAny also finds a computer that is not ready, to stop it.
func (r *computerRegistry) findAny(tenant, owner, session, id string) *computerLease {
	return r.findIn(func() *computerLease {
		if c := r.live[id]; c != nil {
			return c
		}
		return r.pending[id]
	}, tenant, owner, session)
}

func (r *computerRegistry) findIn(get func() *computerLease, tenant, owner, session string) *computerLease {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := get()
	if c == nil || c.who.Tenant != tenant || c.record.Owner != owner || c.record.Session != session {
		return nil
	}
	return c
}

// reserveComputer takes a place in the directory for a computer. For the one
// its owner has by joining, it answers the one they already have instead,
// when there is one (errComputerJoined).
func (p *Platform) reserveComputer(tenant string, entry computerRecord) (Computer, error) {
	var joined Computer
	_, err := p.computerDirectory().Update(tenant, "leases", func(records []computerRecord, _ bool) ([]computerRecord, error) {
		now := p.now()
		records = slices.DeleteFunc(records, func(r computerRecord) bool { return !r.current(now) })
		if entry.Automatic {
			if i := slices.IndexFunc(records, func(r computerRecord) bool { return r.joinedBy(entry.Owner, entry.Session) }); i >= 0 {
				joined = records[i].shown()
				return nil, errComputerJoined
			}
			// One that failed to start is what they are trying again.
			records = slices.DeleteFunc(records, func(r computerRecord) bool {
				return r.Automatic && r.Status == ComputerFailed && r.Owner == entry.Owner && r.Session == entry.Session
			})
		}
		owned, all := 0, 0
		for _, r := range records {
			if r.Status == ComputerFailed {
				continue
			}
			all++
			if r.Owner == entry.Owner {
				owned++
			}
		}
		if owned >= maxOwnerComputers {
			// The one they left longest ago gives way.
			i := longestIdle(records, func(r computerRecord) bool { return r.Owner == entry.Owner })
			if i < 0 {
				return nil, computersBusy("stop a computer before starting another")
			}
			records, all = slices.Delete(records, i, i+1), all-1
		}
		if all >= maxTenantQueue {
			return nil, computersBusy("too many computers are waiting to start; try again later")
		}
		return append(records, entry), nil
	})
	return joined, err
}

// admitComputer gives a waiting computer one of its tenant's places, if one
// is free and nobody asked before it. It says whether the computer has one.
func (p *Platform) admitComputer(tenant, id string) (bool, error) {
	admitted := false
	_, err := p.computerDirectory().Update(tenant, "leases", func(records []computerRecord, _ bool) ([]computerRecord, error) {
		admitted = false
		now, at, running, earlier := p.now(), -1, 0, false
		for i, r := range records {
			switch {
			case r.ID == id:
				at = i
			case r.Status == ComputerFailed || !r.current(now):
			case r.Admitted || r.Ready:
				running++
			case at < 0:
				earlier = true
			}
		}
		if at < 0 {
			return nil, threads.ErrNotFound
		}
		if records[at].Admitted {
			admitted = true
			return nil, state.ErrUnchanged
		}
		if earlier || running >= maxTenantComputers {
			return nil, state.ErrUnchanged
		}
		admitted, records[at].Admitted = true, true
		return records, nil
	})
	return admitted, err
}

// updateComputer changes the record of a computer this process holds.
func (p *Platform) updateComputer(c *computerLease, change func(*computerRecord)) error {
	_, err := p.computerDirectory().Update(c.who.Tenant, "leases", func(records []computerRecord, _ bool) ([]computerRecord, error) {
		for i := range records {
			if records[i].ID == c.record.ID {
				change(&records[i])
				return records, nil
			}
		}
		return nil, threads.ErrNotFound
	})
	return err
}

// vouch keeps a computer's record alive, writing only when half its time has
// passed. ErrNotFound says that it was stopped, here or on another replica.
func (p *Platform) vouch(c *computerLease) error {
	now := p.now()
	if c.alive.Sub(now) > computerAlive/2 {
		return nil
	}
	until := now.Add(computerAlive)
	err := p.updateComputer(c, func(r *computerRecord) { r.Alive = until })
	if err == nil {
		c.alive = until
	}
	return err
}

// changeComputer publishes a new lease or revokes one. A late start cannot
// put back a reservation that was already revoked or expired.
func (p *Platform) changeComputer(tenant, owner, session, id string, ready *Computer) error {
	_, err := p.computerDirectory().Update(tenant, "leases", func(records []computerRecord, _ bool) ([]computerRecord, error) {
		for i, r := range records {
			if r.ID == id && r.Owner == owner && r.Session == session {
				if ready == nil {
					return slices.Delete(records, i, i+1), nil
				}
				if !r.ExpiresAt.After(p.now()) {
					break
				}
				if r.Automatic {
					records[i].IdleSince = ready.CreatedAt
				}
				records[i].Ready, records[i].Computer = true, *ready
				return records, nil
			}
		}
		return nil, threads.ErrNotFound
	})
	return err
}

// computerSession admits only a current, ordinary session participant who
// can also post. No idle check: computer files and turns are independent.
func (p *Platform) computerSession(ctx context.Context, who auth.Principal, id string) (threads.Thread, error) {
	if err := ctx.Err(); err != nil {
		return threads.Thread{}, err
	}
	if who.Tenant == "" || who.Subject == "" || who.Kind != auth.User || !who.Can(auth.RunsWrite) {
		return threads.Thread{}, auth.ErrForbidden
	}
	if p.cfg.RequirePrimaryPerson && p.People.RequireActive(ctx, who.Tenant, who.Subject) != nil {
		return threads.Thread{}, auth.ErrForbidden
	}
	if !p.Seer(who).Ordinary().Session(id) {
		return threads.Thread{}, threads.ErrNotFound
	}
	th, err := p.Threads.Get(who.Tenant, id)
	if err != nil || th.Session == nil || th.Archive != nil {
		return threads.Thread{}, threads.ErrNotFound
	}
	if err := p.MayPost(who, Place{Project: th.Project, Thread: id}); err != nil {
		return threads.Thread{}, err
	}
	if !p.PersonCommands() {
		return threads.Thread{}, ErrUnisolated
	}
	return th, nil
}

// computerPolicy resolves the effective egress ceiling without loading a
// person's accounts. No connector compartment or unrestricted network.
func (p *Platform) computerPolicy(who auth.Principal, th threads.Thread, image string, agent bool) (images.Image, []string, error) {
	if agent && (!threads.Side(th) || th.CreatedBy != who.Subject || th.Session.Agent == "") {
		return images.Image{}, nil, auth.ErrForbidden
	}
	var img images.Image
	if image != images.Default {
		var err error
		img, err = p.Images.Get(who.Tenant, image)
		if err != nil || !p.imagesOn() || !p.imageAllowed(who.Tenant, img) || img.Status != images.Ready || img.Digest == "" {
			return images.Image{}, nil, ErrImageGone
		}
	}
	tree := p.Projects.Tree(who.Tenant)
	if project, ok := tree.Get(th.Project); !ok || project.Archived {
		return images.Image{}, nil, auth.ErrForbidden
	}
	hosts := []string{}
	if p.cfg.Sandbox.Egress {
		policy, err := p.resolveSettings(who.Tenant, th.Project, tree.Ancestors(th.Project), who.Subject)
		if err != nil {
			return images.Image{}, nil, err
		}
		hosts = policy.Ceilings.EgressHosts()
	}
	return img, hosts, nil
}

// ListComputers only returns the caller's own computers in this session: those
// waiting or starting, and those that lately failed to start, included.
func (p *Platform) ListComputers(ctx context.Context, who auth.Principal, session string) ([]Computer, error) {
	th, err := p.computerSession(ctx, who, session)
	if err != nil {
		return nil, err
	}
	home := p.joinedHome(ctx, who, th)
	out := []Computer{}
	item, err := p.computerDirectory().Lookup(who.Tenant, "leases")
	if errors.Is(err, state.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	now := p.now()
	for _, r := range item.Value {
		if r.Owner == who.Subject && r.current(now) && (r.Session == session || r.Automatic && r.Session == home) {
			out = append(out, r.shown())
		}
	}
	return out, nil
}

func computerAudit(action string, who auth.Principal, session, id string) audit.Change {
	return audit.Change{Action: "session.computer." + action, Resource: "computer", ID: id, Thread: session, Subject: who.Subject, Scope: "personal", Rule: string(auth.RunsWrite)}
}

// StartComputer asks for a computer that lives independently of the HTTP
// request. It returns it ready, or still queued or starting when it has to
// wait for room or takes long: ListComputers then says how it comes along,
// and StopComputer cancels it.
func (p *Platform) StartComputer(ctx context.Context, who auth.Principal, session string, in ComputerInput) (Computer, error) {
	th, err := p.computerSession(ctx, who, session)
	if err != nil {
		return Computer{}, err
	}
	return p.startComputer(ctx, who, th, in, false)
}

func (p *Platform) startComputer(ctx context.Context, who auth.Principal, th threads.Thread, in ComputerInput, joining bool) (Computer, error) {
	session := th.ID
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "Computer"
	}
	if images.CheckName(in.Name) != nil || strings.ContainsFunc(in.Name, unicode.IsControl) {
		return Computer{}, fmt.Errorf("%w: use a name of at most 60 characters on one line", ErrSandbox)
	}
	if in.Image == "" {
		in.Image = th.Session.Image
		if in.Image == "" {
			in.Image = images.Default
		}
	}
	img, hosts, err := p.computerPolicy(who, th, in.Image, in.Agent)
	if err != nil {
		return Computer{}, err
	}
	var c *computerLease
	leaser, resources, err := p.computerLeaser(in.Class, func(waiting bool) { p.computerWaits(c, waiting) })
	if err != nil {
		return Computer{}, err
	}
	var token [16]byte
	_, _ = rand.Read(token[:])
	now := p.now().UTC()
	info := Computer{
		ID: "pc-" + hex.EncodeToString(token[:]), Name: in.Name, Image: in.Image, Digest: img.Digest, Status: ComputerStarting,
		Resources: resources, Agent: in.Agent, Automatic: joining, CreatedAt: now, ExpiresAt: now.Add(computerWait + computerStart),
	}
	who.AuditRead = nil // Never retain an HTTP request in a live lease.
	attempt, err := p.BeginAudit(who, computerAudit("start", who, session, info.ID))
	if err != nil {
		return Computer{}, err
	}
	finish := func(err error) {
		if ferr := attempt.Finish(err); ferr != nil {
			p.LogAuditCompletionFailure(ferr)
		}
	}
	asked, cancel := context.WithCancel(context.Background())
	c = &computerLease{
		record: computerRecord{Computer: info, Session: session, Owner: who.Subject, Alive: now.Add(computerAlive)},
		who:    who, project: th.Project, egress: hosts, asked: asked, cancel: cancel, end: func() {}, alive: now.Add(computerAlive),
		done: make(chan struct{}), queued: make(chan struct{}), opened: make(chan struct{}),
	}
	if joining {
		c.record.IdleSince, c.use.idle = now, now
	}
	r := &p.computers
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		cancel()
		finish(ErrSandboxUnavailable)
		return Computer{}, ErrSandboxUnavailable
	}
	if r.pending == nil {
		r.pending = map[string]*computerLease{}
	}
	r.pending[info.ID] = c
	r.wait.Add(1)
	r.mu.Unlock()
	if joined, err := p.reserveComputer(who.Tenant, c.record); err != nil {
		r.mu.Lock()
		delete(r.pending, info.ID)
		r.mu.Unlock()
		cancel()
		r.wait.Done()
		finish(err)
		if errors.Is(err, errComputerJoined) {
			return joined, nil
		}
		return Computer{}, err
	}
	go func() {
		c.info, c.err = p.openComputer(c, p.leaserWithImage(leaser, who.Tenant, img, nil))
		finish(c.err)
		if c.err != nil {
			p.releaseComputer(c, !c.told.CompareAndSwap(false, true))
			close(c.opened)
			return
		}
		close(c.opened)
		p.watchComputer(c)
	}()

	answer := time.NewTimer(computerAnswer)
	defer answer.Stop()
	select {
	case <-c.opened:
		return c.info, c.err
	case <-c.queued:
		info.Status = ComputerQueued
	case <-answer.C:
	case <-ctx.Done():
		// The person asked for it and finds it in their list.
	}
	if !c.told.CompareAndSwap(false, true) {
		<-c.opened
		return c.info, c.err
	}
	return info, nil
}

// computerWaits records that a computer has to wait for room, or that there
// is some for it now. The time it waits does not count as starting.
func (p *Platform) computerWaits(c *computerLease, waiting bool) {
	status := ComputerStarting
	if waiting {
		status = ComputerQueued
		c.budget.Stop()
	} else {
		c.budget.Reset(computerStart)
	}
	if err := p.updateComputer(c, func(r *computerRecord) { r.Status = status }); err != nil && !errors.Is(err, threads.ErrNotFound) {
		p.log.Warn("computer: recording its status", "id", c.record.ID, "error", err)
	}
	if waiting {
		p.makeComputerRoom(c)
		c.first.Do(func() { close(c.queued) })
	}
}

// openComputer waits for room, starts the instance and publishes it. While
// it waits, the owner's access is checked as often as a running computer's.
func (p *Platform) openComputer(c *computerLease, leaser isolation.Leaser) (Computer, error) {
	ctx, cancel := context.WithTimeout(c.asked, computerWait+computerStart)
	reviewed := make(chan struct{})
	stopReview := func() { cancel(); <-reviewed }
	c.budget = time.AfterFunc(computerStart, cancel)
	defer c.budget.Stop()
	go func() {
		defer close(reviewed)
		ticker := time.NewTicker(computerReview)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if p.reviewAccess(ctx, c.who, c) != nil || errors.Is(p.vouch(c), threads.ErrNotFound) || !p.computerListed(c) {
					cancel()
					return
				}
				p.makeComputerRoom(c)
			}
		}
	}()
	err := p.awaitTurn(ctx, c)
	if err == nil {
		c.instance, err = leaser.Lease(ctx, isolation.Request{Tenant: c.who.Tenant, Run: c.record.ID, Egress: c.egress})
	}
	stopReview()
	if errors.Is(err, ErrNoComputers) {
		return Computer{}, err
	}
	if err != nil {
		if c.asked.Err() == nil {
			p.log.Warn("computer: it did not start", "id", c.record.ID, "error", err)
		}
		return Computer{}, ErrSandboxUnavailable
	}
	if err := c.asked.Err(); err != nil {
		return Computer{}, threads.ErrNotFound
	}
	if err := p.reviewAccess(c.asked, c.who, c); err != nil {
		return Computer{}, err
	}
	var loaded *ComputerLoaded
	if c.record.Automatic {
		loaded = p.loadComputer(c)
		if c.asked.Err() != nil {
			return Computer{}, threads.ErrNotFound
		}
	}
	// Its hour starts now, however long it waited.
	c.lifetime, c.end = context.WithTimeout(c.asked, computerTTL)
	c.terminals = computer.NewTerminals(c.lifetime, c.instance)
	now := p.now().UTC()
	info := c.record.Computer
	info.Status, info.SSHHostKey = ComputerReady, c.terminals.HostKey()
	info.CreatedAt, info.ExpiresAt, info.Loaded = now, now.Add(computerTTL), loaded
	c.use.start(now)
	r := &p.computers
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return Computer{}, ErrSandboxUnavailable
	}
	if r.live == nil {
		r.live = map[string]*computerLease{}
	}
	c.record.Computer = info
	delete(r.pending, info.ID)
	r.live[info.ID] = c
	r.mu.Unlock()
	if err := p.changeComputer(c.who.Tenant, c.who.Subject, c.record.Session, info.ID, &info); err != nil {
		return Computer{}, err
	}
	return info, nil
}

// awaitTurn returns once the computer has one of its tenant's places. They
// are given in the order they were asked for, on every replica.
func (p *Platform) awaitTurn(ctx context.Context, c *computerLease) error {
	waited := false
	for {
		admitted, err := p.admitComputer(c.who.Tenant, c.record.ID)
		if err != nil {
			return err
		}
		if admitted {
			if waited {
				p.computerWaits(c, false)
			}
			return nil
		}
		if !waited {
			waited = true
			p.computerWaits(c, true)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(computerTurn):
		}
	}
}

// computerListed reports whether the directory still has the computer. One
// that cannot be read is not taken for stopped.
func (p *Platform) computerListed(c *computerLease) bool {
	item, err := p.computerDirectory().Lookup(c.who.Tenant, "leases")
	if err != nil {
		return !errors.Is(err, state.ErrNotFound)
	}
	return slices.ContainsFunc(item.Value, func(r computerRecord) bool { return r.ID == c.record.ID })
}

// releaseComputer ends a lease and removes its record, or with failed leaves
// one that says it did not start, for the owner who was told it was starting.
func (p *Platform) releaseComputer(c *computerLease, failed bool) {
	r := &p.computers
	defer r.wait.Done()
	defer close(c.done)
	c.cancel()
	c.end()
	r.mu.Lock()
	delete(r.live, c.record.ID)
	delete(r.pending, c.record.ID)
	r.mu.Unlock()
	if c.instance != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := c.instance.Close(ctx)
		cancel()
		if err != nil {
			p.log.Warn("computer: closing a lease", "id", c.record.ID, "error", err)
		}
	}
	var err error
	if failed {
		err = p.updateComputer(c, func(r *computerRecord) {
			r.Status, r.Ready, r.Alive, r.ExpiresAt = ComputerFailed, false, time.Time{}, p.now().Add(computerFailedFor)
		})
	} else {
		err = p.changeComputer(c.who.Tenant, c.who.Subject, c.record.Session, c.record.ID, nil)
	}
	if err != nil && !errors.Is(err, threads.ErrNotFound) {
		p.log.Warn("computer: removing a lease", "id", c.record.ID, "error", err)
	}
}

func (p *Platform) reviewComputer(ctx context.Context, who auth.Principal, c *computerLease) error {
	if c.lifetime.Err() != nil || !c.record.ExpiresAt.After(p.now()) {
		return threads.ErrNotFound
	}
	return p.reviewAccess(ctx, who, c)
}

// reviewAccess checks that the owner may still have this computer, with the
// image and network it was asked for with.
func (p *Platform) reviewAccess(ctx context.Context, who auth.Principal, c *computerLease) error {
	th, err := p.computerSession(ctx, who, c.record.Session)
	if err != nil {
		return err
	}
	_, hosts, err := p.computerPolicy(who, th, c.record.Image, c.record.Agent)
	if err != nil {
		return err
	}
	if th.Project != c.project || !slices.Equal(hosts, c.egress) {
		return auth.ErrForbidden
	}
	return nil
}

func (p *Platform) watchComputer(c *computerLease) {
	defer p.releaseComputer(c, false)
	ticker := time.NewTicker(computerReview)
	defer ticker.Stop()
	for {
		select {
		case <-c.lifetime.Done():
			return
		case <-ticker.C:
			if _, err := p.computerFor(c.lifetime, c.who, c.record.Session, c.record.ID); err != nil {
				return
			}
			if c.use.over(p.now()) {
				p.log.Info("computer: nobody was connected to it", "id", c.record.ID)
				return
			}
			// A write that failed is tried again well before the record lapses.
			if errors.Is(p.vouch(c), threads.ErrNotFound) {
				return
			}
		}
	}
}

func (p *Platform) computerFor(ctx context.Context, who auth.Principal, session, id string) (*computerLease, error) {
	session = p.computerAt(ctx, who, session, id)
	c := p.computers.find(who.Tenant, who.Subject, session, id)
	if c == nil {
		return nil, threads.ErrNotFound
	}
	if err := p.reviewComputer(ctx, who, c); err != nil {
		return nil, err
	}
	item, err := p.computerDirectory().Lookup(who.Tenant, "leases")
	if err != nil {
		return nil, err
	}
	for _, entry := range item.Value {
		if entry.ID == id && entry.Ready && entry.Session == session && entry.Owner == who.Subject && c.lifetime.Err() == nil {
			return c, nil
		}
	}
	return nil, threads.ErrNotFound
}

// ComputerInstance and ComputerTerminals return a lifetime ending on lease
// expiry, lost access, explicit stop or shutdown. Callers must bind their
// stream to that lifetime. Only the registry may close the instance.
func (p *Platform) ComputerInstance(ctx context.Context, who auth.Principal, session, id string) (isolation.Instance, context.Context, error) {
	c, err := p.computerFor(ctx, who, session, id)
	if err != nil {
		return nil, nil, err
	}
	return c.instance, c.lifetime, nil
}

func (p *Platform) ComputerTerminals(ctx context.Context, who auth.Principal, session, id string) (*computer.Terminals, context.Context, error) {
	c, err := p.computerFor(ctx, who, session, id)
	if err != nil {
		return nil, nil, err
	}
	return c.terminals, c.lifetime, nil
}

// agentComputer is only for an already authorized turn of the owner's side
// thread: the computer they gave its agent there, or the one they have by
// joining the session it was opened from. It never chooses another computer
// on a missing or stale grant.
func (p *Platform) agentComputer(ctx context.Context, tenant, subject, session, id string) (isolation.Instance, context.Context, func(), error) {
	r := &p.computers
	r.mu.Lock()
	c := r.live[id]
	r.mu.Unlock()
	if c == nil || c.who.Tenant != tenant || c.record.Owner != subject || !c.record.Agent && !c.record.Automatic {
		return nil, nil, nil, threads.ErrNotFound
	}
	if _, err := p.computerFor(ctx, c.who, session, id); err != nil {
		return nil, nil, nil, err
	}
	return c.instance, c.lifetime, p.useComputer(c), nil
}

// StopComputer revokes the grant on all replicas, and takes a computer that
// is not ready out of the queue. Existing connections on
// the owning replica close immediately or at its next policy check.
func (p *Platform) StopComputer(ctx context.Context, who auth.Principal, session, id string) (err error) {
	if _, err = p.computerSession(ctx, who, session); err != nil {
		return err
	}
	session = p.computerAt(ctx, who, session, id)
	// Never record a caller-supplied label or secret as a resource ID.
	if !strings.HasPrefix(id, "pc-") || len(id) != 35 {
		return threads.ErrNotFound
	}
	if _, err := hex.DecodeString(id[3:]); err != nil {
		return threads.ErrNotFound
	}
	attempt, err := p.BeginAudit(who, computerAudit("stop", who, session, id))
	if err != nil {
		return err
	}
	defer func() {
		if ferr := attempt.Finish(err); ferr != nil {
			p.LogAuditCompletionFailure(ferr)
		}
	}()
	if err = p.changeComputer(who.Tenant, who.Subject, session, id, nil); err != nil {
		return err
	}
	if c := p.computers.findAny(who.Tenant, who.Subject, session, id); c != nil {
		c.cancel()
		select {
		case <-c.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
