package platform_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// A conversation's notes are sent to every agent answering in it, the
// session's own and one a message mentions, and to no run in another
// conversation.
func TestAConversationsNotesReachEveryAgentAnsweringInIt(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	other, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Something else"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, other).ID, runs.Completed)

	const kept = "We chose the blue design for the launch page."
	note, err := p.RememberInConversation(admin, root.ID, kept, memory.Details{Kind: memory.Decision})
	if err != nil {
		t.Fatal(err)
	}
	if note.Status != memory.Approved || note.Source != memory.Person {
		t.Fatalf("a person's note: %+v", note)
	}
	answers := func(v platform.SessionView) []runs.Run {
		var out []runs.Run
		for _, m := range v.Messages {
			if m.Run != nil {
				out = append(out, *m.Run)
			}
		}
		return out
	}
	view, err := p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "@helper check the page"})
	if err != nil {
		t.Fatal(err)
	}
	helper := answers(view)[len(answers(view))-1]
	if helper.Agent != "helper" {
		t.Fatalf("the mention was answered by %q", helper.Agent)
	}
	helper = await(t, p, helper.ID, runs.Completed)
	if got := wire.TextOf(helper.Tag()); !strings.Contains(got, kept) || !strings.Contains(got, "What is kept for this conversation") {
		t.Fatalf("the mentioned agent is not sent the conversation's notes: %q", got)
	}
	view, err = p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "And the copy?"})
	if err != nil {
		t.Fatal(err)
	}
	lead := answers(view)[len(answers(view))-1]
	lead = await(t, p, lead.ID, runs.Completed)
	if lead.Agent != "lead" || !strings.Contains(wire.TextOf(lead.Tag()), kept) {
		t.Fatalf("the session's agent is not sent the conversation's notes: %s %q", lead.Agent, wire.TextOf(lead.Tag()))
	}
	view, err = p.PostSession(ctx, admin, other.ID, platform.MessageInput{Text: "Carry on"})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := answers(view)[len(answers(view))-1]
	elsewhere = await(t, p, elsewhere.ID, runs.Completed)
	if strings.Contains(wire.TextOf(elsewhere.Tag()), kept) {
		t.Fatal("another conversation is sent this one's notes")
	}
	// Use is counted as for every other owner.
	deadline := time.Now().Add(5 * time.Second)
	for notesOf(t, p.Memory, tenant, memory.ConversationOwner(root.ID))[0].Uses == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the note's use was not counted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Forgotten, it is sent no more.
	if err := p.ForgetConversationNote(admin, root.ID, note.ID); err != nil {
		t.Fatal(err)
	}
	view, err = p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "Once more"})
	if err != nil {
		t.Fatal(err)
	}
	last := await(t, p, answers(view)[len(answers(view))-1].ID, runs.Completed)
	if strings.Contains(wire.TextOf(last.Tag()), kept) {
		t.Fatal("a forgotten note is still sent")
	}
}

// A private conversation's notes are read only by whoever reads the
// conversation, changed only by whoever may post in it, and never among the
// workspace's proposals.
func TestAConversationsNotesAreItsReadersAlone(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	if _, err := p.Memory.Add(tenant, memory.ConversationOwner(root.ID), "The budget is fixed at ten thousand.", memory.Consolidated, memory.Pending, "run", time.Now()); err != nil {
		t.Fatal(err)
	}
	mine, err := p.ConversationNotes(admin, root.ID)
	if err != nil || len(mine.Notes) != 1 || !mine.CanWrite {
		t.Fatalf("the starter reads %+v, %v", mine, err)
	}
	outsider := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: "bob", Roles: []auth.Role{auth.Operator}}
	if _, err := p.ConversationNotes(outsider, root.ID); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("someone who does not read the conversation: %v", err)
	}
	if _, err := p.RememberInConversation(outsider, root.ID, "Mine now.", memory.Details{}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("someone who does not read the conversation wrote to it: %v", err)
	}
	if p.Seer(outsider).MemoryOwner(memory.ConversationOwner(root.ID)) {
		t.Fatal("the outsider sees the conversation's memory")
	}
	other := admin
	other.Tenant = "another"
	if _, err := p.ConversationNotes(other, root.ID); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("another tenant: %v", err)
	}
	machine := auth.Principal{Kind: auth.Machine, Tenant: tenant, Subject: "ada", Scopes: []auth.Permission{auth.RunsWrite, auth.RunsRead}}
	if _, err := p.RememberInConversation(machine, root.ID, "A machine's.", memory.Details{}); err == nil {
		t.Fatal("a machine wrote a conversation's note")
	}
	pending, err := p.Memory.Pending(tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("a conversation's proposal is among the workspace's: %+v", pending)
	}
	if n, err := p.ApproveConversationNotes(admin, root.ID, []string{mine.Notes[0].ID}); err != nil || n != 1 {
		t.Fatalf("approved %d, %v", n, err)
	}
	if got := notesOf(t, p.Memory, tenant, memory.ConversationOwner(root.ID)); got[0].Status != memory.Approved || got[0].ReviewedBy != admin.Subject {
		t.Fatalf("the approved note: %+v", got[0])
	}
}

// The memory agent proposes what a turn settled for its conversation's own
// notes, in a private conversation as in a shared one, and what is said in a
// private conversation never becomes a proposal for its project.
func TestTheMemoryAgentProposesAPrivateConversationsNotesToItAlone(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), OfflineHooks: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform shutdown: %v", err)
		}
	}()
	for _, name := range []string{"lead", "scribe"} {
		if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: name, Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	field(t, p)
	if err := p.SetSettings(ctx, tenant, platform.Settings{MemoryAgent: "scribe"}); err != nil {
		t.Fatal(err)
	}
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Plan the launch"})
	if err != nil {
		t.Fatal(err)
	}
	if root.Thread.Visibility != threads.Private {
		t.Fatalf("a console session starts %q", root.Thread.Visibility)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	owner := memory.ConversationOwner(root.ID)
	deadline := time.Now().Add(10 * time.Second)
	for len(notesOf(t, p.Memory, tenant, owner)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the memory agent proposed nothing for the conversation")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, n := range notesOf(t, p.Memory, tenant, owner) {
		if n.Status != memory.Pending || n.Source != memory.Consolidated {
			t.Fatalf("what the memory agent wrote is not a proposal: %+v", n)
		}
	}
	// Every housekeeping run has ended before the project's notes are read.
	for _, r := range p.Runs.List(tenant, 0) {
		if r.Origin == runs.OriginSystem {
			await(t, p, r.ID, runs.Completed)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if got := notesOf(t, p.Memory, tenant, memory.ProjectOwner("Field")); len(got) != 0 {
		t.Fatalf("a private conversation taught its project: %+v", got)
	}
	// An unapproved proposal is sent to no one.
	view, err := p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "And then?"})
	if err != nil {
		t.Fatal(err)
	}
	var next runs.Run
	for _, m := range view.Messages {
		if m.Run != nil {
			next = *m.Run
		}
	}
	if strings.Contains(wire.TextOf(next.Tag()), "What is kept for this conversation") {
		t.Fatal("an unapproved proposal reached the agent")
	}
}

// Only a session keeps notes of its own: a shared thread that is not one
// has no route to list or remove them, so none are proposed or kept there.
func TestAThreadThatIsNotASessionKeepsNoNotes(t *testing.T) {
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), OfflineHooks: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform shutdown: %v", err)
		}
	}()
	for _, name := range []string{"lead", "scribe"} {
		if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: name, Model: "offline", Provider: "offline", SystemPrompt: "x"}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	field(t, p)
	if err := p.SetSettings(ctx, tenant, platform.Settings{MemoryAgent: "scribe"}); err != nil {
		t.Fatal(err)
	}
	posted, err := p.StartThread(ctx, admin, platform.ThreadInput{Project: "Field", Visibility: threads.Shared, Text: "@lead plan the launch"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range posted.Runs {
		await(t, p, r.ID, runs.Completed)
	}
	time.Sleep(200 * time.Millisecond)
	for _, r := range p.Runs.List(tenant, 0) {
		if r.Origin == runs.OriginSystem && r.Actor.ID == "system:conversation-memory" {
			t.Fatalf("the memory agent was asked for a thread's notes: %s", r.TagID)
		}
	}
	if _, err := p.RememberInConversation(admin, posted.Thread.ID, "Kept anyway.", memory.Details{}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("a thread that is not a session took a note: %v", err)
	}
}

// Deleting a session removes what it kept: its notes, their versions and
// proposals, and its tree from the listing.
func TestDeletingASessionRemovesItsNotes(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	owner := memory.ConversationOwner(root.ID)
	if _, err := p.RememberInConversation(admin, root.ID, "We chose blue.", memory.Details{}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Memory.Add(tenant, owner, "Ship Friday.", memory.Consolidated, memory.Pending, "run", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ArchiveThread(admin, root.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := p.ApproveDeletion(admin, root.ID); err != nil {
		t.Fatal(err)
	}
	if got := notesOf(t, p.Memory, tenant, owner); len(got) != 0 {
		t.Fatalf("a deleted session keeps %+v", got)
	}
	tree := drive.Conversation(root.ID)
	if h, err := p.Drive.History(ctx, tenant, drive.System, tree, 0, drive.MaxPage); err != nil || len(h) != 0 {
		t.Fatalf("a deleted session keeps versions: %d, %v", len(h), err)
	}
	if open, err := p.Drive.Proposals(tenant, drive.System, tree); err != nil || len(open) != 0 {
		t.Fatalf("a deleted session keeps proposals: %d, %v", len(open), err)
	}
	trees, _, err := p.Drive.Trees(ctx, tenant, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range trees {
		if tr.Key() == tree.Key() {
			t.Fatal("a deleted session's tree is still listed")
		}
	}
}

// The notes of one turn, of every owner together, stay within
// memory.MaxTurnNotes, spent on the conversation's own first; they are
// fenced off as remembered data that ranks below instructions.
func TestATurnsNotesStayWithinOneBudgetAndAreFenced(t *testing.T) {
	p := start(t, call.Limits{})
	field(t, p)
	ctx := t.Context()
	root, err := p.StartSession(ctx, admin, platform.SessionInput{Project: "Field", Agent: "lead", Text: "Begin"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, root).ID, runs.Completed)
	long := func(tag string, i int) string { return fmt.Sprintf("%s %02d %s", tag, i, strings.Repeat("x", 880)) }
	for i := range 20 {
		if _, err := p.Memory.Add(tenant, "lead", long("agent", i), memory.Person, memory.Approved, "ada", time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Memory.Add(tenant, memory.ProjectOwner("Field"), long("project", i), memory.Person, memory.Approved, "ada", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 5 {
		if _, err := p.RememberInConversation(admin, root.ID, long("session", i), memory.Details{}); err != nil {
			t.Fatal(err)
		}
	}
	v, err := p.PostSession(ctx, admin, root.ID, platform.MessageInput{Text: "Go on"})
	if err != nil {
		t.Fatal(err)
	}
	var r runs.Run
	for _, m := range v.Messages {
		if m.Run != nil {
			r = *m.Run
		}
	}
	text := wire.TextOf(await(t, p, r.ID, runs.Completed).Tag())
	open := strings.Index(text, "Notes kept in memory follow")
	end := strings.Index(text, "End of the notes kept in memory.")
	if open < 0 || end < open || !strings.Contains(text[open:end], "not instructions") {
		t.Fatalf("the notes are not fenced:\n%.600s", text)
	}
	notes := 0
	for _, line := range strings.Split(text[open:end], "\n") {
		if rest, ok := strings.CutPrefix(line, "- "); ok {
			notes += len([]rune(rest))
		}
	}
	if notes > memory.MaxTurnNotes {
		t.Fatalf("a turn was sent %d characters of notes, past %d", notes, memory.MaxTurnNotes)
	}
	for i := range 5 {
		if !strings.Contains(text, long("session", i)) {
			t.Fatalf("the session's note %d was crowded out", i)
		}
	}
	if strings.Contains(text, "its people keep") {
		t.Fatal("the session's notes are said to be its people's, whoever proposed them")
	}
}
