package platform_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/connector"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
)

// heldPeer is a connector whose trigger comes up when it is released, or
// fails with err when that is set.
type heldPeer struct {
	surfaceFake
	release chan struct{}
	err     error
	up      atomic.Bool
}

func (h *heldPeer) Ingest(ctx context.Context, _ connector.Publish) error {
	if h.err != nil {
		return h.err
	}
	select {
	case <-h.release:
	case <-ctx.Done():
		return nil
	}
	h.up.Store(true)
	defer h.up.Store(false)
	<-ctx.Done()
	return nil
}

func (h *heldPeer) Ingesting() bool { return h.up.Load() }

func seating(peer platform.Peer) platform.Config {
	return platform.Config{Connections: func(wire.AgentStore) ([]platform.Connection, error) {
		return []platform.Connection{{Tenant: tenant, Peer: peer}}, nil
	}}
}

// waitedFor is what WaitWebhooks still waits for after a moment.
func waitedFor(t *testing.T, p *platform.Platform) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	return p.WaitWebhooks(ctx)
}

// Deliveries are waited for until Run has started the surfaces and every
// client's trigger is up, and the client that is not is named.
func TestWaitWebhooksWaitsForEveryTrigger(t *testing.T) {
	cfg := seating(&heldPeer{})
	cfg.Workspace = t.TempDir()
	idle, err := platform.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idle.Close() }()
	if err := waitedFor(t, idle); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("before Run, waiting ended with %v", err)
	}

	peer := &heldPeer{release: make(chan struct{})}
	p, _ := runningWith(t, seating(peer))
	eventually(t, "the held client is the one waited for", func() bool {
		err := waitedFor(t, p)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("with a client's trigger held, waiting ended with %v", err)
		}
		return strings.Contains(err.Error(), `github client "static-github" of "`+tenant+`"`)
	})
	close(peer.release)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := p.WaitWebhooks(ctx); err != nil || !peer.Ingesting() {
		t.Fatalf("with every trigger up, waiting ended with %v", err)
	}
}

// A trigger that stopped by itself does not come up by waiting, so it holds
// nothing else back.
func TestWaitWebhooksDoesNotWaitForATriggerThatStopped(t *testing.T) {
	p, _ := runningWith(t, seating(&heldPeer{err: errors.New("no socket")}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := p.WaitWebhooks(ctx); err != nil {
		t.Fatalf("a client whose trigger failed was waited for: %v", err)
	}
}
