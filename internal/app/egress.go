package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/urmzd/humagen-sdk/sandbox/isolate/egress"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
)

// The egress gate (docs/reference/spec.md, Egress): sandbox's forward
// proxy, served by this process, and a sandbox instance's only way out.
// The leaser grants each lease the hosts its run's egress ceiling allows;
// this file starts the gate and carries its decisions to the audit log.

// egressGateOf is the spec's gate block, and whether the egress slot asks
// for a gate at all. The block was checked when the file was read.
func egressGateOf(l loaded) (spec.EgressGate, bool) {
	slot := l.cfg.System.Spec.Egress
	if slot.Kind != "gate" {
		return spec.EgressGate{}, false
	}
	b, _ := spec.Block[spec.EgressGate](slot)
	if b.Listen == "" {
		b.Listen = spec.DefaultEgressListen
	}
	return b, true
}

// dockerEgress refuses a gate docker instances could not use. They have no
// network: the driver carries what they send to the gate's address, on their
// own loopback, to the same address on this server's.
func dockerEgress(g spec.EgressGate) error {
	at, err := netip.ParseAddrPort(g.Listen)
	if err != nil || !at.Addr().Is4() || !at.Addr().IsLoopback() || at.Port() == 0 {
		return fmt.Errorf("egress: gate: the docker sandbox needs listen on an IPv4 loopback address and port, such as %s; it is %q", spec.DefaultEgressListen, g.Listen)
	}
	if g.Address != "" && g.Address != g.Listen {
		return fmt.Errorf("egress: gate: leave address out: docker instances reach the gate where it listens, %s, not at %q", g.Listen, g.Address)
	}
	return nil
}

// The gate's key is one record, created by whichever server asks first and
// never changed. Every server on one store derives the same tokens from it,
// so a background command keeps its way out when another server adopts its
// sandbox.
const (
	egressKeyNamespace = "egress.gate"
	egressKeyRecord    = "key"
	egressKeyTenant    = "deployment"
)

func egressKey(st state.Store) ([]byte, error) {
	if st == nil {
		st = state.NewMemory()
	}
	kept := state.NewTable[[]byte](st, egressKeyNamespace)
	var key []byte
	err := state.Retry(func() error {
		it, err := kept.Lookup(egressKeyTenant, egressKeyRecord)
		if err == nil {
			key = it.Value
			return nil
		}
		if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		key = make([]byte, egress.MinKey)
		_, _ = rand.Read(key) // never fails (crypto/rand)
		b := kept.Batch()
		b.Create(egressKeyTenant, egressKeyRecord, key)
		return b.Commit()
	})
	if err != nil {
		return nil, err
	}
	if len(key) != egress.MinKey {
		return nil, errors.New("the stored key is damaged")
	}
	return key, nil
}

// runningGate is a started gate and how to stop it.
type runningGate struct {
	egress *poolleaser.Egress
	stop   func()
}

// openEgress starts the gate with the key kept in st.
func openEgress(ctx context.Context, g spec.EgressGate, st state.Store, decisions *egressLog, log *slog.Logger) (runningGate, error) {
	key, err := egressKey(st)
	if err != nil {
		return runningGate{}, fmt.Errorf("egress: gate: its key: %w", err)
	}
	return startEgress(ctx, g, key, decisions, log)
}

// startEgress listens on g.Listen now, so a port in use fails the start,
// and serves the gate there until stop. Instances reach it at g.Address,
// or where it listens when that is empty. key makes its tokens.
func startEgress(ctx context.Context, g spec.EgressGate, key []byte, decisions *egressLog, log *slog.Logger) (runningGate, error) {
	ln, err := net.Listen("tcp", g.Listen)
	if err != nil {
		return runningGate{}, fmt.Errorf("egress: gate: %w", err)
	}
	gateCtx, cancelGate := context.WithCancel(ctx)
	gate := egress.New(egress.Config{
		AllowNonPublic: g.AllowNonPublic,
		Key:            key,
		OnDecision:     func(d egress.Decision) { decisions.add(gateCtx, d) },
	})
	opening := newOpeningGate(gateCtx, gate, gateOpening)
	var leased poolleaser.Gate = opening
	if decisions != nil {
		leased = endingGate{Gate: opening, decisions: decisions}
	}
	srv := &http.Server{Handler: opening, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		defer cancelGate()
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Error("egress: the gate stopped: instances have no way out", "error", err)
		}
	}()
	addr := cmp.Or(g.Address, ln.Addr().String())
	log.Info("egress: gate listening", "listen", ln.Addr().String(), "address", addr)
	stop := func() {
		cancelGate()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	return runningGate{egress: &poolleaser.Egress{Gate: leased, Address: addr}, stop: stop}, nil
}

// gateOpening is how long a gate that just started lets a request wait for
// its grant. A background command that outlived its server asks this one
// before the platform has taken it up, which takes until this process leads.
const gateOpening = 30 * time.Second

// openingGate is a gate that, while it opens, holds a request whose token it
// has not granted yet, and lets it go on once it has. Without it a command
// is refused (407) for asking before it was taken up, and most clients take
// that for final. It allows nothing itself: every request is then the gate's
// to decide, so a token it never grants is refused when the opening ends.
type openingGate struct {
	*egress.Gate
	ctx   context.Context // ends with the gate
	until time.Time

	mu      sync.Mutex
	tokens  map[string]bool // granted while it opens
	granted chan struct{}   // closed at the next grant
}

func newOpeningGate(ctx context.Context, gate *egress.Gate, d time.Duration) *openingGate {
	return &openingGate{Gate: gate, ctx: ctx, until: time.Now().Add(d), tokens: map[string]bool{}, granted: make(chan struct{})}
}

func (g *openingGate) Grant(id string, p egress.Policy) (string, error) {
	token, err := g.Gate.Grant(id, p)
	if err != nil || !time.Now().Before(g.until) {
		return token, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tokens[token] = true
	close(g.granted)
	g.granted = make(chan struct{})
	return token, nil
}

func (g *openingGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if left := time.Until(g.until); left > 0 {
		if token := proxyToken(r); token != "" {
			g.await(r.Context(), token, left)
		}
	}
	g.Gate.ServeHTTP(w, r)
}

// await returns once token is granted, or there is no more use in waiting.
func (g *openingGate) await(ctx context.Context, token string, left time.Duration) {
	opened := time.NewTimer(left)
	defer opened.Stop()
	for {
		g.mu.Lock()
		known, next := g.tokens[token], g.granted
		g.mu.Unlock()
		if known {
			return
		}
		select {
		case <-next:
		case <-opened.C:
			return
		case <-ctx.Done():
			return
		case <-g.ctx.Done():
			return
		}
	}
}

// proxyToken is the token a request carries for the gate: the password of
// its proxy credentials, or "" for a request with none.
func proxyToken(r *http.Request) string {
	as := http.Request{Header: http.Header{"Authorization": r.Header.Values("Proxy-Authorization")}}
	_, token, _ := as.BasicAuth()
	return token
}

// endingGate is the gate as the leaser grants and revokes through it. A
// revoked grant is a destroyed instance, so its run makes no more requests
// and the audit log is told to record what the run did.
type endingGate struct {
	poolleaser.Gate
	decisions *egressLog
}

func (g endingGate) Revoke(id string) {
	req, known := g.decisions.granted(id)
	g.Gate.Revoke(id)
	if known {
		g.decisions.end(req)
	}
}

// egressLog carries the gate's decisions to the audit log, which counts
// them per run and destination, and tells it when a run's grant ends. Its
// bounded queue applies backpressure to the gate when the audit log falls
// behind, so a full queue cannot discard a decision and its attribution.
type egressLog struct {
	log    *slog.Logger
	queue  chan egressDecision
	leaser atomic.Pointer[granter]
}

// granter finds the request an egress grant was made for.
type granter interface {
	Granted(id string) (isolation.Request, bool)
}

type egressDecision struct {
	req   isolation.Request
	known bool
	d     egress.Decision
	// ended marks the end of req's grant in place of a decision.
	ended bool
}

// egressSink is where decisions go: the platform's audit log.
type egressSink interface {
	// AuditEgress counts one decision for the run req was leased for.
	AuditEgress(req isolation.Request, d egress.Decision) error
	// EndEgress records what req's run did: its grant has ended.
	EndEgress(req isolation.Request) error
}

// maxEgressQueue bounds the decisions waiting for the audit log.
const maxEgressQueue = 1024

func newEgressLog(log *slog.Logger) *egressLog {
	return &egressLog{log: log, queue: make(chan egressDecision, maxEgressQueue)}
}

// from names the leaser whose grants decisions belong to.
func (e *egressLog) from(l granter) {
	if e != nil {
		e.leaser.Store(&l)
	}
}

// granted is the request grant id was made for, while its lease is out.
func (e *egressLog) granted(id string) (isolation.Request, bool) {
	if l := e.leaser.Load(); l != nil && id != "" {
		return (*l).Granted(id)
	}
	return isolation.Request{}, false
}

// end queues the end of req's grant behind the decisions already queued.
// It never waits: with the queue full, the run's records are written when
// their window passes instead.
func (e *egressLog) end(req isolation.Request) {
	select {
	case e.queue <- egressDecision{req: req, known: true, ended: true}:
	default:
	}
}

// add is the gate's OnDecision. It finds the run the decision's grant was
// made for while the lease is still out. Stopping the gate releases calls
// waiting for a consumer that may already have stopped.
func (e *egressLog) add(ctx context.Context, d egress.Decision) {
	if e == nil {
		return
	}
	x := egressDecision{d: d}
	x.req, x.known = e.granted(d.Grant)
	select {
	case e.queue <- x:
	case <-ctx.Done():
		e.log.Warn("egress: a decision was not audited during shutdown", "run", x.req.Run, "host", d.Host)
	}
}

// run hands decisions and ended grants to sink until ctx ends.
func (e *egressLog) run(ctx context.Context, sink egressSink) {
	for {
		select {
		case <-ctx.Done():
			return
		case x := <-e.queue:
			switch {
			case x.ended:
				if err := sink.EndEgress(x.req); err != nil {
					e.log.Warn("egress: a run's requests were not audited", "run", x.req.Run, "error", err)
				}
			case !x.known:
				// No grant: a token that was never valid or was revoked.
				e.log.Warn("egress: a request with no valid grant was refused", "method", x.d.Method, "host", x.d.Host, "port", x.d.Port, "reason", x.d.Reason)
			default:
				if err := sink.AuditEgress(x.req, x.d); err != nil {
					e.log.Warn("egress: requests were not audited", "run", x.req.Run, "error", err)
				}
			}
		}
	}
}
