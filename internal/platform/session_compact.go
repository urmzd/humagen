package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// Compacting a session because a person asked.
//
// A session holds two things that fill a context: its transcript, which
// every turn is sent, and the steps of the turn that is working, which end
// with it. So one request does whichever is there to do:
//
//   - A turn that is working is asked through the runtime, and summarizes
//     its older steps before its next model call.
//   - The request is also kept with the session. If no turn has compacted by
//     then, the next one to start summarizes the transcript before it
//     answers (compactTranscript), and the request is settled.
//
// A session that was handed off has no transcript its next turn is sent: that
// turn is sent the room, already shortened to the history limit
// (askSummarized). There only a working turn has anything to compact.
//
// Nothing is run for the request alone: the summary is written by the
// session's own agent, as part of a run a person asked for, on that run's
// usage and under its limits. What happened is on the run
// (runs.Compaction), and the session marks it there.

// ErrCompact is a session that cannot be compacted now. Its message says why.
var ErrCompact = errors.New("platform: the session cannot be compacted")

// Where a session's compaction on request stands (SessionCompaction.Status).
const (
	// CompactReady is a session a person may ask to compact.
	CompactReady = "ready"
	// CompactShort is a session with nothing in it now that is worth a
	// summary.
	CompactShort = "short"
	// CompactWorking is a session asked for, with a turn at work that
	// compacts before its next model call.
	CompactWorking = "working"
	// CompactNext is a session asked for, with none at work: the next turn
	// compacts it before it answers.
	CompactNext = "next"
)

// workingContextWorthAsking is the least, in tokens, a working turn's
// context holds before a person can ask for it to be compacted. Much of a
// small one is the agent's prompt and tools, which stay.
const workingContextWorthAsking = 4 * minAskedTranscript

// SessionCompaction says whether a session can be compacted now, or that it
// has been asked for, by whom and when.
type SessionCompaction struct {
	Status string `json:"status"`
	// By is what the person who asked is called.
	By string    `json:"by,omitempty"`
	At time.Time `json:"at,omitzero"`
}

// compactAsk is a person's request to compact a session, kept with its
// summaries until a turn settles it.
type compactAsk struct {
	By string    `json:"by,omitempty"`
	At time.Time `json:"at"`
}

// settle is r without the request done, unless it holds a later one.
func (r transcriptRecord) settle(done *compactAsk) transcriptRecord {
	if done != nil && r.Asked != nil && !r.Asked.At.After(done.At) {
		r.Asked = nil
	}
	return r
}

// left estimates, from the turns on it, the tokens of a session's transcript
// that no summary stands for yet. What people posted that started no run is not
// counted, so it is never more than a turn will find.
func (r transcriptRecord) left(own []runs.Run) int {
	n := 0
	if len(r.Summaries) > 0 {
		newest := r.Summaries[len(r.Summaries)-1]
		if i := slices.IndexFunc(own, func(run runs.Run) bool { return run.ID == newest.Run }); i >= 0 {
			own, n = own[i:], newest.Left
		}
	}
	for _, run := range own {
		n += messageTokens(native.Message{Text: run.Text}) + messageTokens(native.Message{Text: run.Answer})
	}
	return n
}

// CompactSession asks for a session's older messages to be summarized. It
// takes who may post there, as the next message would. Asking again while a
// request stands changes nothing.
func (p *Platform) CompactSession(ctx context.Context, who auth.Principal, id string) (SessionCompaction, error) {
	th, err := p.SessionRecord(ctx, who, id)
	if err != nil {
		return SessionCompaction{}, err
	}
	if err := p.MayPost(who, Place{Project: th.Project, Thread: id}); err != nil {
		return SessionCompaction{}, err
	}
	turns, err := p.Runs.Conversation(who.Tenant, id)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return SessionCompaction{}, err
	}
	now, err := p.sessionCompaction(who, th, turns)
	switch {
	case err != nil:
		return SessionCompaction{}, err
	case now == nil:
		return SessionCompaction{}, fmt.Errorf("%w: this session is not compacted on request", ErrCompact)
	case now.Status == CompactShort:
		return SessionCompaction{}, fmt.Errorf("%w: there is nothing in this session to compact now", ErrCompact)
	}
	// Kept before any turn is asked, so the one that compacts finds it.
	ask := compactAsk{By: p.NameOf(who.Tenant, who.Subject), At: p.now().UTC()}
	if now.Status == CompactReady {
		if _, err := p.transcripts.Update(who.Tenant, id, func(rec transcriptRecord, _ bool) (transcriptRecord, error) {
			rec.Asked = &ask
			return rec, nil
		}); err != nil {
			return SessionCompaction{}, fmt.Errorf("platform: ask to compact session %s: %w", id, err)
		}
		p.log.Info("platform: session asked to compact", "tenant", who.Tenant, "session", id, "by", who.Subject)
		now.By, now.At = ask.By, ask.At
	}
	now.Status = CompactNext
	for _, run := range turns {
		if !turnWorking(run) {
			continue
		}
		if err := p.rt.Compact(ctx, runtime.CompactRequest{Tenant: who.Tenant, RunID: run.ID, By: now.By}); err != nil {
			// The request is kept, so the next turn compacts all the same.
			p.log.Warn("platform: a working run could not be asked to compact", "tenant", who.Tenant, "run", run.ID, "error", err)
			continue
		}
		now.Status = CompactWorking
	}
	return *now, nil
}

// sessionCompaction is where a session's compaction on request stands for
// who, from its turns. It is nil where the session is not compacted on
// request, or who may not ask: a conversation that is no session, one nobody
// can post in, a reader who may not post, and a deployment that keeps no
// summaries (compactTranscript).
func (p *Platform) sessionCompaction(who auth.Principal, th threads.Thread, turns []runs.Run) (*SessionCompaction, error) {
	if p.transcripts == nil || p.cfg.ProtectedChat != nil || p.cfg.Runtime != nil ||
		th.Session == nil || th.ReadOnly || th.Archive != nil || !who.Can(auth.RunsWrite) ||
		p.MayPost(who, Place{Project: th.Project, Thread: th.ID}) != nil {
		return nil, nil
	}
	item, err := p.transcripts.Lookup(who.Tenant, th.ID)
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return nil, fmt.Errorf("platform: read the summary of session %s: %w", th.ID, err)
	}
	rec := item.Value
	next := th.Handoffs == 0 && !p.personalTranscriptShared(who.Tenant, th, who.Subject) &&
		rec.left(transcriptRuns(th.ID, turns)) >= minAskedTranscript
	if rec.Asked != nil {
		now := SessionCompaction{Status: CompactNext, By: rec.Asked.By, At: rec.Asked.At}
		if slices.ContainsFunc(turns, func(run runs.Run) bool { return turnWorking(run) && !run.CreatedAt.After(now.At) }) {
			now.Status = CompactWorking
			return &now, nil
		}
		if next {
			return &now, nil
		}
		// What was asked of a turn that has ended is done or past doing.
	}
	if next || slices.ContainsFunc(turns, func(run runs.Run) bool {
		return turnWorking(run) && run.Usage != nil && run.Usage.Context != nil && run.Usage.Context.Tokens >= workingContextWorthAsking
	}) {
		return &SessionCompaction{Status: CompactReady}, nil
	}
	return &SessionCompaction{Status: CompactShort}, nil
}

// transcriptRuns are the turns on a session's own transcript, which is its
// first agent's: another agent answering there keeps none.
func transcriptRuns(id string, turns []runs.Run) []runs.Run {
	return slices.DeleteFunc(slices.Clone(turns), func(run runs.Run) bool {
		return wire.Meta(run.Tag())[wire.MetaSession] != id
	})
}

// turnWorking says a run has a turn that may still call a model.
func turnWorking(run runs.Run) bool {
	return run.Status == runs.Running && !run.Stopping && !run.Finishing
}

// AwaitCompaction waits up to d for a compaction to be on its run's record,
// for a reader that heard of it as it was published.
func (p *Platform) AwaitCompaction(ctx context.Context, e event.Envelope, d time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	tick := time.NewTicker(runRecordPoll)
	defer tick.Stop()
	for {
		run, err := p.Runs.Get(e.Tenant, e.Run)
		if err != nil || slices.ContainsFunc(run.Compactions, func(c runs.Compaction) bool { return c.At.Equal(e.Time) }) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// observeCompaction keeps a compaction on its run, for the session to mark,
// and settles the request a working turn answered.
func (p *Platform) observeCompaction(e event.Envelope) {
	run, ok := p.Runs.ObserveCompaction(e)
	if !ok || p.transcripts == nil || run.Thread == "" || run.Parent != "" {
		// A run another called has a context of its own, not the session's.
		return
	}
	if c, ok := e.Data.(event.Compaction); !ok || c.Trigger != native.TriggerRequested {
		return
	}
	item, err := p.transcripts.Lookup(e.Tenant, run.Thread)
	if err == nil && item.Value.Asked == nil || errors.Is(err, state.ErrNotFound) {
		return
	}
	if err == nil {
		_, err = p.transcripts.Update(e.Tenant, run.Thread, func(rec transcriptRecord, _ bool) (transcriptRecord, error) {
			return rec.settle(&compactAsk{At: e.Time}), nil
		})
	}
	if err != nil {
		p.log.Warn("platform: a request to compact stands after it was done, so the next turn compacts again", "tenant", e.Tenant, "session", run.Thread, "error", err)
	}
}
