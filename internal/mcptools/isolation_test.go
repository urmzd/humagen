package mcptools_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/urmzd/humagen/internal/mcptools"
	"github.com/urmzd/humagen/pkg/toolprovider"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/isolation"
	"github.com/urmzd/saige/orchestration/isolation/isolationtest"
)

type cancelingLeaser struct{ cancel context.CancelFunc }

func (l cancelingLeaser) Lease(ctx context.Context, _ isolation.Request) (isolation.Instance, error) {
	l.cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("the run's lease did not see cancellation")
}

func TestCancelingAStdioGrantExpansionCancelsItsRunLease(t *testing.T) {
	store := toolprovider.NewMemory()
	rec := stdioProvider(t)
	rec.Version = 0
	if _, err := store.PutProvider(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	g := mcptools.NewGrants(store, mcptools.Dialer(mcptools.WithResolver(resolver(t))))
	t.Cleanup(func() { _ = g.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := isolation.NewRun(cancelingLeaser{cancel: cancel}, isolation.Request{Tenant: tenant, Run: "r1", Connectors: true}, nil)
	if _, ok, err := g.Expand(isolation.WithRun(ctx, run), tenant, "mcp:fake"); !ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("expanding a grant while its lease is canceled: found %v, error %v, want cancellation", ok, err)
	}
}

func stdioProvider(t *testing.T) toolprovider.Provider {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return toolprovider.Provider{
		Tenant: tenant, Name: "fake", Transport: toolprovider.TransportStdio,
		Endpoint: exe, Args: []string{fakeArg}, CredentialRef: "vault:fake", CredentialEnv: "FAKE_TOKEN", Version: 1,
	}
}

// callEnv calls the fake server's env tool on s.
func callEnv(t *testing.T, s *mcptools.Session) string {
	t.Helper()
	ctx := context.Background()
	offered, err := s.Offered(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap := toolprovider.Snapshot{Tenant: tenant, Provider: "fake", Version: 1, Tools: pick(t, offered, map[string]toolprovider.Class{"env": toolprovider.ClassRead})}
	ts, err := s.Toolset(ctx, snap, toolprovider.GrantRead)
	if err != nil {
		t.Fatal(err)
	}
	env, err := ts.Lookup("fake__env")
	if err != nil {
		t.Fatal(err)
	}
	out, err := env.Execute(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A stdio server dialled for an isolated run runs in that run's instance, in
// its connectors compartment, with its credential in the command's own
// environment and nothing of the host's.
func TestAStdioServerOfAnIsolatedRunRunsInItsConnectorsCompartment(t *testing.T) {
	t.Setenv(canary, "host-secret")
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	run := isolation.NewRun(leaser, isolation.Request{Tenant: tenant, Run: "r1", Connectors: true}, nil)
	ctx := isolation.WithRun(context.Background(), run)

	s, err := mcptools.Connect(ctx, stdioProvider(t), mcptools.WithResolver(resolver(t)))
	if err != nil {
		t.Fatalf("Connect in a run: %v", err)
	}
	if s.Where() != "run" {
		t.Fatalf("Where = %q, want run", s.Where())
	}
	if out := callEnv(t, s); out != "token="+mcptools.Redacted+" canary=false" {
		t.Fatalf("the server reported %q", out)
	}
	insts := leaser.Instances()
	if len(insts) != 1 {
		t.Fatalf("%d instances leased, want 1", len(insts))
	}
	execs := insts[0].Execs()
	if len(execs) != 1 || execs[0].In != isolation.Connectors {
		t.Fatalf("execs = %+v, want one in the connectors compartment", execs)
	}
	if execs[0].Env["FAKE_TOKEN"] != token || len(execs[0].Env) != 1 {
		t.Fatalf("the server's environment held %d variables; want exactly its credential", len(execs[0].Env))
	}
	_ = s.Close()
	if err := run.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !insts[0].Closed() {
		t.Fatal("the run's instance outlived its release")
	}
}

// Outside a run, WithLeaser starts the server in an instance of its own,
// destroyed with the session.
func TestAStdioServerOutsideARunGetsAnInstanceOfItsOwn(t *testing.T) {
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	s, err := mcptools.Connect(context.Background(), stdioProvider(t), mcptools.WithResolver(resolver(t)), mcptools.WithLeaser(leaser))
	if err != nil {
		t.Fatal(err)
	}
	if s.Where() != "instance" {
		t.Fatalf("Where = %q, want instance", s.Where())
	}
	callEnv(t, s)
	insts := leaser.Instances()
	if len(insts) != 1 || !insts[0].Request().Connectors {
		t.Fatalf("leased %d instances; want one with a connectors compartment", len(insts))
	}
	_ = s.Close()
	if len(leaser.Open()) != 0 {
		t.Fatal("the session's instance outlived the session")
	}
}

// A grant expanded for an isolated run gets a session of that run's: never
// another run's, and closed when the run releases its instance.
func TestAGrantInAnIsolatedRunHasASessionOfTheRunsOwn(t *testing.T) {
	store := toolprovider.NewMemory()
	rec := stdioProvider(t)
	rec.Version = 0
	p, err := store.PutProvider(context.Background(), rec)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := mcptools.Connect(context.Background(), p, mcptools.WithResolver(resolver(t)))
	if err != nil {
		t.Fatal(err)
	}
	accept(t, store, probe, 0, map[string]toolprovider.Class{"env": toolprovider.ClassRead})
	_ = probe.Close()

	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	g := mcptools.NewGrants(store, mcptools.Dialer(mcptools.WithResolver(resolver(t))))
	t.Cleanup(func() { _ = g.Close() })

	expand := func(run *isolation.Run) {
		t.Helper()
		ctx := isolation.WithRun(context.Background(), run)
		for range 2 { // twice in one run: one server
			expansion, cancel := context.WithCancel(ctx)
			tools, ok, err := g.Expand(expansion, tenant, "mcp:fake")
			cancel()
			if !ok || err != nil || len(tools) != 1 {
				t.Fatalf("Expand = %d tools, ok %v, %v", len(tools), ok, err)
			}
			if _, err := tools[0].Execute(ctx, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := isolation.NewRun(leaser, isolation.Request{Tenant: tenant, Run: "a", Connectors: true}, nil)
	b := isolation.NewRun(leaser, isolation.Request{Tenant: tenant, Run: "b", Connectors: true}, nil)
	expand(a)
	expand(b)
	insts := leaser.Instances()
	if len(insts) != 2 {
		t.Fatalf("%d instances for two runs, want 2", len(insts))
	}
	for _, i := range insts {
		if n := len(i.Execs()); n != 1 {
			t.Fatalf("instance %s started %d servers, want 1", i.ID(), n)
		}
	}
	for _, r := range []*isolation.Run{a, b} {
		if err := r.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if open := leaser.Open(); len(open) != 0 {
		t.Fatalf("%d instances outlived their runs", len(open))
	}
}

// A person-scoped stdio grant expanded for a gated run starts its server in
// the run's instance, which carries the run's egress allowlist, even with a
// leaser configured for dials outside a run. Expanded with no run on the
// context, the same grant gets an instance of its own named for the
// provider, with no egress: the gate then refuses every host, which is what
// a run whose claim never reached Expand saw.
func TestAPersonScopedStdioGrantInAGatedRunGetsTheRunsEgress(t *testing.T) {
	store := toolprovider.NewMemory()
	rec := stdioProvider(t)
	rec.Version, rec.CredentialRef, rec.CredentialScope = 0, "", toolprovider.ScopePerson
	p, err := store.PutProvider(context.Background(), rec)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := mcptools.Connect(context.Background(), p, mcptools.WithPersonCredential(mcptools.PersonCredential{Secret: mcptools.NewSecret(adminToken)}))
	if err != nil {
		t.Fatal(err)
	}
	accept(t, store, probe, 0, map[string]toolprovider.Class{"env": toolprovider.ClassRead})
	_ = probe.Close()

	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	people := mcptools.PersonResolverFunc(func(_ context.Context, _ string, _ toolprovider.Provider, a event.Actor) (mcptools.PersonCredential, error) {
		if a.ID != ana.ID {
			return mcptools.PersonCredential{}, mcptools.ErrNoPersonCredential
		}
		return mcptools.PersonCredential{Secret: mcptools.NewSecret(anaToken)}, nil
	})
	g := mcptools.NewGrants(store, mcptools.Dialer(mcptools.WithLeaser(leaser)), mcptools.WithPersonResolver(people))
	t.Cleanup(func() { _ = g.Close() })

	allow := []string{"api.github.com"}
	run := isolation.NewRun(leaser, isolation.Request{Tenant: tenant, Run: "r1", Connectors: true, Egress: allow}, nil)
	ctx := isolation.WithRun(as(ana), run)
	tools, ok, err := g.Expand(ctx, tenant, "mcp:fake")
	if !ok || err != nil || len(tools) != 1 {
		t.Fatalf("Expand in the run = %d tools, ok %v, %v", len(tools), ok, err)
	}
	if out, err := tools[0].Execute(ctx, nil); err != nil || out != "token="+mcptools.Redacted+" canary=false" {
		t.Fatalf("the server reported %q, %v", out, err)
	}
	insts := leaser.Instances()
	if len(insts) != 1 {
		t.Fatalf("%d instances leased, want the run's alone", len(insts))
	}
	if req := insts[0].Request(); req.Run != "r1" || !slices.Equal(req.Egress, allow) {
		t.Fatalf("the server ran in %+v, want the run's instance with egress %q", req, allow)
	}
	if execs := insts[0].Execs(); len(execs) != 1 || execs[0].In != isolation.Connectors || execs[0].Env["FAKE_TOKEN"] != anaToken {
		t.Fatalf("execs = %d, want ana's server in the connectors compartment", len(execs))
	}
	if err := run.Release(context.Background()); err != nil {
		t.Fatal(err)
	}

	// The path the run must not take: no claim on the context.
	if _, _, err := g.Expand(as(ana), tenant, "mcp:fake"); err != nil {
		t.Fatal(err)
	}
	insts = leaser.Instances()
	if len(insts) != 2 {
		t.Fatalf("%d instances, want one more of the provider's own", len(insts))
	}
	if req := insts[1].Request(); req.Run != "provider:fake" || len(req.Egress) != 0 {
		t.Fatalf("outside a run the server ran in %+v, want provider:fake with no egress", req)
	}
}
