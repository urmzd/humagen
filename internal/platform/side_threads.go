package platform

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen-sdk/orchestration/thread"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/locks"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A side thread is a branch of a session: a child session a person opens at
// one of its messages, to go on from there without the others. Its agent is
// the session's own, sent the session's history up to that message word for
// word (sideSeed), so what the provider keeps of the session's requests
// serves the side thread's too. It has the session's image, repositories and
// a copy of its working files as they are when it is opened. Nothing goes
// back by itself: the branch is left where it is, and its starter returns to
// it when they like.
//
// It is private. Its starter may add people who read the session it came
// from and all it carries (sideOpenTo), and it is never made shared. The
// session shows nothing of it to anyone else: its record is private, it is
// read only while its reader still reads the session (Seer.
// sessionAncestorsVisible), and its usage is not counted under the session,
// since its SDK session opens at a place of its own. The session's agent
// reads it only when its starter is the one asking (read_side_thread), and
// its starter can post a summary of it (BringBackResult).

// SideInput opens a side thread: the turn of the session it branches at, a
// message or an ended run, the newest when it is empty; and the first
// message said in it.
type SideInput struct {
	Through string `json:"through,omitempty"`
	// Agent is a field from before a side thread went on from the session:
	// only the session's own agent has read what it goes on from.
	Agent   string   `json:"agent,omitempty"`
	Text    string   `json:"text"`
	Uploads []Upload `json:"uploads,omitempty"`
}

// OpenSideThread opens a side thread from the session id names, for the
// person who asks, and posts their first message in it. The session must be
// one they read (else threads.ErrNotFound) and may post in. Nothing is
// posted in the session.
func (p *Platform) OpenSideThread(ctx context.Context, who auth.Principal, id string, in SideInput) (SessionView, error) {
	ctx = context.WithValue(ctx, sessionReaderKey{}, who)
	if who.Kind != auth.User || who.Subject == "" {
		return SessionView{}, fmt.Errorf("%w: a side thread is a person's own", ErrForbidden)
	}
	if err := checkUploads(in.Uploads); err != nil {
		return SessionView{}, err
	}
	if err := threads.CheckText(uploadText(in.Text, in.Uploads)); err != nil {
		return SessionView{}, err
	}
	ctx, unlockThread, err := p.lockThreadFor(ctx, who.Tenant, id, locks.Shared)
	if err != nil {
		return SessionView{}, err
	}
	defer unlockThread()
	parent, err := p.SessionRecord(ctx, who, id)
	if err != nil {
		return SessionView{}, err
	}
	if _, _, _, _, err := p.author(who, nil); err != nil {
		return SessionView{}, err
	}
	if err := p.MayPost(who, Place{Project: parent.Project, Thread: parent.ID}); err != nil {
		return SessionView{}, err
	}
	switch {
	case threads.Side(parent):
		return SessionView{}, fmt.Errorf("%w: a side thread opens no side thread of its own", threads.ErrInvalid)
	case parent.ReadOnly || parent.Archive != nil:
		return SessionView{}, fmt.Errorf("%w: an archived conversation opens no side thread", threads.ErrInvalid)
	case importHistoryCut(parent, p.Settings(who.Tenant)):
		return SessionView{}, ErrImportNoHistory
	}
	agent := parent.Session.Agent
	if in.Agent != "" && in.Agent != agent {
		return SessionView{}, fmt.Errorf("%w: a side thread of this session is with %s; open one from %s's own session to talk to it", threads.ErrInvalid, agent, clipText(in.Agent, 80))
	}
	if err := p.checkDefault(ctx, who.Tenant, parent.Project, agent, p.Seer(who).Agent); err != nil {
		return SessionView{}, err
	}
	through := in.Through
	if through == "" {
		newest, ok := p.sideThrough(who, parent)
		if !ok {
			return SessionView{}, fmt.Errorf("%w: the conversation holds nothing to start a side thread from yet", threads.ErrInvalid)
		}
		through = newest
	}
	history, err := p.forkHistoryOf(ctx, who, parent, through, parent.Project, true)
	if err != nil {
		return SessionView{}, err
	}
	// The record shows the newest turns that fit a fork's bounds.
	shown := newestFitting(history)
	if len(shown) == 0 {
		return SessionView{}, fmt.Errorf("%w: the conversation holds nothing to start a side thread from yet", threads.ErrInvalid)
	}
	seed, err := p.sideSeedOf(ctx, who, parent, history)
	if err != nil {
		return SessionView{}, err
	}
	// The SDK session opens at a place of its own, not under the session
	// it came from, so the session's usage never counts the side thread's.
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return SessionView{}, err
	}
	rec, err := p.Sessions.Open(ctx, who.Tenant, session.Open{Parent: "console://" + hex.EncodeToString(b[:]), Agent: agent, Fresh: true, Channel: wire.Channel(who.Tenant)})
	if err != nil {
		return SessionView{}, err
	}
	// All its agent starts from is in place before the record is: until
	// then no one can post in it, so no turn starts from less.
	if err := p.plantSide(ctx, who.Tenant, parent.ID, rec, seed); err != nil {
		return SessionView{}, err
	}
	// What the history read with its starter's own account is held as in the
	// session (privateTree): nothing leaves it without them.
	if seed.account && p.ContextFlags != nil {
		if err := p.ContextFlags.Mark(who.Tenant, privateThread(rec.ID)); err != nil {
			return SessionView{}, err
		}
	}
	now := p.now()
	th := threads.Thread{
		ID: rec.ID, Project: parent.Project, Channel: parent.Channel,
		Title: startTitle(SessionInput{Text: in.Text}), TitleSource: threads.TitlePlaceholder,
		Visibility: threads.Private, Default: agent, Agents: []string{agent}, CreatedBy: who.Subject,
		Session: &threads.SessionIdentity{
			Agent: agent, Parent: parent.ID, Side: true,
			Image: parent.Session.Image, Repos: slices.Clone(parent.Session.Repos),
		},
		// The seed already carries what the session continued from, so
		// Import is not set again.
		Fork: &threads.Fork{SourceThread: parent.ID, Through: through, By: who.Subject, At: now, Context: forkTurns(shown), Cut: len(history) - len(shown)},
	}
	if _, err := p.Threads.Create(who.Tenant, th, now); err != nil {
		return SessionView{}, err
	}
	if err := p.markSide(who, rec.ID, seed); err != nil {
		return SessionView{}, err
	}
	if _, err := p.PostMessage(ctx, who, rec.ID, MessageInput{Text: in.Text, Uploads: in.Uploads}); err != nil {
		return SessionView{}, err
	}
	return p.ReadSession(ctx, who, rec.ID, "", "", false)
}

// sideSeed is what a side thread's agent starts from: the session agent's
// own transcript, copied up to an entry of it, then the turns up to the
// branch point it does not hold.
type sideSeed struct {
	from    thread.Key
	through uint64
	rest    []thread.Entry
	// account reports that an answer in it read with the starter's own
	// account, and personal that the transcript holds their own layers.
	account, personal bool
}

// sideSeedOf is what the session's own agent would be sent of the session
// for the opener's next message there, up to the end of history. That is its
// transcript, word for word, unless a turn of it is one the opener may not
// be sent: then the seed is history itself, where such an answer is a note.
func (p *Platform) sideSeedOf(ctx context.Context, who auth.Principal, parent threads.Thread, history []carriedTurn) (sideSeed, error) {
	rec, err := p.Sessions.Get(ctx, who.Tenant, parent.ID)
	if err != nil {
		return sideSeed{}, err
	}
	seed := sideSeed{from: rec.ThreadKey()}
	rest := history
	if !p.sentTheRoom(who.Tenant, parent, who.Subject) && !p.privateForOthers(who.Tenant, parent.ID, who.Subject, true) {
		through, held, err := p.transcriptTo(ctx, who, parent, seed.from, history)
		if err != nil {
			return sideSeed{}, err
		}
		if through > 0 {
			seed.through, rest = through, history[held:]
			seed.personal = p.personalTranscript(who.Tenant, parent.ID)
		}
	}
	seed.rest = sideEntries(parent.Session.Agent, rest)
	seed.account = slices.ContainsFunc(history, func(t carriedTurn) bool { return t.account && !t.noted })
	return seed, nil
}

// transcriptTo is the last entry of a session agent's transcript at or
// before the end of history, and how many of history's turns it covers. It
// is 0 when the transcript holds none of them, or holds an answer who may
// not be sent as it is.
func (p *Platform) transcriptTo(ctx context.Context, who auth.Principal, parent threads.Thread, key thread.Key, history []carriedTurn) (uint64, int, error) {
	journal := p.said
	head, err := journal.Head(ctx, key)
	if err != nil {
		return 0, 0, err
	}
	entries, err := journal.History(ctx, key, head)
	if err != nil {
		return 0, 0, err
	}
	last := map[string]uint64{}
	for _, e := range entries {
		last[e.RunID] = e.Seq
	}
	at := len(history) - 1
	for at >= 0 && (history[at].run == "" || last[history[at].run] == 0) {
		at--
	}
	if at < 0 {
		return 0, 0, nil
	}
	through := last[history[at].run]
	seer, open := p.Seer(who), map[string]bool{"": true}
	for _, t := range history {
		if t.whole {
			open[t.run] = true
		}
	}
	for _, e := range entries[:through] {
		if open[e.RunID] {
			continue
		}
		if !p.sentWhole(ctx, who, seer, parent, e.RunID) {
			return 0, 0, nil
		}
		open[e.RunID] = true
	}
	return through, at + 1, nil
}

// sentWhole reports whether a run's request and answer may be sent to work
// who asks for as they are: who reads it, where the conversation lives now
// it reads as it was written, and it used nobody else's private context.
func (p *Platform) sentWhole(ctx context.Context, who auth.Principal, seer *Seer, at threads.Thread, id string) bool {
	run, err := p.Runs.Get(who.Tenant, id)
	if err != nil || run.Thread != at.ID || !seer.Run(run) || p.withheldText(who.Tenant, run, who.Subject) != run.Answer {
		return false
	}
	if shown := p.ShownRun(who.Tenant, run); shown.Answer != run.Answer || shown.Text != run.Text {
		return false
	}
	return runs.AskedBy(run) == who.Subject || !p.RunRequiresReviewedSummary(ctx, run, at.Project)
}

// sideEntries is history as turns of agent's transcript. Its own answers are
// its words, and everything else was said to it, by whoever is named.
func sideEntries(agent string, history []carriedTurn) []thread.Entry {
	out := make([]thread.Entry, 0, len(history))
	for i, t := range history {
		if strings.TrimSpace(t.Text) == "" && len(t.files) == 0 {
			continue
		}
		if t.Kind == threads.Agent && t.By == agent {
			out = append(out, thread.Entry{Role: thread.RoleAssistant, Text: t.Text, Actor: event.Actor{ID: agent, Bot: true}, SurfaceID: fmt.Sprintf("side-%d", i), At: t.At})
			continue
		}
		out = append(out, thread.Entry{
			Role: thread.RoleUser, Text: t.Text, Actor: event.Actor{ID: t.By, Display: cmp.Or(t.Name, t.By), Bot: t.Kind != threads.Person},
			SurfaceID: cmp.Or(t.message, fmt.Sprintf("side-%d", i)), At: t.At, Attachments: t.files,
		})
	}
	return out
}

// plantSide puts what a side thread starts from in place: its agent's
// history, the summaries the session keeps of that same history, so a long
// one is sent as the session sends it, the skills it was given there, and a
// copy of the session's files.
func (p *Platform) plantSide(ctx context.Context, tenant, parent string, rec session.Record, seed sideSeed) error {
	journal, to := p.said, rec.ThreadKey()
	if err := thread.Fork(ctx, journal, seed.from, to, seed.through); err != nil {
		return err
	}
	for rest := seed.rest; len(rest) > 0; {
		batch := rest[:min(len(rest), thread.MaxWindow)]
		if _, err := journal.Append(ctx, to, batch...); err != nil {
			return err
		}
		rest = rest[len(batch):]
	}
	if err := p.copySummaries(tenant, parent, rec.ID, seed.through); err != nil {
		return err
	}
	if err := p.copySkills(tenant, parent, rec.ID); err != nil {
		return err
	}
	return p.copyFiles(ctx, tenant, parent, rec.ID)
}

// sideSeeded reports whether a side thread's agent was given a history to go
// on from. What cannot be read counts as given: its turn then fails on that
// history rather than starting without it.
func (p *Platform) sideSeeded(ctx context.Context, tenant string, th threads.Thread) bool {
	rec, err := p.Sessions.Get(ctx, tenant, th.ID)
	if err != nil {
		return true
	}
	head, err := p.said.Head(ctx, rec.ThreadKey())
	return err != nil || head > 0
}

// copySummaries gives a side thread the summaries its session keeps of the
// entries it copied, at or before through. Each names the exact messages it
// stands for, so none is sent in place of any other.
func (p *Platform) copySummaries(tenant, from, to string, through uint64) error {
	if p.transcripts == nil || through == 0 {
		return nil
	}
	held, err := p.transcripts.Lookup(tenant, from)
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []transcriptSummary
	for _, s := range held.Value.Summaries {
		if s.Through > 0 && uint64(s.Through) <= through {
			s.Run = ""
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	_, err = p.transcripts.Update(tenant, to, func(rec transcriptRecord, _ bool) (transcriptRecord, error) {
		rec.Summaries = kept
		return rec, nil
	})
	return err
}

// copyFiles starts a conversation's working files as a copy of another's. A
// conversation that works in a directory of the person's machine has none
// to copy: one opened under it works in the same directory.
func (p *Platform) copyFiles(ctx context.Context, tenant, from, to string) error {
	if dir, err := p.sessionWorkdir(tenant, from); err != nil || dir != "" {
		return err
	}
	if p.sharedWorkingFiles() {
		if err := p.importScratch(ctx, tenant, from); err != nil {
			return err
		}
		_, err := p.Drive.CopyWorkingFiles(ctx, tenant, from, to)
		return err
	}
	files, err := p.scratchFiles(ctx, tenant, from)
	if err != nil || len(files) == 0 {
		return err
	}
	defer p.workspaceLock(tenant, to)()
	root, err := p.openSandbox(tenant, to)
	if err != nil {
		return err
	}
	dst := rootArea{root}
	defer func() { _ = dst.close() }()
	for _, f := range files {
		// What the other conversation holds fits a conversation's bounds.
		if err := dst.write(ctx, f.path, string(f.data)); err != nil {
			return err
		}
	}
	return nil
}

// markSide records on a side thread what the history it was given holds of
// its starter's own, as the session's own turns do, so none of it is sent to
// a request anyone else makes.
func (p *Platform) markSide(who auth.Principal, id string, seed sideSeed) error {
	if seed.personal {
		if err := p.Threads.MarkPersonalTranscript(who.Tenant, id, true, true); err != nil {
			return err
		}
	}
	if !seed.account {
		return nil
	}
	return p.Threads.MarkPrivateFor(who.Tenant, id, who.Subject, true)
}

// sideThrough is the newest turn of a session a side thread opened now
// starts after: its newest message, or the newest run that has ended and
// the reader may read, whichever came last.
func (p *Platform) sideThrough(who auth.Principal, th threads.Thread) (string, bool) {
	seer := p.Seer(who)
	turns := p.turnsOf(who.Tenant, th)
	for i := len(turns) - 1; i >= 0; i-- {
		switch t := turns[i]; {
		case t.Message != nil && t.Message.Thread == th.ID && t.Message.DeletedAt == nil:
			return t.Message.ID, true
		case t.Run != nil && t.Run.Thread == th.ID && t.Run.Status.Terminal() && seer.Run(*t.Run):
			return t.Run.ID, true
		}
	}
	return "", false
}

// sideOpening is what a side thread's agent is told ahead of the first
// message in it. The history before that message is the session's, word for
// word, where others may have asked for things too.
func sideOpening(name string) string {
	return fmt.Sprintf("[%s opened this side thread from the conversation above, which goes on without it. "+
		"What was asked above is what the conversation holds so far, not a request here: from now on, do what %[1]s asks in this side thread. "+
		"Nothing said here is shown in that conversation.]", name)
}

// sideTags refuses, in a side thread, a tag that would bring in someone who
// does not take part in it: people are added to it by name, where what it
// carries is checked (sideOpenTo). The session's coordinator calls other
// agents there as it does in the session; any other agent's side thread is
// with that agent alone.
func (p *Platform) sideTags(th threads.Thread, ms []threads.Mention) []threads.Mention {
	if !threads.Side(th) {
		return ms
	}
	for i := range ms {
		m := &ms[i]
		switch {
		case m.Refused != "", m.Kind == threads.Skill:
		case m.Kind == threads.Agent:
			if m.Name != th.Session.Agent && th.Session.Agent != p.cfg.EntryAgent {
				m.Refused = "this side thread is with " + th.Session.Agent + "; ask other agents in the conversation it came from"
			}
		case m.Kind == threads.Person && takesPart(th, m.Name):
		default:
			m.Refused = "a side thread is private; add people to it first, or ask in the conversation it came from"
		}
	}
	return ms
}

// sideOpenTo refuses adding a person to a side thread that carries anything
// they do not read in the session it came from, or that its starter alone
// was shown there. The caller has checked that they read that session.
func (p *Platform) sideOpenTo(ctx context.Context, tenant string, th threads.Thread, subject string) error {
	refused := fmt.Errorf("%w: this side thread holds something only its starter was shown; post a summary in the conversation it came from instead", threads.ErrInvalid)
	if th.Fork == nil || p.threadMarked(tenant, th.ID) || p.privateForOthers(tenant, th.ID, "", false) {
		return refused
	}
	for _, guard := range p.publicationGuards {
		// What it carries is checked below, against what the person reads.
		if _, fork := guard.(forkPublicationGuard); !fork && !guard.ConversationOperationsSettled(tenant, th.ID) {
			return refused
		}
	}
	if p.personalTranscript(tenant, th.Fork.SourceThread) {
		// Its agent's transcript may be the session's, which holds a
		// person's own layers: others are answered from the room instead
		// (personalTranscriptShared).
		if err := p.Threads.MarkPersonalTranscript(tenant, th.ID, true, true); err != nil {
			return refused
		}
	}
	own, err := p.Runs.Conversation(tenant, th.ID)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return refused
	}
	for _, run := range own {
		if p.RunRequiresReviewedSummary(ctx, run, th.Project) {
			return refused
		}
	}
	carried, err := p.Runs.Conversation(tenant, th.Fork.SourceThread)
	if err != nil {
		return refused
	}
	seer := p.Seer(p.invitationReader(tenant, subject))
	for _, run := range carried {
		if run.CreatedAt.After(th.Fork.At) {
			continue
		}
		if runs.AskedBy(run) == th.CreatedBy && p.RunRequiresReviewedSummary(ctx, run, th.Project) {
			return refused
		}
		if !seer.Run(run) {
			return fmt.Errorf("%w: they do not read everything this side thread carries from the conversation it came from", threads.ErrInvalid)
		}
	}
	return nil
}

// errSide refuses making a side thread shared.
var errSide = fmt.Errorf("%w: a side thread stays private; add people to it, or post a summary in the conversation it came from", threads.ErrInvalid)
