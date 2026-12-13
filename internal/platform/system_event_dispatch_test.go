package platform

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/bus"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// The shadow consumer can commit while the producer is still in the callback
// which follows the durable alert write. A settings change in between must
// leave the producer responsible for that alert.
func TestAlertStillGetsTriagedWhenShadowCommitsBeforeTheSwitch(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	group, err := p.broker.Consume(ctx, groupAlertOpened, bus.Subscription{Tenant: "acme", Channels: []string{"humagen://"}, Types: []string{event.TypeAlertOpened}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = group.Close() }()
	waiting := make(chan struct{})
	release := make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	p.Alerts.OnRaise(func(tenant string, a alerts.Alert) {
		close(waiting)
		<-release
		p.alertRaised(tenant, a)
	})
	done := make(chan error, 1)
	go func() {
		_, _, err := p.Alerts.Raise("acme", "switch", alerts.Alert{Kind: alerts.Budget, Severity: alerts.Warning, Title: "A limit", At: time.Now()})
		done <- err
	}()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("alert wasn't raised: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	delivery, err := group.Recv(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.onAlertOpened(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	if err := group.Commit(ctx, delivery.Pos); err != nil {
		t.Fatal(err)
	}
	cfg := p.Settings("acme")
	cfg.Events = map[string]EventSetting{EventAlertOpened: {Dispatch: DispatchBus, Off: true}}
	if err := p.SetSettings(ctx, "acme", cfg); err != nil {
		t.Fatal(err)
	}
	resume()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p.triaging.Wait()
	id := delivery.Event.Data.(event.AlertOpened).Alert
	a, err := p.Alerts.Alert("acme", id)
	if err != nil || a.Triage == nil || a.Triage.Source != alerts.TriageRules {
		t.Fatalf("alert after settings switch: %+v (%v)", a.Triage, err)
	}
}

func TestDispatchBoundariesSurviveReopenAndRollback(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		var first, second settings
		if err := first.open(a); err != nil {
			t.Fatal(err)
		}
		if err := second.open(b); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(123, 0).UTC()
		check := func(s *settings, tenant string, at time.Time, want string) {
			t.Helper()
			got, err := s.dispatchAt(tenant, EventTurnEnded, at)
			if err != nil || got != want {
				t.Fatalf("dispatch at %v = %s, want %s (%v)", at, got, want, err)
			}
		}
		change := func(mode string) {
			t.Helper()
			err := first.update("acme", func(v *storedSettings) error {
				next := v.Settings
				next.Events = map[string]EventSetting{EventTurnEnded: {Dispatch: mode}}
				v.sealDispatch(next)
				v.Settings = next
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		check(&second, "acme", at, DispatchShadow)
		change(DispatchBus)
		check(&first, "acme", at, DispatchShadow)
		check(&second, "acme", at.Add(-time.Hour), DispatchShadow)
		check(&second, "acme", at.Add(time.Second), DispatchBus)
		change(DispatchHook)
		check(&second, "acme", at.Add(time.Second), DispatchBus)
		check(&first, "acme", at.Add(2*time.Second), DispatchHook)
		check(&first, "other", at.Add(2*time.Second), DispatchShadow)
	})
}

func TestDispatchSelectionRequiresTheWatermarkWrite(t *testing.T) {
	st := statetest.NewFaulty(state.NewMemory())
	var s settings
	if err := s.open(st); err != nil {
		t.Fatal(err)
	}
	st.Fail(statetest.ErrInjected)
	at := time.Now()
	if _, err := s.dispatchAt("acme", EventCallHeld, at); !errors.Is(err, statetest.ErrInjected) {
		t.Fatalf("dispatch selection after failed write = %v", err)
	}
	st.Fail(nil)
	if mode, err := s.dispatchAt("acme", EventCallHeld, at); err != nil || mode != DispatchShadow {
		t.Fatalf("dispatch after retry = %s, %v", mode, err)
	}
}

func TestAlertLabelWriteFailureLeavesTheDeliveryRetryable(t *testing.T) {
	st := statetest.NewFaulty(state.NewMemory())
	p, err := New(Config{Workspace: t.TempDir(), Backends: Backends{Shared: st}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	at := time.Now()
	cfg := p.Settings("acme")
	cfg.Events = map[string]EventSetting{EventAlertOpened: {Dispatch: DispatchBus, Off: true}}
	if err := p.SetSettings(t.Context(), "acme", cfg); err != nil {
		t.Fatal(err)
	}
	p.Alerts.OnRaise(nil)
	a, _, err := p.Alerts.Raise("acme", "test", alerts.Alert{Kind: alerts.Budget, Severity: alerts.Warning, Title: "A limit", At: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.dispatchAt("acme", EventAlertOpened, a.At); err != nil {
		t.Fatal(err)
	}
	d := bus.Delivery{Event: event.Envelope{Tenant: "acme", Data: event.AlertOpened{Alert: a.ID}}}
	st.Fail(statetest.ErrInjected)
	if err := p.onAlertOpened(t.Context(), d); !errors.Is(err, statetest.ErrInjected) {
		t.Fatalf("label persistence failure = %v", err)
	}
	st.Fail(nil)
	if err := p.onAlertOpened(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	got, err := p.Alerts.Alert("acme", a.ID)
	if err != nil || got.Triage == nil {
		t.Fatalf("retried triage = %+v, %v", got.Triage, err)
	}
}

func TestBrokerWithoutGroupsKeepsLegacyHooks(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir(), Bus: struct{ bus.Bus }{bus.NewMemory()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	cfg := p.Settings("acme")
	cfg.Events = map[string]EventSetting{EventCallHeld: {Dispatch: DispatchBus}}
	if err := p.SetSettings(t.Context(), "acme", cfg); !errors.Is(err, ErrSettings) {
		t.Fatalf("unsupported settings = %v", err)
	}
	// A previous installation may already have saved bus dispatch.
	if err := p.settings.update("acme", func(s *storedSettings) error { s.Settings = cfg; return nil }); err != nil {
		t.Fatal(err)
	}
	if p.onBusAt("acme", EventCallHeld, time.Now()) || p.dispatchOf("acme", EventCallHeld) != DispatchHook {
		t.Fatal("legacy hook skipped on a broker without groups")
	}
}

// Losing the underlying run read must not treat a system or evaluation alert
// as a person’s alert. A successful lookup with no run remains valid.
type triageReadFault struct {
	*state.Memory
	fail atomic.Bool
}

func (s *triageReadFault) LookupMany(ctx context.Context, ns, tenant string, keys []string) ([]state.Record, error) {
	if ns == "runs.v2" && s.fail.Load() {
		return nil, statetest.ErrInjected
	}
	return s.Memory.LookupMany(ctx, ns, tenant, keys)
}

func TestAlertRunReadFailureLeavesTriagePending(t *testing.T) {
	st := &triageReadFault{Memory: state.NewMemory()}
	p, err := New(Config{Workspace: t.TempDir(), Backends: Backends{Shared: st}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	cfg := p.Settings("acme")
	cfg.Events = map[string]EventSetting{EventAlertOpened: {Dispatch: DispatchBus, Off: true}}
	if err := p.SetSettings(t.Context(), "acme", cfg); err != nil {
		t.Fatal(err)
	}
	p.Alerts.OnRaise(nil)
	a, _, err := p.Alerts.Raise("acme", "run-read", alerts.Alert{Kind: alerts.RunFailed, Severity: alerts.Warning, RunID: "prior-run", Title: "Stopped", At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	d := bus.Delivery{Event: event.Envelope{Tenant: "acme", Data: event.AlertOpened{Alert: a.ID}}}
	st.fail.Store(true)
	if err := p.onAlertOpened(t.Context(), d); !errors.Is(err, statetest.ErrInjected) {
		t.Fatalf("delivery with unreadable run = %v", err)
	}
	got, err := p.Alerts.Alert("acme", a.ID)
	if err != nil || got.Triage != nil {
		t.Fatalf("triage while provenance unreadable = %+v (%v)", got.Triage, err)
	}
	st.fail.Store(false)
	if err := p.onAlertOpened(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	got, err = p.Alerts.Alert("acme", a.ID)
	if err != nil || got.Triage == nil || got.Triage.Source != alerts.TriageRules {
		t.Fatalf("triage after lookup succeeds = %+v (%v)", got.Triage, err)
	}
}
