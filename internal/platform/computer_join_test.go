package platform_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// computerFile is a file of an instance, read whole.
func computerFile(t *testing.T, r io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Each person who joins a session has a computer of their own there, with
// the session in it. It is the same one in the session's side threads, and
// nobody else's.
func TestJoiningASessionTurnsOnAComputerWithTheSessionInIt(t *testing.T) {
	cfg, leaser := computerConfig(t)
	p := startWith(t, cfg)
	ctx := t.Context()
	root := sharedSession(t, p)
	if err := p.PutFile(tenant, root.ID, "notes/room.txt", "the room's file"); err != nil {
		t.Fatal(err)
	}
	mine, err := p.JoinComputer(ctx, operator, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mine.Status != platform.ComputerReady || !mine.Automatic || mine.Agent || mine.Loaded == nil || !mine.Loaded.Files || !mine.Loaded.Conversation || len(mine.Loaded.Problems) != 0 {
		t.Fatalf("the computer opal joined with = %+v, %+v", mine, mine.Loaded)
	}
	inst, _, err := p.ComputerInstance(ctx, operator, root.ID, mine.ID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := inst.Files().Read(ctx, "notes/room.txt")
	if got := computerFile(t, r, err); got != "the room's file" {
		t.Fatalf("the session's file in the computer = %q", got)
	}
	r, err = inst.Me().Read(ctx, "conversation.md")
	holds(t, "the conversation in the computer", computerFile(t, r, err), []string{"Plan the Globex renewal", "lead (agent)"}, nil)

	// Nothing goes back.
	if err := inst.Files().Write(ctx, "own.txt", strings.NewReader("mine")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WorkspaceFile(ctx, operator, root.ID, "own.txt"); err == nil {
		t.Fatal("a file of the computer reached the session")
	}

	if again, err := p.JoinComputer(ctx, operator, root.ID); err != nil || again.ID != mine.ID {
		t.Fatalf("joining again = %+v, %v", again, err)
	}
	side, err := p.OpenSideThread(ctx, operator, root.ID, platform.SideInput{Text: "On my own"})
	if err != nil {
		t.Fatal(err)
	}
	if aside, err := p.JoinComputer(ctx, operator, side.ID); err != nil || aside.ID != mine.ID {
		t.Fatalf("the side thread's computer = %+v, %v", aside, err)
	}
	if rows, err := p.ListComputers(ctx, operator, side.ID); err != nil || len(rows) != 1 || rows[0].ID != mine.ID {
		t.Fatalf("the side thread lists %+v, %v", rows, err)
	}
	if got, _, err := p.ComputerInstance(ctx, operator, side.ID, mine.ID); err != nil || got.ID() != inst.ID() {
		t.Fatalf("connecting from the side thread: %v", err)
	}

	theirs, err := p.JoinComputer(ctx, admin, root.ID)
	if err != nil || theirs.ID == mine.ID {
		t.Fatalf("ada's computer = %+v, %v", theirs, err)
	}
	if rows, err := p.ListComputers(ctx, admin, root.ID); err != nil || len(rows) != 1 || rows[0].ID != theirs.ID {
		t.Fatalf("ada lists %+v, %v", rows, err)
	}
	for _, other := range []auth.Principal{admin, otto} {
		if _, _, err := p.ComputerInstance(ctx, other, root.ID, mine.ID); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("%s attached to opal's computer: %v", other.Subject, err)
		}
	}
	unrelated := computerSessionID(t, p)
	if _, _, err := p.ComputerInstance(ctx, admin, unrelated, theirs.ID); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("a computer was reached from another session: %v", err)
	}
	if _, err := p.JoinComputer(ctx, viewer, root.ID); err == nil {
		t.Fatal("someone who only reads has a computer")
	}

	// Stopping it from the side thread stops the one there is.
	if err := p.StopComputer(ctx, operator, side.ID, mine.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(leaser.Open()); n != 1 {
		t.Fatalf("%d computers are open, want ada's", n)
	}
	if next, err := p.JoinComputer(ctx, operator, root.ID); err != nil || next.ID == mine.ID {
		t.Fatalf("joining after a stop = %+v, %v", next, err)
	}
}

// What an agent answered with a person's private context stays out of the
// text a computer holds, its owner's own included.
func TestAJoinedComputerLeavesPrivateAnswersOut(t *testing.T) {
	cfg, _ := computerConfig(t)
	c := &cast{continues: true, says: map[string][][]types.Delta{"lead": {say("SECRET-41")}, "helper": {say("x")}}}
	p := stage(t, c, cfg)
	root := sharedSession(t, p)
	for _, r := range sessionAnswers(t, p, admin, root.ID) {
		if err := p.ContextFlags.Mark(tenant, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	pc, err := p.JoinComputer(t.Context(), admin, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	inst, _, err := p.ComputerInstance(t.Context(), admin, root.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := inst.Me().Read(t.Context(), "conversation.md")
	holds(t, "the conversation in the computer", computerFile(t, r, err), []string{"Plan the Globex renewal", "is left out"}, []string{"SECRET-41"})
}

// A computer nobody is connected to ends by itself, and one somebody is
// connected to does not.
func TestAnIdleJoinedComputerEnds(t *testing.T) {
	cfg, _ := computerConfig(t)
	var elapsed atomic.Int64
	cfg.Now = func() time.Time { return time.Now().Add(time.Duration(elapsed.Load())) }
	p := startWith(t, cfg)
	left, used := computerSessionID(t, p), computerSessionID(t, p)
	ctx := t.Context()
	join := func(id string) platform.Computer {
		t.Helper()
		c, err := p.JoinComputer(ctx, admin, id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	gone, kept := join(left), join(used)
	leave, err := p.UseComputer(ctx, admin, used, kept.ID)
	if err != nil {
		t.Fatal(err)
	}
	// In steps, so its process keeps vouching for both.
	for range 16 {
		elapsed.Add(int64(time.Minute))
		if _, _, err := p.ComputerInstance(ctx, admin, used, kept.ID); err != nil {
			break
		}
		time.Sleep(350 * time.Millisecond)
	}
	computerStatus(t, p, left, gone.ID, "")
	computerStatus(t, p, used, kept.ID, platform.ComputerReady)
	leave()
	leave()
}

// When there is no room, the computer nobody has been connected to for
// longest gives its place to the one a person just joined with.
func TestAnIdleJoinedComputerMakesRoom(t *testing.T) {
	cfg, boxes := computerConfig(t)
	cfg.Sandbox.Leaser = &roomLeaser{Leaser: boxes, room: make(chan struct{}, 1)}
	var elapsed atomic.Int64
	cfg.Now = func() time.Time { return time.Now().Add(time.Duration(elapsed.Load())) }
	p := startWith(t, cfg)
	first, second := computerSessionID(t, p), computerSessionID(t, p)
	idle, err := p.JoinComputer(t.Context(), admin, first)
	if err != nil || idle.Status != platform.ComputerReady {
		t.Fatalf("%+v, %v", idle, err)
	}
	elapsed.Store(int64(70 * time.Second))
	next, err := p.JoinComputer(t.Context(), admin, second)
	if err != nil || next.Status != platform.ComputerQueued {
		t.Fatalf("without room: %+v, %v", next, err)
	}
	computerStatus(t, p, second, next.ID, platform.ComputerReady)
	computerStatus(t, p, first, idle.ID, "")
}

// In their own side thread a person has the agent work on the computer they
// have on, by approving each exact command. Nowhere else.
func TestAnAgentWorksOnTheJoinedComputerFromTheOwnersSideThread(t *testing.T) {
	cfg, _ := computerConfig(t)
	c := &cast{
		continues: true, ungated: map[string]int{"lead": 1},
		gates: map[string]chan struct{}{"lead": make(chan struct{})},
		says:  map[string][][]types.Delta{"lead": {say("Shared plan."), say("Checked.")}},
		tools: map[string][]string{"lead": {platform.ToolShell}},
	}
	p := stage(t, c, cfg)
	ctx := t.Context()
	root := sharedSession(t, p)
	pc, err := p.JoinComputer(ctx, operator, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	side, err := p.OpenSideThread(ctx, operator, root.ID, platform.SideInput{Text: "Check my computer"})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := p.SystemTools()
	if err != nil {
		t.Fatal(err)
	}
	shell := tools[slices.IndexFunc(tools, func(d platform.SystemTool) bool { return d.Name == platform.ToolShell })]
	asks := func(session, run string) (platform.ToolApproval, bool) {
		req := runtime.Request{Tenant: tenant, RunID: run, Park: true, Definition: native.Revision{Spec: native.Spec{Name: "lead", Tools: []string{platform.ToolShell}}}}
		return shell.Approval.PerCall(platform.ApprovalCall{Request: req, Call: types.ToolCallPart{Arguments: map[string]any{"computer": platform.ComputerMine, "command": "ls"}}})
	}
	run := await(t, p, side.Messages[len(side.Messages)-1].Run.ID, runs.Running)
	q, ok := asks(side.ID, run.ID)
	if !ok || !slices.Equal(q.Approvers, []string{operator.Subject}) {
		t.Fatalf("the approval = %+v, %t", q, ok)
	}
	if prompt := q.Prompt(platform.ApprovalCall{}); !strings.Contains(prompt, pc.ID) || strings.Contains(prompt, `"mine"`) {
		t.Fatalf("the approval does not name the computer: %s", prompt)
	}
	posted := post(t, p, operator, root.ID, platform.MessageInput{Text: "List my files"})
	shared := await(t, p, posted.Runs[0].ID, runs.Running)
	if _, ok := asks(root.ID, shared.ID); ok {
		t.Fatal("a run others read may ask to use the computer")
	}
	if err := p.StopComputer(ctx, operator, root.ID, pc.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := asks(side.ID, run.ID); ok {
		t.Fatal("a command was asked for on a computer that is off")
	}
}

var _ isolation.Leaser = (*roomLeaser)(nil)
