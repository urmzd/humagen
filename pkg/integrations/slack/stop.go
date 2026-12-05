package slack

import (
	"context"
	"errors"
	"sync"

	"github.com/urmzd/saige/orchestration/address"
	transport "github.com/urmzd/saige/orchestration/connectors/slack"
	"github.com/urmzd/saige/orchestration/event"
)

// StopFunc asks one run to stop at the request of the Slack user who pressed
// stop. nil means the run was asked to stop. ErrStopRefused means the user
// may not stop it, and ErrNothingToStop that it is not the host's to stop or
// has already ended; neither is a failure. It is an alias so a composition
// root can ask for the capability without importing this package.
type StopFunc = func(ctx context.Context, runID, slackUser string) error

// ErrStopRefused is what a StopFunc answers when the Slack user may not stop
// the run. The run is left as it is: still open, nothing said in the
// session, and the press is acknowledged so Slack does not deliver it again.
var ErrStopRefused = errors.New("slack: stop refused")

// ErrNothingToStop is what a StopFunc answers for a run it did not ask to
// stop because it is not the host's to stop, or has already ended. Nobody is
// told the run stopped.
var ErrNothingToStop = errors.New("slack: nothing to stop")

// maxRuns bounds how many open and stopping runs the connector remembers.
// Forgetting an open run costs its stop button; forgetting a stopping one lets
// a late lifecycle event set the session back to working until the run ends.
const maxRuns = 4096

// live maps Slack sessions to the runs answering in them, which is what turns
// "stop this session" into "stop these runs". It is in memory, like the sink's
// message handles: a restart forgets which runs a session holds.
//
// A run that was asked to stop moves from open to asked. It is no longer
// stopped again by a second press, and until it ends nothing it publishes may
// set the session back to working. Its events are still delivered: the
// runtime ends it with lifecycle.stopped, which the sink renders as stopped
// under what the agent had said.
type live struct {
	mu    sync.Mutex
	open  map[string]session
	asked map[string]bool
	stop  StopFunc
}

// session is where one run is answering.
type session struct{ workspace, channel, thread string }

func sessionOf(a address.Address) session {
	thread, _ := a.Param("thread")
	return session{workspace: a.Workspace, channel: a.Path[0], thread: thread}
}

// OnStop sets what stops a run. Until it is set no run is told, and a press
// confirms nothing.
func (c *Connector) OnStop(fn StopFunc) {
	c.live.mu.Lock()
	defer c.live.mu.Unlock()
	c.live.stop = fn
}

// track records a run's lifecycle. It reports whether the run has been asked
// to stop from Slack and has not ended, in which case the event may still be
// rendered but must not move the session's status off active.
func (l *live) track(to address.Address, e event.Envelope) (stopping bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch e.Type {
	case event.TypeAccepted, event.TypeStarted, event.TypeResumed, event.TypeParked:
		if l.asked[e.Run] {
			return true
		}
		if len(l.open) >= maxRuns {
			clear(l.open)
		}
		l.open[e.Run] = sessionOf(to)
	case event.TypeCompleted, event.TypeFailed, event.TypeStopped:
		delete(l.open, e.Run)
		delete(l.asked, e.Run)
	}
	return l.asked[e.Run]
}

// in lists the runs open in a session. A code channel is one session, so a
// stop without a thread covers every run in the channel.
func (l *live) in(s session) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []string
	for id, at := range l.open {
		if at.workspace == s.workspace && at.channel == s.channel && (s.thread == "" || at.thread == s.thread) {
			ids = append(ids, id)
		}
	}
	return ids
}

// settle records that a run was asked to stop.
func (l *live) settle(runID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.open, runID)
	if len(l.asked) >= maxRuns {
		clear(l.asked)
	}
	l.asked[runID] = true
}

// stopped handles a person pressing stop on a session, in the order Slack asks
// for: stop the work, say so, move the status off processing. Slack does none
// of that itself.
//
// Stopping the work is asking the runtime, which interrupts the model call and
// ends the run with lifecycle.stopped. That event arrives on its own and is
// rendered by the sink as stopped, under the partial answer. A run is marked
// asked only once the platform accepted the request, so a failure leaves it
// stoppable and Slack's redelivery tries again.
// stopRequest is a person pressing stop on a session.
type stopRequest struct {
	Session address.Address
	User    string
}

// stopOf reads a stop from the event the trigger raises for it.
func stopOf(b event.SlackSessionStopped) stopRequest {
	at := address.Address{Connector: transport.Name, Workspace: b.Team, Path: []string{b.Channel}}
	if b.ThreadTS != "" {
		at = at.WithParam("thread", b.ThreadTS)
	}
	return stopRequest{Session: at, User: b.User}
}

func (c *Connector) stopped(ctx context.Context, s stopRequest) error {
	at := sessionOf(s.Session)
	c.live.mu.Lock()
	stop := c.live.stop
	c.live.mu.Unlock()

	// The host decides, run by run, whether this user stops it. Only a run
	// it accepted the request for counts as stopped.
	var failed error
	open := c.live.in(at)
	halted := 0
	for _, id := range open {
		if stop == nil {
			continue
		}
		err := stop(ctx, id, s.User)
		if errors.Is(err, ErrStopRefused) || errors.Is(err, ErrNothingToStop) {
			continue
		}
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		c.live.settle(id)
		halted++
	}
	if failed != nil {
		return failed
	}

	if halted > 0 {
		_, err := c.cfg.API.PostMessage(ctx, transport.Message{
			Workspace: at.workspace, Channel: at.channel, ThreadTS: at.thread,
			Text: "Stopped by <@" + s.User + ">.",
		})
		if err := c.refused(err, "stop confirmation", s.Session, ""); err != nil {
			return err
		}
	}
	// The status moves off processing when a run was stopped. A press that
	// stopped none of the session's runs leaves it as it is: they are still
	// working. With no run known (a second press, or after a restart) the
	// status is settled for someone the client acts for, and for anyone
	// where the host gave no Sender.
	switch {
	case !c.cfg.Sessions:
		return nil
	case halted > 0:
	case len(open) > 0:
		return nil
	case c.cfg.Sender != nil && !c.cfg.Sender(at.workspace, s.User):
		return nil
	}
	err := c.cfg.API.(transport.AgentAPI).SetStatus(ctx, Session{
		Workspace: at.workspace, Channel: at.channel, ThreadTS: at.thread, Status: StatusActive,
	})
	return c.refused(err, "session status", s.Session, "")
}
