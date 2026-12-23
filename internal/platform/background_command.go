package platform

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/background"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// Background commands: a shell command that runs on without its turn.
//
// A command starts in its turn's sandbox. Moved to the background, by the
// agent or a person, it takes that sandbox with it: the turn gets a fresh one
// with the files as they were, and the command is recorded
// (pkg/background, Command). From then on the leader alone looks after it
// (watchCommands): it reads its output, decides when it must end, saves its
// files and destroys its sandbox. When this process stops, the next leader
// takes the same sandbox up by its id, so commands run through a release.
//
// A command ends with its session or is detached from it. Detached decides
// only that: every command, detached or not, is ended when
//
//   - it finishes, or its sandbox dies;
//   - a person or an agent stops it;
//   - its time is up;
//   - it is stuck: no output and no processor time for as long as the
//     workspace lets a command be quiet (limits.background_quiet_minutes),
//     unless it was started as one that waits;
//   - its person may no longer start work there;
//   - its session is deleted.
//
// One attached to its session ends also when the session is archived, when a
// person stops the turn that started it, and, if it only waits, when that
// turn is over. Whatever ends it, its sandbox goes with everything still
// running in it, and only then does its record read as ended. Its person is
// told, unless they or an agent stopped it.
const (
	commandWatchEvery = 3 * time.Second
	// commandKeep is how long a sandbox outlives a leader that is gone.
	commandKeep     = 30 * time.Minute
	commandKeepEach = 5 * time.Minute
	// commandMoveEvery is how often a running command looks for a person's
	// request to move it.
	commandMoveEvery = time.Second
	commandStep      = 2 * time.Minute
	// commandWatchers bounds the commands looked at at once.
	commandWatchers = 16
)

// commandMove asks a running command to move to the background.
type commandMove struct {
	By       string              `json:"by"`
	Lifetime background.Lifetime `json:"lifetime"`
	At       time.Time           `json:"at"`
}

// liveMoveKey is where a request to move a running command is kept, beside
// its live output and apart from every session's.
func liveMoveKey(run, call string) string { return "move/" + run + "/" + call }

// MoveCommand asks for a command an agent is running now, in a session who
// may post in, to go on in the background. Its worker moves it within a
// moment; a command that ends first is left as it ended.
func (p *Platform) MoveCommand(who auth.Principal, session, run, id string, lifetime background.Lifetime) error {
	if lifetime != background.WithSession && lifetime != background.Detached {
		return fmt.Errorf("%w: a command ends with its session or is detached", background.ErrInvalid)
	}
	if _, ok := p.commandLeaser(); !ok {
		return fmt.Errorf("%w: this sandbox runs no background commands", ErrUnisolated)
	}
	live, err := p.LiveCommands(who, session)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(live, func(c LiveCommand) bool { return c.Run == run && c.ID == id && c.Movable }) {
		return fmt.Errorf("%w: no such running command", background.ErrNotFound)
	}
	r, err := p.Runs.Get(who.Tenant, run)
	if err != nil {
		return err
	}
	if err := p.MayStop(who, r); err != nil {
		return err
	}
	op, err := recordOp(who.Tenant, liveMoveKey(run, id), commandMove{By: who.Subject, Lifetime: lifetime, At: p.now()}, 0)
	if err != nil {
		return err
	}
	return p.liveOutputs().write(op)
}

// SetCommandLifetime changes whether one of a person's background commands
// ends with its session.
func (p *Platform) SetCommandLifetime(who auth.Principal, id string, l background.Lifetime) (BackgroundView, error) {
	it, err := p.Background.Get(who.Tenant, id)
	if err != nil || it.Owner != who.Subject || it.Process == nil {
		return BackgroundView{}, fmt.Errorf("%w: %q", background.ErrNotFound, id)
	}
	if it.State != background.Active {
		return viewOf(it), nil
	}
	it, err = p.Background.SetLifetime(who.Tenant, id, l)
	return viewOf(it), err
}

// commandFiles is background.Process.Files: what to save against.
type commandFiles struct {
	Copy *drive.WorkingCopy `json:"copy,omitempty"`
	// Scratch is the hash of each file, for files kept on this host. Empty is
	// a turn that had none, which is not the same as nil.
	Scratch map[string][]byte `json:"scratch"`
}

// turnFiles is what a turn's sandbox holds that is saved from this process.
type turnFiles struct {
	// scratch is nil where the working files are shared
	// (isolatedWorkingFiles).
	scratch *runFiles
	memory  *runMemory
}

// commandStartOf reads how the agent asked for a command.
func commandStartOf(line string, args map[string]any) (commandStart, error) {
	s := commandStart{line: line, waits: arg(args, "waits") == "true"}
	switch l := background.Lifetime(strings.TrimSpace(arg(args, "background"))); l {
	case "":
		return s, nil
	case background.WithSession, background.Detached:
		s.now, s.lifetime = true, l
		return s, nil
	default:
		return s, fmt.Errorf("%w: background is \"session\" or \"detached\"", ErrSandbox)
	}
}

// movedCommand is what the agent is told of a command that runs on.
func movedCommand(it background.Item, out *tail) string {
	ends := "It ends with this session."
	if it.Process.Lifetime == background.Detached {
		ends = "It runs on when this session is put away."
	}
	text := fmt.Sprintf("Running in the background as %s until %s at the latest. %s The person is told how it ends; background_list shows it and background_stop stops it. Files it changes are saved when it ends, and you go on in a fresh sandbox.",
		it.ID, it.Until.UTC().Format(time.RFC3339), ends)
	if s := out.String(); s != "" {
		text += "\nIts output so far:\n" + s
	}
	return text
}

func (p *Platform) commandLeaser() (CommandLeaser, bool) {
	l, ok := p.cfg.Sandbox.Leaser.(CommandLeaser)
	return l, ok && p.streamsOutput()
}

// commandStart is how the agent asked for a command.
type commandStart struct {
	line string
	// now moves it to the background once it runs.
	now      bool
	lifetime background.Lifetime
	waits    bool
}

// errNoProcess says the command cannot be followed apart from its turn, so
// it is run as part of it.
var errNoProcess = errors.New("platform: the sandbox runs no command on its own")

// runShell runs cmd in the turn's sandbox. It returns the item the command
// became when it moved to the background.
func (p *Platform) runShell(ctx context.Context, req runtime.Request, claim *isolation.Run, inst isolation.Instance, files *isolatedWorkingFiles,
	cmd isolation.Command, start commandStart, out *tail, move func(context.Context) (commandMove, bool)) (isolation.ExitStatus, *background.Item, error) {
	if _, ok := p.commandLeaser(); !ok {
		return isolation.ExitStatus{}, nil, errNoProcess
	}
	in := poolleaser.Execer(inst)
	pr, err := isolate.Spawn(ctx, in, isolate.NewProcessID(), isolate.Command{Argv: cmd.Argv, Env: cmd.Env, Dir: cmd.Dir})
	if errors.Is(err, isolate.ErrUnsupported) {
		return isolation.ExitStatus{}, nil, errNoProcess
	}
	if err != nil {
		return isolation.ExitStatus{}, nil, err
	}
	stop := func() {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := pr.Stop(sctx); err != nil {
			p.log.Warn("platform: a command could not be stopped; it ends with its sandbox", "run", req.RunID, "error", err)
		}
	}
	if start.now {
		it, err := p.moveCommand(ctx, req, claim, inst, files, pr, start, 0, out)
		if err != nil {
			stop()
		}
		return isolation.ExitStatus{}, it, err
	}

	fctx, cancel := context.WithTimeout(ctx, cmd.Timeout)
	defer cancel()
	var offset int64
	for {
		// Follow until it ends or a person asks to move it.
		look, unlook := context.WithCancel(fctx)
		var asked commandMove
		var moving bool
		var wg sync.WaitGroup
		wg.Go(func() {
			tick := time.NewTicker(commandMoveEvery)
			defer tick.Stop()
			for {
				select {
				case <-look.Done():
					return
				case <-tick.C:
					if asked, moving = move(look); moving {
						unlook()
						return
					}
				}
			}
		})
		st, at, err := pr.Follow(look, offset, out)
		unlook()
		wg.Wait()
		offset = at
		switch {
		case err == nil:
			return isolation.ExitStatus{Code: st.Code}, nil, nil
		case fctx.Err() != nil:
			stop()
			if ctx.Err() != nil {
				return isolation.ExitStatus{}, nil, ctx.Err()
			}
			return isolation.ExitStatus{}, nil, fmt.Errorf("%w: after %s", isolate.ErrTimeout, cmd.Timeout)
		case moving:
			s := start
			s.lifetime = asked.Lifetime
			it, err := p.moveCommand(ctx, req, claim, inst, files, pr, s, offset, out)
			if err == nil {
				return isolation.ExitStatus{}, it, nil
			}
			// It stays in its turn, as it was.
			p.log.Info("platform: a command could not move to the background", "run", req.RunID, "error", err)
			move = func(context.Context) (commandMove, bool) { return commandMove{}, false }
		default:
			stop()
			return isolation.ExitStatus{}, nil, err
		}
	}
}

// moveCommand records a running command and gives it its turn's sandbox. The
// caller holds the turn's files. On an error the command is still the turn's.
func (p *Platform) moveCommand(ctx context.Context, req runtime.Request, claim *isolation.Run, inst isolation.Instance, files *isolatedWorkingFiles,
	pr *isolate.Process, start commandStart, offset int64, out *tail) (*background.Item, error) {
	leaser, ok := p.commandLeaser()
	if !ok {
		return nil, errNoProcess
	}
	who, run, th, err := p.backgroundCaller(req)
	if err != nil {
		return nil, err
	}
	if err := p.mayRunCommand(who, th); err != nil {
		return nil, err
	}
	keeper, ok := inst.(poolleaser.Keeper)
	if !ok {
		return nil, errNoProcess
	}
	if err := p.Background.Room(req.Tenant, who.Subject); err != nil {
		return nil, err
	}
	if err := keeper.Keep(ctx, commandKeep); err != nil {
		return nil, fmt.Errorf("keep the command's sandbox: %w", err)
	}
	kept, err := p.leaveFiles(ctx, req, inst, files)
	if err != nil {
		return nil, fmt.Errorf("save the turn's files: %w", err)
	}
	out.mu.Lock()
	raw := out.buf
	cut := out.dropped
	if over := len(raw) - background.MaxCommandOutput; over > 0 {
		raw = raw[over:]
		cut = true
	}
	output, partial := commandText(raw)
	out.mu.Unlock()
	if err := leaser.HandOver(inst); err != nil {
		return nil, err
	}
	it, err := p.Background.CreateCommand(req.Tenant, background.CommandSpec{
		Owner: who.Subject, Agent: req.Agent(), Session: th.ID, Project: th.Project, CreatedBy: run.ID, Line: start.line,
		Process: background.Process{
			Instance: inst.ID(), ID: pr.ID(), Lifetime: cmp.Or(start.lifetime, background.WithSession), Serves: start.waits,
			Hosts: p.commandHosts(req), Files: kept, Offset: offset, Output: output, Partial: partial, Cut: cut,
		},
	}, p.now())
	// The turn's next command gets a sandbox of its own either way: this one
	// is the command's now, or, with no record of it, nobody's.
	if rerr := claim.RetireDeadInstance(ctx, inst.ID()); rerr != nil {
		p.log.Warn("platform: a turn kept a sandbox it gave away", "run", req.RunID, "error", rerr)
	}
	if err != nil {
		if derr := leaser.Drop(context.WithoutCancel(ctx), inst.ID()); derr != nil {
			p.log.Warn("platform: a sandbox could not be destroyed", "instance", inst.ID(), "error", derr)
		}
		return nil, err
	}
	return &it, nil
}

func (p *Platform) commandHosts(req runtime.Request) []string {
	if !p.cfg.Sandbox.Egress {
		return nil
	}
	return egressHosts(req)
}

// mayRunCommand reports whether a person may have a command run on for them
// in a conversation.
func (p *Platform) mayRunCommand(who auth.Principal, th threads.Thread) error {
	if who.Subject == "" || !who.Can(auth.RunsWrite) {
		return fmt.Errorf("%w: a background command needs %s", auth.ErrForbidden, auth.RunsWrite)
	}
	return p.MayPost(who, Place{Project: th.Project, Thread: th.ID})
}

// leaveFiles saves the turn's files as they are now, for the turn, and
// returns them as what the command's own changes are told by.
func (p *Platform) leaveFiles(ctx context.Context, req runtime.Request, inst isolation.Instance, files *isolatedWorkingFiles) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*workingSnapshotTimeout)
	defer cancel()
	v, _ := p.turnFiles.Load(workingRunKey{req.Tenant, req.RunID, req.Attempt})
	left, ok := v.(*turnFiles)
	if ok {
		if err := left.memory.Save(ctx, inst); err != nil {
			return nil, err
		}
	}
	if files != nil {
		target := isolatedWorkingTarget{ctx: ctx, inst: inst}
		if err := files.checkpoint(ctx, inst, true, p.now()); err != nil {
			return nil, err
		}
		// The turn may never need another sandbox, so this is also what
		// it leaves.
		if err := files.stage(ctx, target); err != nil {
			return nil, err
		}
		c, err := files.store.CaptureWorkingCopy(ctx, req.Tenant, files.activity.Thread, target)
		if err != nil {
			return nil, err
		}
		return json.Marshal(commandFiles{Copy: &c})
	}
	if !ok || left.scratch == nil {
		return nil, nil
	}
	if err := left.scratch.Save(ctx, inst); err != nil {
		return nil, err
	}
	sums := map[string][]byte{}
	area := workArea{ws: inst.Files()}
	list, err := area.list(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		if b, err := area.read(ctx, f.Path); err == nil {
			sum := sha256.Sum256(b)
			sums[f.Path] = sum[:]
		}
	}
	return json.Marshal(commandFiles{Scratch: sums})
}

// watchCommands is the leader's loop over background commands.
func (p *Platform) watchCommands(ctx context.Context) error {
	leaser, ok := p.commandLeaser()
	if !ok {
		<-ctx.Done()
		return nil
	}
	tick := time.NewTicker(commandWatchEvery)
	defer tick.Stop()
	kept := map[string]time.Time{}
	var mu sync.Mutex
	for {
		type one struct {
			tenant string
			it     background.Item
		}
		var all []one
		if err := p.Background.Commands(ctx, func(tenant string, it background.Item) { all = append(all, one{tenant, it}) }); err != nil && ctx.Err() == nil {
			p.log.Warn("platform: background commands could not be read; the next pass tries again", "error", err)
		}
		slots := make(chan struct{}, commandWatchers)
		var wg sync.WaitGroup
		standing := map[string]bool{}
		for _, c := range all {
			standing[c.it.Process.Instance] = true
			slots <- struct{}{}
			wg.Go(func() {
				defer func() { <-slots }()
				sctx, cancel := context.WithTimeout(ctx, commandStep)
				defer cancel()
				id := c.it.Process.Instance
				mu.Lock()
				keep := p.now().Sub(kept[id]) >= commandKeepEach
				mu.Unlock()
				if p.checkCommand(sctx, leaser, c.tenant, c.it, keep) && keep {
					mu.Lock()
					kept[id] = p.now()
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		for id := range kept {
			if !standing[id] {
				delete(kept, id)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// commandText keeps at most three bytes for the next read. A poll can
// split a rune even when the command writes only valid UTF-8.
func commandText(data []byte) (string, []byte) {
	start := len(data)
	for start > 0 && len(data)-start < utf8.UTFMax {
		start--
		if utf8.RuneStart(data[start]) {
			if !utf8.FullRune(data[start:]) {
				return strings.ToValidUTF8(string(data[:start]), ""), bytes.Clone(data[start:])
			}
			break
		}
	}
	return strings.ToValidUTF8(string(data), ""), nil
}

func observeOutput(r *background.Process, o isolate.Output, now time.Time) {
	if o.Offset > r.Offset {
		r.Cut = true
		r.Partial = nil
	}
	data := o.Data
	if len(r.Partial) > 0 {
		data = append(r.Partial, data...)
	}
	text, partial := commandText(data)
	r.Output += text
	r.Partial = partial
	r.Offset, r.CPU, r.ActiveAt = o.Next(), o.CPU, now
}

// A child may continue writing after its parent exits. Two rotating
// 16 MiB logs need at most eight full reads and one split read.
func moreCommandOutput(o isolate.Output, polls int) bool {
	const maxReads = (32<<20)/isolate.MaxPoll + 1
	return polls < maxReads && len(o.Data) > 0 && (o.Ended() || len(o.Data) == isolate.MaxPoll)
}

// checkCommand looks at one command once: it reads what is new, decides
// whether it is over, and ends it when it is. It reports whether its sandbox
// was kept for longer.
func (p *Platform) checkCommand(ctx context.Context, leaser CommandLeaser, tenant string, it background.Item, keep bool) bool {
	fail := func(what string, err error) {
		if ctx.Err() == nil && !errors.Is(err, background.ErrBusy) && !errors.Is(err, background.ErrNotFound) {
			p.log.Warn("platform: a background command: "+what+"; the next pass tries again", "tenant", tenant, "command", it.ID, "error", err)
		}
	}
	var lost []string
	if keep {
		var err error
		if lost, err = p.lostHosts(tenant, it); err != nil {
			fail("what it may reach could not be read", err)
			return false
		}
	}
	inst, err := leaser.AdoptFor(ctx, it.Process.Instance, isolation.Request{Tenant: tenant, Run: it.CreatedBy,
		Egress: slices.DeleteFunc(slices.Clone(it.Process.Hosts), func(h string) bool { return slices.Contains(lost, h) })})
	if errors.Is(err, isolate.ErrInstanceDied) {
		p.endCommand(ctx, leaser, nil, tenant, it, background.Failed, "Its sandbox stopped, so what it had not saved is lost.", fail)
		return false
	}
	if err != nil {
		fail("its sandbox could not be reached", err)
		return false
	}
	pr, err := isolate.ProcessOf(poolleaser.Execer(inst), it.Process.ID)
	if err != nil {
		fail("its process", err)
		return false
	}
	var o isolate.Output
	for polls := 1; ; polls++ {
		o, err = pr.Poll(ctx, it.Process.Offset, 0)
		if errors.Is(err, isolate.ErrInstanceDied) || errors.Is(err, isolate.ErrNoProcess) {
			p.endCommand(ctx, leaser, nil, tenant, it, background.Failed, "Its sandbox stopped, so what it had not saved is lost.", fail)
			return false
		}
		if err != nil {
			fail("its output could not be read", err)
			return false
		}
		// Work without output is noted once a minute, not on every look.
		now := p.now()
		if len(o.Data) > 0 || o.CPU != it.Process.CPU && now.Sub(it.Process.ActiveAt) >= time.Minute {
			it, err = p.Background.Observe(tenant, it.ID, it.Process.Offset, func(r *background.Process) {
				observeOutput(r, o, now)
			})
			if err != nil {
				fail("its output could not be kept", err)
				return false
			}
		}
		// Poll reads one rotated log at a time. Even an exited process
		// can have a second log after a short read.
		if !moreCommandOutput(o, polls) {
			break
		}
	}
	if st, why, over := p.commandOver(tenant, it, o); over {
		p.endCommand(ctx, leaser, inst, tenant, it, st, why, fail)
		return false
	}
	if keep {
		if len(lost) > 0 {
			p.endCommand(ctx, leaser, inst, tenant, it, background.Failed, "It could reach "+strings.Join(lost, ", ")+", which is no longer allowed here.", fail)
			return false
		}
		k, ok := inst.(poolleaser.Keeper)
		if !ok {
			return false
		}
		if err := k.Keep(ctx, commandKeep); err != nil {
			fail("its sandbox could not be kept", err)
			return false
		}
	}
	return true
}

// commandOver decides whether a command must end, as what, and why.
func (p *Platform) commandOver(tenant string, it background.Item, o isolate.Output) (background.State, string, bool) {
	pr, now := it.Process, p.now()
	if pr.Ending != "" {
		return pr.Ending, pr.Reason, true
	}
	switch o.State {
	case isolate.ProcessExited:
		if o.Code == 0 {
			return background.Done, "", true
		}
		return background.Failed, fmt.Sprintf("It ended with exit code %d.", o.Code), true
	case isolate.ProcessLost, isolate.ProcessStopped:
		return background.Failed, "It was killed, for example because it ran out of memory.", true
	}
	if !now.Before(it.Until) {
		return background.Expired, "It ran out of time.", true
	}
	if quiet := p.WorkspaceLimits(tenant).BackgroundQuietMinutes; !pr.Serves && now.Sub(pr.ActiveAt) >= time.Duration(quiet)*time.Minute {
		return background.Failed, fmt.Sprintf("It printed nothing and did no work for %d minutes, so it was stopped as stuck.", quiet), true
	}
	th, err := p.ThreadRecord(tenant, it.Session)
	if errors.Is(err, threads.ErrNotFound) || err == nil && th.Archive != nil && th.Archive.Deleted != nil {
		return background.Stopped, "Its session was deleted.", true
	}
	if err != nil {
		return "", "", false // read again on the next pass
	}
	if th.Archive != nil {
		if pr.Lifetime != background.Detached {
			return background.Stopped, "Its session was archived.", true
		}
		return "", "", false
	}
	if err := p.mayRunCommand(p.byPolicy(tenant, it.Owner), th); errors.Is(err, auth.ErrForbidden) || errors.Is(err, ErrForbidden) {
		return background.Failed, "The person it ran for may no longer start work here.", true
	}
	return "", "", false
}

// lostHosts are what a command's sandbox can reach and a turn started now
// could not.
func (p *Platform) lostHosts(tenant string, it background.Item) ([]string, error) {
	if len(it.Process.Hosts) == 0 {
		return nil, nil
	}
	now, err := p.resolveSettings(tenant, it.Project, p.Projects.Tree(tenant).Ancestors(it.Project), it.Owner)
	if err != nil {
		return nil, err
	}
	allowed := now.Ceilings.EgressHosts()
	return slices.DeleteFunc(slices.Clone(it.Process.Hosts), func(h string) bool { return slices.Contains(allowed, h) }), nil
}

// endCommand ends a command: what it is to end as is written first, then its
// files are saved and its sandbox destroyed, and only then is it over. A
// process that stops part way leaves the next leader to finish. inst is nil
// when the sandbox is gone.
func (p *Platform) endCommand(ctx context.Context, leaser CommandLeaser, inst isolation.Instance, tenant string, it background.Item,
	st background.State, why string, fail func(string, error)) {
	if it.Process.Ending == "" {
		next, err := p.Background.End(tenant, it.ID, st, why)
		if err != nil {
			fail("its end could not be recorded", err)
			return
		}
		it = next
	}
	var notes []string
	if inst != nil {
		// Stop it before its files are read, so they are read whole.
		if pr, err := isolate.ProcessOf(poolleaser.Execer(inst), it.Process.ID); err == nil {
			if err := pr.Stop(ctx); err != nil && !errors.Is(err, isolate.ErrInstanceDied) && !errors.Is(err, isolate.ErrNoProcess) {
				fail("it could not be stopped", err)
				return
			}
		}
		if it.CreatedBy != "" {
			// The turn publishes the files this command started from.
			if run, err := p.Runs.Get(tenant, it.CreatedBy); err == nil && !run.Status.Terminal() {
				return
			}
		}
		var err error
		if notes, err = p.saveCommandFiles(ctx, inst, tenant, it); err != nil {
			if ctx.Err() != nil {
				return
			}
			p.log.Warn("platform: a background command's files were not saved", "tenant", tenant, "command", it.ID, "error", err)
			notes = []string{"Its files could not be saved."}
		}
	}
	if err := leaser.Drop(ctx, it.Process.Instance); err != nil {
		fail("its sandbox could not be destroyed", err)
		return
	}
	parts := slices.DeleteFunc(append([]string{it.Process.Reason}, notes...), func(s string) bool { return s == "" })
	result := strings.Join(parts, "\n")
	if out := strings.TrimSpace(it.Process.Output); out != "" {
		room := background.MaxResult - len(result) - 200
		if len(out) > room {
			out = strings.ToValidUTF8(out[len(out)-room:], "")
		}
		result = strings.TrimSpace(result + "\n\nThe end of its output:\n" + out)
	}
	ended, err := p.Background.Finish(tenant, it.ID, result, p.now())
	if err != nil {
		fail("its end could not be recorded", err)
		return
	}
	if err := p.backgroundEnded(tenant, ended, nil); err != nil {
		p.log.Warn("platform: a person was not told a command ended", "tenant", tenant, "command", it.ID, "error", err)
	}
}

// saveCommandFiles saves what the command changed since it left its turn. A
// file its session changed meanwhile is left as the session has it, and
// named.
func (p *Platform) saveCommandFiles(ctx context.Context, inst isolation.Instance, tenant string, it background.Item) ([]string, error) {
	if len(it.Process.Files) == 0 {
		return nil, nil
	}
	th, err := p.ThreadRecord(tenant, it.Session)
	if errors.Is(err, threads.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if th.Archive != nil {
		return []string{"Its session is archived, so the files it changed were not saved."}, nil
	}
	var base commandFiles
	if err := json.Unmarshal(it.Process.Files, &base); err != nil {
		return nil, err
	}
	var wrote []runs.SandboxFile
	var refused []string
	switch {
	case base.Copy != nil:
		out, err := p.Drive.SaveWorkingCopy(ctx, *base.Copy, isolatedWorkingTarget{ctx: ctx, inst: inst})
		if err != nil {
			return nil, err
		}
		wrote, refused = workingOutcomeReport(out)
	case base.Scratch != nil:
		f := &runFiles{p: p, tenant: tenant, of: it.Session, thread: it.Session, loaded: map[string][sha256.Size]byte{}}
		for name, sum := range base.Scratch {
			f.loaded[name] = [sha256.Size]byte(bytes.Clone(sum))
		}
		if err := f.Save(ctx, inst); err != nil && len(f.refused) == 0 {
			return nil, err
		}
		wrote, refused = f.wrote, f.refused
	}
	var notes []string
	if n := len(wrote); n > 0 {
		notes = append(notes, fmt.Sprintf("Files changed: %d.", n))
	}
	if n := len(refused); n > 0 {
		shown := refused[:min(n, 5)]
		notes = append(notes, fmt.Sprintf("Not saved, because the session changed them too: %s", strings.Join(shown, "; ")))
	}
	return notes, nil
}

// settleCommands closes what a turn leaves behind when it ends: commands
// that end with their session, when a person stopped the turn, and those
// that only wait, when nothing is left to wait for them.
func (p *Platform) settleCommands(ctx context.Context, run runs.Run) error {
	if run.Parent != "" {
		return nil
	}
	if _, ok := p.commandLeaser(); !ok {
		return nil
	}
	all, err := p.Background.Active(run.Tenant)
	if err != nil {
		return err
	}
	for _, it := range all {
		if it.Process == nil || it.CreatedBy != run.ID || it.Process.Lifetime == background.Detached {
			continue
		}
		why := ""
		switch {
		case run.Status == runs.Stopped:
			why = "The turn that started it was stopped."
		case it.Process.Serves:
			why = "The turn that started it is over, and it only waited."
		default:
			continue
		}
		if _, err := p.Background.End(run.Tenant, it.ID, background.Stopped, why); err != nil && !errors.Is(err, background.ErrNotFound) {
			return err
		}
	}
	return ctx.Err()
}

// letGoCommands frees what this process holds for commands that are over:
// one it started keeps its sandbox's network grant here while another
// process looks after it.
func (p *Platform) letGoCommands(ctx context.Context) error {
	leaser, ok := p.commandLeaser()
	if !ok {
		<-ctx.Done()
		return nil
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		held := leaser.Held()
		if len(held) == 0 {
			continue
		}
		standing := map[string]bool{}
		if err := p.Background.Commands(ctx, func(_ string, it background.Item) { standing[it.Process.Instance] = true }); err != nil {
			continue
		}
		for _, id := range held {
			if standing[id] {
				continue
			}
			if err := leaser.Drop(ctx, id); err != nil && ctx.Err() == nil {
				p.log.Warn("platform: a finished command's sandbox could not be let go", "instance", id, "error", err)
			}
		}
	}
}

// moveAsked reads whether a person asked for a running command to move.
func (p *Platform) moveAsked(ctx context.Context, tenant, key string) (commandMove, bool) {
	set := p.liveOutputs()
	rec, err := set.st.Lookup(ctx, set.namespace, tenant, key)
	if err != nil {
		return commandMove{}, false
	}
	var m commandMove
	if json.Unmarshal(rec.Value, &m) != nil {
		return commandMove{}, false
	}
	if err := set.write(state.DeleteAt(tenant, key, rec.Version)); err != nil {
		return commandMove{}, false
	}
	return m, true
}

var _ io.Writer = (*tail)(nil)
