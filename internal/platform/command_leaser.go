package platform

import (
	"context"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
)

// ErrNoCommandRoom reports a sandbox with no room left for one more
// background command: the rest is kept for turns.
var ErrNoCommandRoom error = computersBusy("the sandbox has no room for another background command; stop one, or let this one finish in its turn")

// CommandLeaser is a sandbox that can hand an instance from the run that
// leased it to a background command, and take one up that another process
// left. A sandbox that is not one runs no background commands.
type CommandLeaser interface {
	isolation.Leaser
	// HandOver gives inst to a background command: its run closing it does
	// nothing from then on, and only Drop destroys it. It fails with
	// ErrNoCommandRoom when turns need the room, and inst is unchanged.
	HandOver(inst isolation.Instance) error
	// AdoptFor returns the instance id, whichever process leased it. One
	// this process did not hold yet may reach the hosts req names from then
	// on, for req's run. It fails with isolate.ErrInstanceDied when the
	// instance is gone.
	AdoptFor(ctx context.Context, id string, req isolation.Request) (isolation.Instance, error)
	// Held are the ids this process has handed over or adopted.
	Held() []string
	// Drop destroys the instance id, if it still stands, and frees what
	// this process holds for it. One this process does not hold is left.
	Drop(ctx context.Context, id string) error
}
