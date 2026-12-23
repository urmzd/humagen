package platform_test

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// otto is a second member of Vault, who reads by his own roles alone.
var otto = auth.Principal{Subject: "otto", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Operator}}

// sharedSession is a session ada started in Vault, an account read by its
// members alone, and shared there, which opal and otto, members of Vault,
// read and post in. Its first answer has ended.
func sharedSession(t *testing.T, p *platform.Platform) platform.SessionView {
	t.Helper()
	if _, err := p.CreateProject(t.Context(), tenant, ada, platform.ProjectInput{Name: "Vault", Kind: projects.Account}); err != nil {
		t.Fatal(err)
	}
	seePeople(t, p, admin, operator, otto)
	workIn(t, p, "Vault", operator, otto)
	root, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "Vault", Agent: "lead", Text: "Plan the Globex renewal"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, root.ID)
	preview, err := p.PreviewPlacement(t.Context(), admin, root.ID, "Vault", "general")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Share(t.Context(), admin, root.ID, platform.ThreadShare{PlacementToken: preview.Token}); err != nil {
		t.Fatal(err)
	}
	if !p.SeesSession(operator, root.ID) {
		t.Fatal("opal does not read the shared session")
	}
	return root
}

// sessionAnswers waits for every run of a session to end, and returns them.
func sessionAnswers(t *testing.T, p *platform.Platform, who auth.Principal, id string) []runs.Run {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		v, err := p.ReadSession(t.Context(), who, id, "", "", false)
		if err != nil {
			t.Fatal(err)
		}
		var out []runs.Run
		done := true
		for _, m := range v.Messages {
			if m.Run != nil {
				r := settle(t, p, m.Run.ID)
				out = append(out, r)
				done = done && r.Status.Terminal()
			}
		}
		if done && len(out) > 0 {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s has no answer", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A side thread is the person's who opened it, with the session's own agent,
// which goes on from what the session held. Nothing of it reaches the session
// or anyone else who reads the session: by id, in the session's view,
// children and links, in any listing, or in their inbox, until its starter
// posts back what they choose.
func TestASideThreadIsItsStartersAlone(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	before, err := p.ReadSession(t.Context(), operator, root.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}

	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Between us, is the price too low?"})
	if err != nil {
		t.Fatal(err)
	}
	th := side.Thread
	if !threads.Side(th) || th.Visibility != threads.Private || th.Session.Parent != root.ID || th.Fork == nil || th.Fork.SourceThread != root.ID || th.Project != "Vault" {
		t.Fatalf("the side thread is %+v", th)
	}
	for _, pt := range th.Participants {
		if pt.Kind == threads.Person && pt.Name != admin.Subject {
			t.Fatalf("%s takes part in ada's side thread", pt.Name)
		}
	}
	sideRuns := sessionAnswers(t, p, admin, side.ID)
	if len(sideRuns) != 1 || sideRuns[0].Agent != "lead" || sideRuns[0].Thread != side.ID {
		t.Fatalf("the side thread was answered by %+v", sideRuns)
	}
	// Its agent is told whose words these are; the session's history comes
	// before them, as its own (TestASideThreadGoesOnFromTheSessionsHistory).
	sent := wire.TextOf(sideRuns[0].Tag())
	if !strings.Contains(sent, "opened this side thread") || !strings.HasSuffix(sent, "Between us, is the price too low?") || strings.Contains(sent, "Plan the Globex renewal") {
		t.Fatalf("the side thread's agent was sent:\n%s", sent)
	}

	// opal reads nothing of it.
	if p.SeesSession(operator, side.ID) || p.SeesThread(operator, side.ID) {
		t.Fatal("opal sees ada's side thread")
	}
	if _, err := p.ReadSession(t.Context(), operator, side.ID, "", "", false); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("opal reading ada's side thread = %v", err)
	}
	if _, err := p.PostMessage(t.Context(), operator, side.ID, platform.MessageInput{Text: "let me in"}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("opal posting in ada's side thread = %v", err)
	}
	if _, err := p.OpenSideThread(t.Context(), operator, side.ID, platform.SideInput{Text: "a side of a side"}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("opal opening a side thread of ada's = %v", err)
	}
	for _, r := range sideRuns {
		if p.Seer(operator).Run(r) {
			t.Fatalf("opal reads the side thread's run %s", r.ID)
		}
	}
	after, err := p.ReadSession(t.Context(), operator, root.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Messages) != len(before.Messages) || len(after.Children) != 0 || len(after.Links) != 0 {
		t.Fatalf("the session shows opal a trace of the side thread: %d messages (was %d), children %+v, links %+v", len(after.Messages), len(before.Messages), after.Children, after.Links)
	}
	for _, list := range [][]platform.SessionSummary{
		kept2(p.ListSessions(t.Context(), operator, "", "", "", "")),
		kept2(p.ListSessions(t.Context(), operator, root.ID, "", "", "")),
		kept2(p.ListSessions(t.Context(), operator, "", "lead", "Vault", "")),
	} {
		if slices.ContainsFunc(list, func(s platform.SessionSummary) bool { return s.ID == side.ID }) {
			t.Fatalf("opal's session list holds ada's side thread: %+v", list)
		}
	}
	msgs, _, err := p.InboxPage(operator, inbox.Query{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Source.Thread == side.ID || strings.Contains(m.Subject, "price too low") {
			t.Fatalf("opal was told of ada's side thread: %+v", m)
		}
	}
	// The session ada reads lists it, for her alone, under its children.
	own, err := p.ReadSession(t.Context(), admin, root.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(own.Messages) != len(before.Messages) || !slices.ContainsFunc(own.Children, func(s platform.SessionSummary) bool { return s.ID == side.ID }) {
		t.Fatalf("ada's view of the session: %d messages (was %d), children %+v", len(own.Messages), len(before.Messages), own.Children)
	}

	// A tag lets no one in, and no one else is told of what is said there.
	for _, text := range []string{"@opal should see this", "@helper what do you think?"} {
		tagged := post(t, p, admin, side.ID, platform.MessageInput{Text: text})
		if len(tagged.Notified) != 0 || len(tagged.Runs) != 0 || len(tagged.Refused) != 1 || !strings.Contains(tagged.Refused[0].Refused, "side thread") {
			t.Fatalf("%q in the side thread did %+v", text, tagged)
		}
	}
	cur, _ := p.Threads.Get(tenant, side.ID)
	if _, err := p.Share(t.Context(), admin, side.ID, platform.ThreadShare{Add: []string{"opal"}}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("sharing the side thread = %v", err)
	}
	if _, err := p.UpdateThread(t.Context(), admin, side.ID, platform.ThreadUpdate{Version: cur.Version, Title: cur.Title, Visibility: threads.Shared, Default: cur.Default}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("making the side thread shared = %v", err)
	}
	if _, err := p.StartSession(t.Context(), admin, platform.SessionInput{Parent: side.ID, Agent: "lead", Text: "@lead a child"}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("a child session of the side thread = %v", err)
	}
	if p.SeesSession(operator, side.ID) {
		t.Fatal("a refused change let opal in")
	}

	// A release always needs an owner-written summary.
	for _, raw := range []string{"", "  "} {
		if _, err := p.BringBackResult(t.Context(), admin, side.ID, platform.BringBackInput{Run: sideRuns[0].ID, Text: raw}); !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("released a private answer: %v", err)
		}
	}
	if _, err := p.BringBackResult(t.Context(), operator, side.ID, platform.BringBackInput{Run: sideRuns[0].ID, Text: "Another person's summary"}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("another person released private work: %v", err)
	}

	// What ada posts back is all the session shows of it, and it names
	// nothing opal cannot open.
	back, err := p.BringBackResult(t.Context(), admin, side.ID, platform.BringBackInput{Run: sideRuns[0].ID, Text: "The price holds."})
	if err != nil {
		t.Fatal(err)
	}
	if back.Thread != root.ID || !strings.Contains(back.Text, "From a side thread with lead") || strings.Contains(back.Text, side.ID) || strings.Contains(back.Text, sideRuns[0].ID) {
		t.Fatalf("posted back %+v", back)
	}
	shown, err := p.ReadSession(t.Context(), operator, root.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown.Messages) != len(before.Messages)+1 || shown.Messages[len(shown.Messages)-1].Parts[0].Text != back.Text {
		t.Fatalf("opal does not read what ada posted back: %+v", shown.Messages)
	}
}

// Each reader's side threads are theirs: opal's is hidden from the others,
// ada, who started the session, included, and opal's is closed to opal herself
// once she no longer reads the session it came from.
func TestASideThreadFollowsItsStartersAccessToTheSession(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), operator, root.ID, platform.SideInput{Text: "Just for me: summarize"})
	if err != nil {
		t.Fatal(err)
	}
	if side.Thread.Session.Agent != "lead" {
		t.Fatalf("a side thread naming no agent is with %q, not the session's", side.Thread.Session.Agent)
	}
	results := sessionAnswers(t, p, operator, side.ID)
	if p.Seer(admin).Ordinary().Place(platform.Place{Project: "Vault", Thread: side.ID}) || p.SeesSession(otto, side.ID) {
		t.Fatal("someone else reads opal's side thread by their own roles")
	}
	children, err := p.ListSessions(t.Context(), otto, root.ID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(children, func(s platform.SessionSummary) bool { return s.ID == side.ID }) {
		t.Fatalf("otto's view lists opal's side thread: %+v", children)
	}

	pr, _ := p.Projects.Tree(tenant).Get("Vault")
	if _, err := p.Projects.Update(tenant, "Vault", pr.Version, ada, time.Now(), func(pr *projects.Project) error {
		pr.Members = slices.DeleteFunc(pr.Members, func(e projects.Entry) bool { return e.Who == operator.Subject })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if p.SeesSession(operator, side.ID) {
		t.Fatal("opal still reads her side thread after losing the session it came from")
	}
	if _, err := p.BringBackResult(t.Context(), operator, side.ID, platform.BringBackInput{Run: results[0].ID, Text: "Still here?"}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("opal releasing after losing the session = %v", err)
	}
	if _, err := p.PostMessage(t.Context(), operator, side.ID, platform.MessageInput{Text: "still here?"}); !errors.Is(err, threads.ErrNotFound) && !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("opal posting after losing the session = %v", err)
	}
}

// Only a person opens a side thread, from a session they may post in.
func TestASideThreadIsOpenedByAPersonWhoPostsInTheSession(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	machine := auth.Principal{Tenant: tenant, Subject: "svc-bot", Kind: auth.Machine, Roles: []auth.Role{auth.Admin}}
	if _, err := p.OpenSideThread(t.Context(), machine, root.ID, platform.SideInput{Text: "hello"}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("a machine opening a side thread = %v", err)
	}
	stranger := auth.Principal{Tenant: tenant, Subject: "sam", Kind: auth.User, Roles: []auth.Role{auth.Operator}}
	if _, err := p.OpenSideThread(t.Context(), stranger, root.ID, platform.SideInput{Text: "hello"}); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("someone who does not read the session opening a side thread = %v", err)
	}
	for _, through := range []string{"m-00000000000000000000000000000000", "r00000000000000000000000000000000", "latest"} {
		if _, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Through: through, Text: "hello"}); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("a side thread opened at %q, which the session does not hold = %v", through, err)
		}
	}
}

func kept2[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// What a side thread's agent writes to memory stays with its starter: the
// agent's and the project's memory are read only there, so nothing said in
// it is proposed where the session's other readers decide memory.
func TestASideThreadProposesNothingToSharedMemory(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Between us, the floor is 40"})
	if err != nil {
		t.Fatal(err)
	}
	run := sessionAnswers(t, p, admin, side.ID)[0]
	for _, m := range p.MemoryMounts(run) {
		if m.Tree.Kind != drive.PersonKind && !m.ReadOnly {
			t.Fatalf("a side thread's run may change %+v", m)
		}
	}
	root2, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root2.Close() }()
	target := drive.RootTarget(root2)
	installed, err := p.InstallMemory(t.Context(), run, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = target.WriteFile("project/memory/lead/notes/floor.md", []byte("The floor is 40."))
	_ = target.WriteFile("project/memory/@project/notes/floor.md", []byte("The floor is 40."))
	if _, err := p.FinishMemory(t.Context(), run, installed, target); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"lead", memory.ProjectOwner("Vault")} {
		held, err := p.Memory.List(tenant, owner)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range held {
			if n.By == run.ID {
				t.Fatalf("the side thread proposed %q to %s", n.Text, owner)
			}
		}
	}
}

// A turn that used its asker's private context goes into that person's own
// side thread. Another person's side thread holds a note in its place, as
// what they ask in the session itself is answered from.
func TestASideThreadCarriesOnlyItsStartersOwnPrivateContext(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("SECRET-41"), say("one"), say("two")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	for _, r := range sessionAnswers(t, p, admin, root.ID) {
		if err := p.ContextFlags.Mark(tenant, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	sentTo := func(who auth.Principal) string {
		t.Helper()
		side, err := p.OpenSideThread(t.Context(), who, root.ID, platform.SideInput{Text: "go on"})
		if err != nil {
			t.Fatalf("%s's side thread: %v", who.Subject, err)
		}
		sessionAnswers(t, p, who, side.ID)
		all := c.requests("lead")
		return all[len(all)-1]
	}
	holds(t, "ada's own side thread", sentTo(admin), []string{"Plan the Globex renewal", "SECRET-41"}, nil)
	holds(t, "opal's side thread", sentTo(operator), []string{"Plan the Globex renewal", "used Ada's own account"}, []string{"SECRET-41"})
}

// texts is a request's messages, each as its role and its text.
func texts(req sdktypes.Request) []string {
	var out []string
	for _, m := range req.Messages.All() {
		out = append(out, fmt.Sprintf("%T %+v", m, m))
	}
	return out
}

// A side thread opened at a message goes on from there: its agent is sent
// the very request the session's agent was, up to that message, so the
// provider's cache serves it, and nothing the session went on to say. What
// is said in the side thread never reaches the session's agent.
func TestASideThreadGoesOnFromTheSessionsHistory(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("one"), say("two"), say("three"), say("aside"), say("four")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	second := await(t, p, says(t, p, root.ID, "What is the second step?"), runs.Completed)
	await(t, p, says(t, p, root.ID, "And the third?"), runs.Completed)

	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Through: second.ID, Text: "Why that one?"})
	if err != nil {
		t.Fatal(err)
	}
	if side.Thread.Fork.Through != second.ID || side.Thread.Session.Agent != "lead" {
		t.Fatalf("the side thread branched at %+v", side.Thread.Fork)
	}
	sessionAnswers(t, p, admin, side.ID)
	await(t, p, says(t, p, root.ID, "Continue."), runs.Completed)

	sent := c.rawRequests("lead")
	if len(sent) != 5 {
		t.Fatalf("%d requests, want 5", len(sent))
	}
	third, aside, fourth := sent[2], sent[3], sent[4]
	if !reflect.DeepEqual(third.Tools, aside.Tools) {
		t.Fatalf("the side thread is offered other tools: %+v, not %+v", aside.Tools, third.Tools)
	}
	// All the session's agent was sent before the third request's own words.
	main, branch := texts(third), texts(aside)
	shared := len(main) - 1
	if shared < 4 || len(branch) != len(main) || !slices.Equal(main[:shared], branch[:shared]) {
		t.Fatalf("the side thread does not go on from the session's own history:\n%s\n\n%s", strings.Join(main, "\n"), strings.Join(branch, "\n"))
	}
	holds(t, "the side thread's request", strings.Join(branch, "\n"), []string{"What is the second step?", "two", "Why that one?"}, []string{"And the third?", "three"})
	holds(t, "the session's next request", strings.Join(texts(fourth), "\n"), []string{"three", "Continue."}, []string{"Why that one?", "aside"})
}

// A side thread is with the session's own agent, the one its history is of.
func TestASideThreadIsWithTheSessionsAgent(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	if _, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Agent: "helper", Text: "go on"}); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("a side thread with another agent = %v", err)
	}
	if side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Agent: "lead", Text: "go on"}); err != nil || side.Agent != "lead" {
		t.Fatalf("a side thread with the session's agent = %q, %v", side.Agent, err)
	}
}

// A side thread opened at a message no one has answered yet is sent it too,
// by name.
func TestASideThreadOpensAtAMessage(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"lead": {say("one"), say("two"), say("aside")}, "helper": {say("x")}}}
	p := stage(t, c, platform.Config{})
	root := sharedSession(t, p)
	posted := post(t, p, operator, root.ID, platform.MessageInput{Text: "What about the discount?"})
	await(t, p, posted.Runs[0].ID, runs.Completed)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Through: posted.Message.ID, Text: "Is that wise?"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, side.ID)
	sent := c.requests("lead")
	holds(t, "the side thread's request", sent[len(sent)-1], []string{"one", "Opal: What about the discount?", "Is that wise?"}, []string{"two"})
}

// A side thread is a session, so its starter adds people to it, who then
// read all of it. Only someone who reads all it carries is added, and it
// stays private.
func TestPeopleAreAddedToASideThread(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Between us"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, side.ID)
	add := func(id, name string) error {
		t.Helper()
		cur, err := p.Threads.Get(tenant, id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.SetParticipants(t.Context(), admin, id, platform.ParticipantsUpdate{Version: cur.Version, Add: []threads.Participant{{Kind: threads.Person, Name: name}}})
		return err
	}
	stranger := auth.Principal{Tenant: tenant, Subject: "sam", Kind: auth.User, Roles: []auth.Role{auth.Operator}}
	seePeople(t, p, stranger)
	if err := add(side.ID, stranger.Subject); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("adding someone who does not read the session = %v", err)
	}
	if err := add(side.ID, operator.Subject); err != nil {
		t.Fatalf("adding opal: %v", err)
	}
	if !p.SeesSession(operator, side.ID) || p.SeesSession(otto, side.ID) {
		t.Fatal("the side thread is not read by its starter and opal alone")
	}
	reply := post(t, p, operator, side.ID, platform.MessageInput{Text: "I agree"})
	if len(reply.Runs) != 1 {
		t.Fatalf("opal's message in the side thread did %+v", reply)
	}
	await(t, p, reply.Runs[0].ID, runs.Completed)
	if got, _ := p.Threads.Get(tenant, side.ID); got.Visibility != threads.Private {
		t.Fatalf("the side thread is %s", got.Visibility)
	}

	// One that carries what its starter alone was shown takes no one else.
	for _, r := range sessionAnswers(t, p, admin, root.ID) {
		if err := p.ContextFlags.Mark(tenant, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	own, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, own.ID)
	if err := add(own.ID, operator.Subject); !errors.Is(err, threads.ErrInvalid) || !strings.Contains(err.Error(), "only its starter") {
		t.Fatalf("adding opal to a side thread that holds ada's private turn = %v", err)
	}
}

// A side thread starts with the session's files as they are, and changes
// its own copy alone.
func TestASideThreadHasItsOwnCopyOfTheFiles(t *testing.T) {
	p := start(t, call.Limits{})
	root := sharedSession(t, p)
	write := func(id, text string) {
		t.Helper()
		cur, err := p.WorkspaceFile(t.Context(), admin, id, "notes/plan.md")
		revision := ""
		if err == nil {
			revision = cur.Revision
		}
		if _, err := p.WriteWorkspaceFile(t.Context(), admin, id, platform.WorkspaceFileWrite{Path: "notes/plan.md", Content: text, Revision: revision}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(id string) string {
		t.Helper()
		f, err := p.WorkspaceFile(t.Context(), admin, id, "notes/plan.md")
		if err != nil {
			t.Fatal(err)
		}
		return f.Content
	}
	write(root.ID, "first")
	side, err := p.OpenSideThread(t.Context(), admin, root.ID, platform.SideInput{Text: "Try another plan"})
	if err != nil {
		t.Fatal(err)
	}
	sessionAnswers(t, p, admin, side.ID)
	if got := read(side.ID); got != "first" {
		t.Fatalf("the side thread starts with %q", got)
	}
	write(side.ID, "aside")
	write(root.ID, "second")
	if a, b := read(side.ID), read(root.ID); a != "aside" || b != "second" {
		t.Fatalf("the side thread holds %q, the session %q", a, b)
	}
}
