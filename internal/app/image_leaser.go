package app

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen/internal/platform"
)

// imageLeaser starts a Docker sandbox only when a run needs one. Default
// and workspace images share the same admission limit. Docker retains image
// layers independently of the sandbox lifetime.
type imageLeaser struct {
	driver  isolate.Driver
	classes []platform.ComputerClass
	cfg     poolleaser.Config
	// check says whether the daemon instances start on answers (Check).
	// Nil checks nothing.
	check func(context.Context) error
	room  chan struct{}
	// computers bounds the instances in room that private computers hold.
	// A computer keeps its instance while idle, for up to an hour, so
	// without a bound of their own they could leave runs none. Those past
	// the bound wait in the order they asked.
	computers chan struct{}
	closed    chan struct{}
	stop      sync.Once
	live      atomic.Int64
	grants    sync.Map // lease id to the request that granted its egress
	// kept holds, by lease id, the instances of background commands that
	// this process leased or adopted.
	kept sync.Map
}

var _ isolation.Leaser = (*imageLeaser)(nil)

func newImageLeaser(d isolate.Driver, cfg poolleaser.Config) (*imageLeaser, error) {
	if cfg.ConnectorsImage == "" {
		cfg.ConnectorsImage = cfg.Image
	}
	maximum := cfg.Pool.Max
	if maximum <= 0 {
		maximum = isolate.DefaultPoolMax
	}
	// The Humagen SDK fills a warm slot by default. A pool of one has no space for
	// an extra instance. Close it before returning its only lease so it
	// cannot refill when the run releases the instance.
	cfg.Pool = isolate.PoolConfig{Max: 1, OnError: cfg.Pool.OnError}
	probe, err := poolleaser.New(d, cfg)
	if err != nil {
		return nil, err
	}
	if err := probe.Close(context.Background()); err != nil {
		return nil, err
	}
	return &imageLeaser{driver: d, cfg: cfg, room: make(chan struct{}, maximum),
		computers: make(chan struct{}, maximum/2), closed: make(chan struct{})}, nil
}

func (l *imageLeaser) Lease(ctx context.Context, req isolation.Request) (isolation.Instance, error) {
	return l.lease(ctx, req, l.cfg, func(bool) {})
}

func (l *imageLeaser) ComputerClasses() []platform.ComputerClass {
	return slices.Clone(l.classes)
}

// LeaseComputer changes only the workload bounds for this lease; the zero
// class keeps the deployment's own. A computer counts against the capacity
// every image check and ordinary turn shares, and may hold at most half of
// it. Past that it waits its turn, for as long as ctx allows: waiting is told
// when a wait begins (true) and when there is room (false).
func (l *imageLeaser) LeaseComputer(ctx context.Context, req isolation.Request, c platform.ComputerClass, waiting func(bool)) (isolation.Instance, error) {
	standard := c == platform.ComputerClass{}
	if req.Connectors || !standard && !slices.Contains(l.classes, c) {
		return nil, isolate.ErrInvalidSpec
	}
	cfg := l.cfg
	if !standard {
		cfg.Resources.CPUMillis = c.CPUMillis
		cfg.Resources.MemoryBytes = c.MemoryMiB << 20
		cfg.Resources.DiskBytes = c.DiskMiB << 20
		cfg.Resources.PIDs = c.PIDs
	}
	if cap(l.computers) == 0 {
		return nil, platform.ErrNoComputers
	}
	if err := l.enter(ctx, l.computers, waiting); err != nil {
		return nil, err
	}
	inst, err := l.lease(ctx, req, cfg, waiting)
	if err != nil {
		<-l.computers
		return nil, err
	}
	return &imageInstance{Instance: inst, done: func() { <-l.computers }}, nil
}

// enter takes a place in room, waiting in turn for one. A channel serves
// those blocked on it first come, first served.
func (l *imageLeaser) enter(ctx context.Context, room chan struct{}, waiting func(bool)) error {
	select {
	case room <- struct{}{}:
	default:
		waiting(true)
		select {
		case <-l.closed:
			return isolate.ErrClosed
		case <-ctx.Done():
			return fmt.Errorf("sandbox: waiting for an available instance: %w", ctx.Err())
		case room <- struct{}{}:
			waiting(false)
		}
	}
	select {
	case <-l.closed:
		<-room
		return isolate.ErrClosed
	default:
		return nil
	}
}

func (l *imageLeaser) lease(ctx context.Context, req isolation.Request, cfg poolleaser.Config, waiting func(bool)) (isolation.Instance, error) {
	if err := l.enter(ctx, l.room, waiting); err != nil {
		return nil, err
	}
	once, err := poolleaser.New(l.driver, cfg)
	if err != nil {
		<-l.room
		return nil, err
	}
	inst, err := once.Lease(ctx, req)
	_ = once.Close(context.WithoutCancel(ctx))
	if err != nil {
		<-l.room
		return nil, err
	}

	id := inst.ID()
	if granted, ok := once.Granted(id); ok {
		l.grants.Store(id, granted)
	}
	l.live.Add(1)
	return &imageInstance{Instance: inst, done: func() {
		l.grants.Delete(id)
		l.live.Add(-1)
		<-l.room
	}}, nil
}

func (l *imageLeaser) Granted(id string) (isolation.Request, bool) {
	if req, ok := l.grants.Load(id); ok {
		return req.(isolation.Request), true
	}
	return isolation.Request{}, false
}

func (l *imageLeaser) Stats() isolate.PoolStats {
	return isolate.PoolStats{Live: len(l.room), Leased: int(l.live.Load())}
}

// Close refuses new leases. In-flight runs destroy their instance when
// they release their lease.
func (l *imageLeaser) Close(context.Context) error {
	l.stop.Do(func() { close(l.closed) })
	return nil
}

type imageInstance struct {
	isolation.Instance
	done func()
	once sync.Once
	// handed says a background command has the instance now, so its run
	// closing it does nothing.
	handed atomic.Bool
}

var _ platform.CommandLeaser = (*imageLeaser)(nil)

// HandOver implements platform.CommandLeaser. The instance keeps its place in
// the room and its egress grant until this process lets go of it. Commands
// and private computers together hold at most half the room, so that what
// stays up cannot leave turns none.
func (l *imageLeaser) HandOver(inst isolation.Instance) error {
	i, ok := inst.(*imageInstance)
	if !ok {
		return isolate.ErrUnsupported
	}
	select {
	case l.computers <- struct{}{}:
	default:
		return platform.ErrNoCommandRoom
	}
	l.kept.Store(i.ID(), &imageInstance{Instance: i.Instance, done: func() { <-l.computers; i.once.Do(i.done) }})
	i.handed.Store(true)
	return nil
}

// Held implements platform.CommandLeaser.
func (l *imageLeaser) Held() []string {
	var ids []string
	l.kept.Range(func(id, _ any) bool { ids = append(ids, id.(string)); return true })
	return ids
}

// AdoptFor implements platform.CommandLeaser. The instance already runs, so it
// is adopted even when the room is full; it then takes no place.
func (l *imageLeaser) AdoptFor(ctx context.Context, id string, req isolation.Request) (isolation.Instance, error) {
	if i, ok := l.kept.Load(id); ok {
		return i.(*imageInstance), nil
	}
	select {
	case <-l.closed:
		return nil, isolate.ErrClosed
	default:
	}
	once, err := poolleaser.New(l.driver, l.cfg)
	if err != nil {
		return nil, err
	}
	// Before the adoption: its command may use the grant at once, and the
	// audit log asks whose it is.
	if l.cfg.Egress != nil {
		l.grants.Store(id, req)
	}
	inst, err := once.AdoptFor(ctx, id, req)
	_ = once.Close(context.WithoutCancel(ctx))
	if err != nil {
		l.grants.Delete(id)
		return nil, err
	}
	leave := func() {}
	select {
	case l.room <- struct{}{}:
		leave = func() { <-l.room }
	default:
	}
	l.live.Add(1)
	i := &imageInstance{Instance: inst, done: func() { l.grants.Delete(id); l.live.Add(-1); leave() }}
	l.kept.Store(id, i)
	return i, nil
}

// Drop implements platform.CommandLeaser.
func (l *imageLeaser) Drop(ctx context.Context, id string) error {
	i, ok := l.kept.Load(id)
	if !ok {
		return nil
	}
	if err := i.(*imageInstance).Close(ctx); err != nil {
		return err
	}
	l.kept.Delete(id)
	return nil
}

// Keep holds the instance for d, past this process if need be.
func (i *imageInstance) Keep(ctx context.Context, d time.Duration) error {
	k, ok := i.Instance.(poolleaser.Keeper)
	if !ok {
		return isolate.ErrUnsupported
	}
	return k.Keep(ctx, d)
}

func (i *imageInstance) Close(ctx context.Context) error {
	if i.handed.Load() {
		return nil
	}
	err := i.Instance.Close(ctx)
	i.once.Do(i.done)
	return err
}

// Check says why the sandbox cannot start an instance now, or nil:
// readiness and Health ask it (platform/readiness.go). It starts nothing.
func (l *imageLeaser) Check(ctx context.Context) error {
	if l.check == nil {
		return nil
	}
	return l.check(ctx)
}
