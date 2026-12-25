package platform

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// readyPlatform ships the built-in agents on configured models only, with an
// environment whose one model key a test may clear, and a clock it moves.
func readyPlatform(t *testing.T, cfg Config) (p *Platform, key *atomic.Value, now *atomic.Int64) {
	t.Helper()
	cfg.PreinstallBuiltins = true
	return newReadyPlatform(t, cfg)
}

// newReadyPlatform is readyPlatform in a workspace that has chosen no agents.
func newReadyPlatform(t *testing.T, cfg Config) (p *Platform, key *atomic.Value, now *atomic.Int64) {
	t.Helper()
	key, now = &atomic.Value{}, &atomic.Int64{}
	key.Store("sk-env")
	now.Store(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).UnixNano())
	cfg.Workspace, cfg.ConfiguredModelsOnly, cfg.ShipBuiltins = t.TempDir(), true, true
	cfg.Now = func() time.Time { return time.Unix(0, now.Load()).UTC() }
	cfg.Env = func(name string) (string, bool) {
		if name == "ANTHROPIC_API_KEY" {
			v := key.Load().(string)
			return v, v != ""
		}
		return "", false
	}
	cfg.SecretRefs = map[string][]string{"acme": {"ANTHROPIC_API_KEY"}}
	cfg.ModelKinds = ModelKinds{Build: func(string, string, spec.ModelBlock, KeyFunc) native.ProviderFunc {
		return func(native.Spec) (sdktypes.Provider, error) { return nil, errors.New("unused") }
	}}
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(t.Context(), "acme"); err != nil {
		t.Fatal(err)
	}
	return p, key, now
}

// Before anyone sends a message, the workspace says whether its agents can
// answer, and the first thing in the way: no provider, then a key nobody can
// read, then a sandbox that cannot start.
func TestReadinessSaysWhyAgentsCannotAnswer(t *testing.T) {
	sandbox := &checkedLeaser{}
	p, key, now := readyPlatform(t, Config{Sandbox: isolation.Sandbox{Leaser: sandbox, Name: "docker/runc"}, SandboxContained: true})
	ctx := t.Context()
	if got := p.Readiness(ctx, "acme"); got.OK || got.Cause != ReadyNoProvider {
		t.Fatalf("no provider = %+v", got)
	}
	if _, err := p.SetModelProvider(ctx, admin("acme"), KindAnthropic, ModelProviderInput{Kind: KindAnthropic, KeyRef: "env:ANTHROPIC_API_KEY"}); err != nil {
		t.Fatal(err)
	}
	if got := p.Readiness(ctx, "acme"); !got.OK || got.Cause != "" {
		t.Fatalf("a provider with a key = %+v", got)
	}
	key.Store("")
	if got := p.Readiness(ctx, "acme"); got.OK || got.Cause != ReadyKeyUnreadable {
		t.Fatalf("a key nobody can read = %+v", got)
	}
	key.Store("sk-env")
	sandbox.fail(errors.New("docker is not running"))
	// The sandbox's last check stands for a while: it runs a program.
	if got := p.Readiness(ctx, "acme"); !got.OK {
		t.Fatalf("within the interval = %+v", got)
	}
	now.Add(int64(readinessEvery + time.Second))
	if got := p.Readiness(ctx, "acme"); got.OK || got.Cause != ReadySandboxDown {
		t.Fatalf("a sandbox that cannot start = %+v", got)
	}
	// Each cause is said in its turn: the provider comes before the sandbox.
	key.Store("")
	if got := p.Readiness(ctx, "acme"); got.Cause != ReadyKeyUnreadable {
		t.Fatalf("both = %+v", got)
	}
	// Another workspace has set nothing up.
	if got := p.Readiness(ctx, "globex"); got.Cause != ReadyNoProvider {
		t.Fatalf("another workspace = %+v", got)
	}
}

// A workspace that has chosen no agents says so once a provider is set, and
// either choice answers: Built-in, or an agent of its own.
func TestReadinessSaysAWorkspaceHasNoAgents(t *testing.T) {
	for name, set := range map[string]func(*testing.T, *Platform){
		"built-in": func(t *testing.T, p *Platform) { installForTest(t, p, "acme", BuiltinPackage) },
		"its own": func(t *testing.T, p *Platform) {
			spec := wire.AgentSpec{Name: "planner", Provider: BuiltinChain[0].Provider, Model: BuiltinChain[0].Model, SystemPrompt: "Plan."}
			if _, err := p.Agents.Create(t.Context(), "acme", spec, "ada"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, _, _ := newReadyPlatform(t, Config{})
			if got := p.Readiness(t.Context(), "acme"); got.OK || got.Cause != ReadyNoProvider {
				t.Fatalf("no provider = %+v", got)
			}
			if _, err := p.SetModelProvider(t.Context(), admin("acme"), KindAnthropic, ModelProviderInput{Kind: KindAnthropic, KeyRef: "env:ANTHROPIC_API_KEY"}); err != nil {
				t.Fatal(err)
			}
			if got := p.Readiness(t.Context(), "acme"); got.OK || got.Cause != ReadyNoAgents {
				t.Fatalf("a provider and no agents = %+v", got)
			}
			set(t, p)
			if got := p.Readiness(t.Context(), "acme"); !got.OK || got.Cause != "" {
				t.Fatalf("with an agent = %+v", got)
			}
		})
	}
}

// A provider the deployment declares is ready when its key can be read, as
// Extensions.Keys says; the check runs a program at most every interval.
func TestADeclaredProvidersKeyIsCheckedAtMostEveryInterval(t *testing.T) {
	var calls atomic.Int64
	var refuse atomic.Bool
	build := func(native.Spec) (sdktypes.Provider, error) { return nil, errors.New("unused") }
	p, _, now := readyPlatform(t, Config{Ext: Extensions{
		Providers: map[string]native.ProviderFunc{KindAnthropic: build},
		Keys: map[string]Probe{KindAnthropic: func(context.Context) error {
			calls.Add(1)
			if refuse.Load() {
				return errors.New("key env:ANTHROPIC_API_KEY is not set")
			}
			return nil
		}},
	}})
	ctx := t.Context()
	for range 3 {
		if got := p.Readiness(ctx, "acme"); !got.OK {
			t.Fatalf("a declared provider with its key = %+v", got)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("the key was read %d times within the interval", calls.Load())
	}
	refuse.Store(true)
	now.Add(int64(readinessEvery + time.Second))
	if got := p.Readiness(ctx, "acme"); got.Cause != ReadyKeyUnreadable {
		t.Fatalf("a declared key nobody can read = %+v", got)
	}
}

// Health has a Sandbox row, and a store kept in memory is degraded: it is
// lost on restart.
func TestHealthSaysWhereToolsRunAndWhatIsLostOnRestart(t *testing.T) {
	down := &checkedLeaser{}
	down.fail(errors.New("sandbox docker/runc is unavailable: docker not found"))
	for name, c := range map[string]struct {
		cfg    Config
		status string
		detail string
	}{
		"unisolated":    {Config{}, HealthDegraded, "Not isolated: tools run on this host"},
		"down":          {Config{Sandbox: isolation.Sandbox{Leaser: down, Name: "docker/runc"}, SandboxContained: true}, HealthDown, "docker not found"},
		"not contained": {Config{Sandbox: isolation.Sandbox{Leaser: &checkedLeaser{}, Name: "local (not isolated)"}}, HealthDegraded, "Not contained"},
		"isolated":      {Config{Sandbox: isolation.Sandbox{Leaser: &checkedLeaser{}, Name: "docker/runsc"}, SandboxContained: true}, HealthOperational, "docker/runsc"},
	} {
		t.Run(name, func(t *testing.T) {
			p, _, _ := readyPlatform(t, c.cfg)
			byID := map[string]HealthComponent{}
			for _, comp := range p.Health(t.Context()).Components {
				byID[comp.ID] = comp
			}
			box := byID["sandbox"]
			if box.Name != "Sandbox" || box.Status != c.status || !strings.Contains(box.Detail, c.detail) {
				t.Fatalf("sandbox = %+v", box)
			}
			for _, id := range []string{"stores", "bus"} {
				if got := byID[id]; got.Status != HealthDegraded || got.Detail != "Lost on restart" {
					t.Errorf("%s in memory = %+v", id, got)
				}
			}
		})
	}
}

// A person tells the admins with one press: one workspace alert for
// role:admin, whoever asks, at most once a day for each person, and it
// resolves itself once agents can answer.
func TestTellingTheAdminsRaisesOneAlertThatResolvesItself(t *testing.T) {
	p, _, now := newReadyPlatform(t, Config{})
	ctx := t.Context()
	viewer := func(subject string) auth.Principal {
		return auth.Principal{Tenant: "acme", Subject: subject, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	}
	told := func() []alerts.Alert {
		t.Helper()
		all, err := p.Alerts.Alerts("acme")
		if err != nil {
			t.Fatal(err)
		}
		var out []alerts.Alert
		for _, a := range all {
			if a.Rule == tellAdminsKey {
				out = append(out, a)
			}
		}
		return out
	}
	first, err := p.TellAdmins(ctx, viewer("vic"))
	if err != nil || first.Cause != ReadyNoProvider || !first.At.Equal(p.now()) {
		t.Fatalf("told = %+v, %v", first, err)
	}
	got := told()
	if len(got) != 1 {
		t.Fatalf("alerts = %+v", got)
	}
	a := got[0]
	if a.Kind != alerts.Workspace || a.Priority != alerts.Normal || a.Session != "" || a.Action != "/get-started/provider" ||
		len(a.Who) != 1 || a.Who[0] != "role:admin" || a.Title != "Agents cannot answer yet" || !a.Open() {
		t.Fatalf("the admins' alert = %+v", a)
	}
	// Again within the day: nothing new, and when they told them.
	now.Add(int64(time.Hour))
	again, err := p.TellAdmins(ctx, viewer("vic"))
	if err != nil || !again.At.Equal(first.At) {
		t.Fatalf("again within the day = %+v, %v", again, err)
	}
	// Someone else asks: still the one alert.
	if other, err := p.TellAdmins(ctx, viewer("wes")); err != nil || !other.At.Equal(p.now()) {
		t.Fatalf("another person = %+v, %v", other, err)
	}
	if got := told(); len(got) != 1 {
		t.Fatalf("two asks made %d alerts", len(got))
	}
	// Agents can answer: the alert resolves itself, as Humagen.
	if _, err := p.SetModelProvider(ctx, admin("acme"), KindAnthropic, ModelProviderInput{Kind: KindAnthropic, KeyRef: "env:ANTHROPIC_API_KEY"}); err != nil {
		t.Fatal(err)
	}
	installForTest(t, p, "acme", BuiltinPackage)
	if ready := p.Readiness(ctx, "acme"); !ready.OK {
		t.Fatalf("ready = %+v", ready)
	}
	if got := told(); len(got) != 1 || got[0].Open() || got[0].ResolvedBy != p.cfg.EntryAgent {
		t.Fatalf("after agents can answer = %+v", got)
	}
	if _, err := p.TellAdmins(ctx, viewer("vic")); !errors.Is(err, ErrReady) {
		t.Fatalf("telling the admins with nothing to tell = %v", err)
	}
}

// Someone with no role is recorded waiting, and a machine or a person who
// holds a role is not.
func TestOnlyAPersonWithNoRoleWaits(t *testing.T) {
	p, _, _ := readyPlatform(t, Config{})
	p.SeeWaiting(auth.Principal{Tenant: "acme", Subject: "person:fox", Kind: auth.User, Name: "Fox"})
	p.SeeWaiting(auth.Principal{Tenant: "acme", Subject: "svc", Kind: auth.Machine})
	p.SeeWaiting(auth.Principal{Tenant: "acme", Subject: "person:ana", Kind: auth.User, Roles: []auth.Role{auth.Viewer}})
	list, err := p.People.Waiting("acme", p.now())
	if err != nil || len(list) != 1 || list[0].Subject != "person:fox" || list[0].Name != "Fox" {
		t.Fatalf("waiting = %+v, %v", list, err)
	}
}

// The model keys a workspace's providers may name are the ones the server
// gives it and that hold a value.
func TestModelKeyRefsAreTheOnesTheWorkspaceMayRead(t *testing.T) {
	p, key, _ := readyPlatform(t, Config{})
	if got := p.ModelKeyRefs("acme"); len(got) != 1 || got[0] != "env:ANTHROPIC_API_KEY" {
		t.Fatalf("acme = %v", got)
	}
	if got := p.ModelKeyRefs("globex"); len(got) != 0 {
		t.Fatalf("a workspace given nothing = %v", got)
	}
	key.Store("")
	if got := p.ModelKeyRefs("acme"); len(got) != 0 {
		t.Fatalf("an unset variable = %v", got)
	}
}

// checkedLeaser is a sandbox that starts nothing and says whether it could.
type checkedLeaser struct {
	mu  sync.Mutex
	err error
}

func (l *checkedLeaser) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = err
}

func (l *checkedLeaser) Check(context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

func (l *checkedLeaser) Lease(context.Context, isolation.Request) (isolation.Instance, error) {
	return nil, errors.New("checkedLeaser starts nothing")
}

// Callers that find a key's check stale share one run of it: every
// GET /api/me asks, and the check may start a program.
func TestCallersOfAStaleCheckShareOneRun(t *testing.T) {
	var calls atomic.Int64
	release := make(chan struct{})
	build := func(native.Spec) (sdktypes.Provider, error) { return nil, errors.New("unused") }
	p, _, _ := readyPlatform(t, Config{Ext: Extensions{
		Providers: map[string]native.ProviderFunc{KindAnthropic: build},
		Keys: map[string]Probe{KindAnthropic: func(context.Context) error {
			calls.Add(1)
			<-release
			return nil
		}},
	}})
	ctx := t.Context()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if got := p.Readiness(ctx, "acme"); !got.OK {
				t.Errorf("a declared provider with its key = %+v", got)
			}
		})
	}
	// Let every caller reach the check before it answers.
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("8 callers ran the check %d times", calls.Load())
	}
}

// failingAgents is a store whose reads fail, as a database that is down.
type failingAgents struct{ wire.AgentStore }

func (failingAgents) Get(context.Context, string, string, int) (wire.Revision, error) {
	return wire.Revision{}, errors.New("connection refused")
}

// A store that cannot be read says nothing about providers, so readiness
// does not send the person to set one up.
func TestAStoreThatCannotBeReadIsNotNoProvider(t *testing.T) {
	p, _, _ := readyPlatform(t, Config{})
	ctx := t.Context()
	if got := p.Readiness(ctx, "acme"); got.Cause != ReadyNoProvider {
		t.Fatalf("no provider = %+v", got)
	}
	p.Agents = failingAgents{p.Agents}
	if got := p.Readiness(ctx, "acme"); !got.OK || got.Cause != "" {
		t.Fatalf("an unreadable store = %+v", got)
	}
}

type readinessAlertFault struct {
	state.Store
	failRead, failWrite atomic.Bool
}

func (s *readinessAlertFault) Lookup(ctx context.Context, ns, tenant, key string) (state.Record, error) {
	if ns == "alerts" && s.failRead.CompareAndSwap(true, false) {
		return state.Record{}, statetest.ErrInjected
	}
	return s.Store.Lookup(ctx, ns, tenant, key)
}

func (s *readinessAlertFault) Write(ctx context.Context, ns string, ops ...state.Op) error {
	if ns == "alerts" && s.failWrite.CompareAndSwap(true, false) {
		return statetest.ErrInjected
	}
	return s.Store.Write(ctx, ns, ops...)
}

func TestReadinessAlertRetriesStorageFailures(t *testing.T) {
	for _, fault := range []string{"lookup", "acknowledgment"} {
		t.Run(fault, func(t *testing.T) {
			st := &readinessAlertFault{Store: state.NewMemory()}
			p, _, _ := readyPlatform(t, Config{Backends: Backends{State: st}})
			who := auth.Principal{Tenant: "acme", Subject: "vic", Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
			st.failWrite.Store(true)
			if _, err := p.TellAdmins(t.Context(), who); err == nil {
				t.Fatal("first raise succeeded despite the failed write")
			}
			if _, err := p.TellAdmins(t.Context(), who); err != nil {
				t.Fatal(err)
			}
			id, err := p.Alerts.OpenRaisedID("acme", tellAdminsKey)
			if err != nil || id == "" {
				t.Fatalf("retry did not raise an alert: %q, %v", id, err)
			}
			if fault == "lookup" {
				st.failRead.Store(true)
			} else {
				st.failWrite.Store(true)
			}
			p.resolveTold("acme")
			if a, err := p.Alerts.Alert("acme", id); err != nil || !a.Open() {
				t.Fatalf("failed resolution: %+v, %v", a, err)
			}
			p.resolveTold("acme")
			if a, err := p.Alerts.Alert("acme", id); err != nil || a.Open() {
				t.Fatalf("retried resolution: %+v, %v", a, err)
			}
		})
	}
}

func TestTellAdminsRetriesInboxDelivery(t *testing.T) {
	st := &authAlertFault{Store: state.NewMemory()}
	p, _, _ := readyPlatform(t, Config{Backends: Backends{State: st}})
	who := auth.Principal{Tenant: "acme", Subject: "vic", Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	st.fail.Store(true)
	if _, err := p.TellAdmins(t.Context(), who); err == nil {
		t.Fatal("inbox write failure was not returned")
	}
	id, err := p.Alerts.OpenRaisedID("acme", tellAdminsKey)
	if err != nil || id == "" {
		t.Fatalf("missing committed alert: %q, %v", id, err)
	}
	if _, err := p.TellAdmins(t.Context(), who); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Inbox.ByKey("acme", alertKey(id)); !ok {
		t.Fatal("retry did not deliver the existing alert")
	}
}
