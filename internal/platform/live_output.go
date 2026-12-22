package platform

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

const (
	// MaxLiveOutput is how much of the end of a running command's output a
	// reader is shown. The finished step holds the rest.
	MaxLiveOutput = 8 << 10
	// MaxLiveCommands is how many running commands one read answers.
	MaxLiveCommands = 20

	liveOutputEvery = time.Second
	// liveOutputStale is when a record is of a command whose worker is gone:
	// a live one is written again at least every liveOutputBeat.
	liveOutputBeat  = 15 * time.Second
	liveOutputStale = time.Minute
)

// LiveCommand is a command an agent is running now, with the end of what it
// has printed so far.
type LiveCommand struct {
	// ID names the command in its run.
	ID        string    `json:"id"`
	Run       string    `json:"run"`
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
	Output    string    `json:"output"`
	// Cut says earlier output is left out.
	Cut bool `json:"cut"`
	// Movable says the reader may move it to the background.
	Movable bool `json:"movable"`
}

// liveCommand is a LiveCommand as it is kept while the command runs. It is
// never part of the run's journal: the finished step is.
type liveCommand struct {
	LiveCommand
	At time.Time `json:"at"`
}

func (p *Platform) liveOutputs() recordSet {
	return recordSet{st: p.settings.rec.st, namespace: "live-output"}
}

// streamsOutput says a command's output may be read while it runs.
//
// The platform sets no types.ToolRedactor and no argument redaction. A change
// that adds one puts Output and Command through it here too, or live output
// shows what the finished step keeps back.
func (p *Platform) streamsOutput() bool { return p.settings.rec.st != nil }

// showOutput keeps the end of out for readers until the returned function is
// called, once the command has ended.
//
// move reports whether a person asked meanwhile for the command to go to the
// background.
func (p *Platform) showOutput(ctx context.Context, req runtime.Request, command string, movable bool, out *tail) (stop func(), move func(context.Context) (commandMove, bool)) {
	stay := func(context.Context) (commandMove, bool) { return commandMove{}, false }
	info, ok := sdktypes.ToolCallInfoFromContext(ctx)
	if !ok || info.ID == "" || !p.streamsOutput() {
		return func() {}, stay
	}
	run, err := p.Runs.Get(req.Tenant, req.RunID)
	if err != nil {
		return func() {}, stay
	}
	thread := run.Thread
	if run.Root != "" && run.Root != run.ID {
		if root, err := p.Runs.Get(req.Tenant, run.Root); err == nil {
			thread = root.Thread
		}
	}
	if thread == "" {
		return func() {}, stay
	}
	key := thread + "/" + run.ID + "/" + info.ID
	set := p.liveOutputs()
	rec := liveCommand{LiveCommand: LiveCommand{ID: info.ID, Run: run.ID, Command: command, StartedAt: p.now(), Movable: movable}}
	write := func() {
		rec.Output, rec.Cut = out.end(MaxLiveOutput)
		rec.At = p.now()
		op, err := recordOp(req.Tenant, key, rec, 0)
		if err == nil {
			err = set.write(op)
		}
		if err != nil {
			p.log.Warn("platform: a running command's output could not be kept", "tenant", req.Tenant, "run", run.ID, "error", err)
		}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(liveOutputEvery)
		defer tick.Stop()
		wrote := false
		var seen int64
		var last time.Time
		for {
			select {
			case <-done:
				if wrote {
					if err := set.write(state.Delete(req.Tenant, key)); err != nil {
						p.log.Warn("platform: a finished command's live output could not be removed", "tenant", req.Tenant, "run", run.ID, "error", err)
					}
				}
				return
			case <-tick.C:
				if n := out.written(); !wrote || n != seen || time.Since(last) >= liveOutputBeat {
					write()
					wrote, seen, last = true, n, time.Now()
				}
			}
		}
	})
	return sync.OnceFunc(func() { close(done); wg.Wait() }), func(ctx context.Context) (commandMove, bool) {
		return p.moveAsked(ctx, req.Tenant, liveMoveKey(run.ID, info.ID))
	}
}

// LiveCommands are the commands agents are running now in a session who may
// read, oldest first. A command is shown to whoever its finished step is.
func (p *Platform) LiveCommands(who auth.Principal, session string) ([]LiveCommand, error) {
	out := []LiveCommand{}
	if !p.streamsOutput() {
		return out, nil
	}
	recs, _, err := p.liveOutputs().list(who.Tenant, state.Query{Prefix: session + "/", Limit: MaxLiveCommands})
	if err != nil {
		return nil, err
	}
	seer := p.Seer(who)
	for _, r := range recs {
		var c liveCommand
		if json.Unmarshal(r.Value, &c) != nil || p.now().Sub(c.At) > liveOutputStale {
			continue
		}
		run, err := p.Runs.Get(who.Tenant, c.Run)
		if errors.Is(err, runs.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if run.Status.Terminal() || !seer.Run(run) {
			continue
		}
		c.Movable = c.Movable && p.MayStop(who, run) == nil
		if shown, ok := p.shownLiveCommand(who, run, c.LiveCommand); ok {
			out = append(out, shown)
		}
	}
	slices.SortStableFunc(out, func(a, b LiveCommand) int { return a.StartedAt.Compare(b.StartedAt) })
	return out, nil
}

// shownLiveCommand is c as its finished step will read to who: it goes
// through the projection that step does.
func (p *Platform) shownLiveCommand(who auth.Principal, run runs.Run, c LiveCommand) (LiveCommand, bool) {
	args, err := json.Marshal(map[string]string{"command": c.Command})
	if err != nil {
		return LiveCommand{}, false
	}
	e, ok := p.ShownAPI(who, event.Envelope{
		Type: event.TypeToolDone, Tenant: who.Tenant, Run: run.ID, Agent: run.Agent, Time: c.StartedAt,
		Data: event.ToolDone{ID: "live", Name: ToolShell, Result: cmp.Or(c.Output, "\n"), Arguments: args},
	})
	var d struct {
		Result    *string `json:"result"`
		Arguments struct {
			Command string `json:"command"`
		} `json:"arguments"`
	}
	if !ok || json.Unmarshal(e.Data, &d) != nil || d.Result == nil || d.Arguments.Command == "" {
		return LiveCommand{}, false
	}
	c.Command = d.Arguments.Command
	if c.Output != "" {
		c.Output = *d.Result
	}
	return c, true
}

// pruneLiveOutput removes what workers that stopped mid-command left behind.
func (p *Platform) pruneLiveOutput() {
	if p.settings.rec.st == nil {
		return
	}
	set := p.liveOutputs()
	ctx, cancel := storeCtx()
	defer cancel()
	recs, err := set.st.Load(ctx, set.namespace)
	if err != nil {
		p.log.Warn("platform: old live output could not be read", "error", err)
		return
	}
	for _, r := range recs {
		var c liveCommand
		if json.Unmarshal(r.Value, &c) == nil && p.now().Sub(c.At) <= liveOutputStale {
			continue
		}
		if err := set.write(state.DeleteAt(r.Tenant, r.Key, r.Version)); err != nil && !errors.Is(err, state.ErrConflict) {
			p.log.Warn("platform: old live output could not be removed", "tenant", r.Tenant, "error", err)
		}
	}
}

// end is the last max bytes written, as text, and whether more came before.
func (t *tail) end(max int) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	buf, cut := t.buf, t.dropped
	if over := len(buf) - max; over > 0 {
		buf, cut = buf[over:], true
	}
	return strings.ToValidUTF8(string(buf), ""), cut
}

// written is how many bytes were written, to tell whether there are more.
func (t *tail) written() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.total
}
