package platform_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/isolation/isolationtest"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// searchAs is what memory_search answers a run.
func searchAs(t *testing.T, p *platform.Platform, run runs.Run, query string) string {
	t.Helper()
	req := runtime.Request{RunID: run.ID, Tenant: tenant, Definition: native.Revision{Spec: native.Spec{Name: run.Agent}, Version: wire.VersionOf(1)}}
	out, err := use(t, p, req, platform.ToolMemorySearch, map[string]any{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// givenOwnMemory reports whether a run's instance is given anyone's personal
// memory.
func givenOwnMemory(p *platform.Platform, run runs.Run) bool {
	return slices.ContainsFunc(p.MemoryMounts(run), func(m drive.Mount) bool { return m.Tree.Kind == drive.PersonKind })
}

func readPolicy(t *testing.T, p *platform.Platform, rules map[operations.Category]operations.Level) {
	t.Helper()
	scope := operations.Scope{Kind: "workspace"}
	cur, err := p.Operations.Policy(tenant, scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Operations.SetPolicy(tenant, operations.Policy{Scope: scope, Rules: rules}, cur.Version, "ada", time.Now()); err != nil {
		t.Fatal(err)
	}
}

// memory_search and a run's memory files hold a person's own notes only
// where that person alone reads the answer, as the turn's context does: not
// in a shared conversation, nor once a private one is shared, nor in a
// project's run with no conversation. What the project keeps is still found.
func TestARunReadsPersonalNotesOnlyWhereThePersonAloneReads(t *testing.T) {
	p, _ := personalWorld(t, "Alone.", "Shared.", "Project.", "Alone again.")
	field(t, p)
	workIn(t, p, "Field", ana, ben)
	if _, err := p.Memory.Add(tenant, memory.ProjectOwner("Field"), "PROJECT-NOTE-789", memory.Person, memory.Approved, ana.Subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	const query = secretNote + " PROJECT-NOTE-789"
	check := func(name string, run runs.Run, personal bool) {
		t.Helper()
		out := searchAs(t, p, run, query)
		if strings.Contains(out, secretNote) != personal {
			t.Errorf("%s: personal note found = %v, want %v: %s", name, !personal, personal, out)
		}
		if !strings.Contains(out, "PROJECT-NOTE-789") {
			t.Errorf("%s: the project's note was not found: %s", name, out)
		}
		if givenOwnMemory(p, run) != personal {
			t.Errorf("%s: personal memory files given = %v, want %v", name, !personal, personal)
		}
	}
	alone := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: threads.Private, Default: "host", Text: "@host alone"})
	private := await(t, p, alone.Runs[0].ID, runs.Completed)
	check("private", private, true)
	shared := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: threads.Shared, Default: "host", Text: "@host shared"})
	check("shared", await(t, p, shared.Runs[0].ID, runs.Completed), false)
	run, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "no-conversation", Agent: "host", Text: "project", Project: "Field", Actor: platform.ActorOf(ana)})
	if err != nil {
		t.Fatal(err)
	}
	check("no conversation", await(t, p, run.ID, runs.Completed), false)

	// The rule is read at each call, not kept from the run's start.
	post(t, p, ana, alone.Thread.ID, platform.MessageInput{Text: "@ben have a look"})
	check("private, then shared", private, false)

	// The opt-in is still needed where the person is alone.
	again := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: threads.Private, Default: "host", Text: "@host alone again"})
	opted := await(t, p, again.Runs[0].ID, runs.Completed)
	check("private with the opt-in", opted, true)
	if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, prefs.DefaultPersonal()); err != nil {
		t.Fatal(err)
	}
	check("private without the opt-in", opted, false)
}

// A run an agent called acts for that agent and not for a person, so it is
// given no one's own notes, in a private session or a shared one. The agent's
// and the project's memory it is given do not change, and the session's own
// run is given its person's notes only while the session is theirs alone.
func TestACalledRunIsGivenNoPersonalNotes(t *testing.T) {
	c := entryCast([][]sdktypes.Delta{agentCall("ask-ops", "ops", "Check deploy", "Why did the deploy fail?"), say("Done.")}, map[string][][]sdktypes.Delta{"ops": {say("A migration.")}})
	p := stageEntry(t, c)
	seePeople(t, p, ana, ben)
	next := prefs.DefaultPersonal()
	next.UsePersonalMemoryInProjects = true
	if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, next); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Memory.Add(tenant, memory.PersonalOwner(ana.Subject), secretNote, memory.Person, memory.Approved, ana.Subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Text: "Why did the deploy fail?"})
	if err != nil {
		t.Fatal(err)
	}
	root := await(t, p, sessionRun(t, v).ID, runs.Completed)
	child := called(t, p, root.ID, "ops", runs.Completed)
	check := func(name string, private bool) {
		t.Helper()
		if got := strings.Contains(searchAs(t, p, root, secretNote), secretNote); got != private || givenOwnMemory(p, root) != private {
			t.Errorf("%s: the session's run finds ana's note = %v, want %v", name, got, private)
		}
		if strings.Contains(searchAs(t, p, child, secretNote), secretNote) {
			t.Errorf("%s: a called run found ana's note", name)
		}
		var dirs []string
		for _, m := range p.MemoryMounts(child) {
			dirs = append(dirs, m.Dir)
		}
		if !slices.Equal(dirs, []string{"project/memory/ops", "project/memory/@project"}) {
			t.Errorf("%s: a called run is given %v", name, dirs)
		}
	}
	check("private", true)
	post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"})
	check("shared", false)
}

// memory_search leaves out a note past its expiry, as a turn's context does,
// and expired notes take no place among the hits.
func TestMemorySearchLeavesOutExpiredNotes(t *testing.T) {
	p, _ := personalWorld(t, "Hello.")
	home, err := p.PersonalProject(ana)
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "expired", Agent: "host", Text: "Hello", Project: home.Name, Actor: platform.ActorOf(ana)})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, r.ID, runs.Completed)
	var changes []drive.Change
	note := func(id string, expires time.Time) {
		changes = append(changes, drive.Change{Path: memory.NotePath(id), Data: fmt.Appendf(nil, "---\nkind: fact\nexpires_at: %s\n---\nquarterly marker %s\n", expires.UTC().Format(time.RFC3339Nano), id)})
	}
	// More expired notes than one answer holds, sorted before the live one.
	for i := range 25 {
		note(fmt.Sprintf("a-old-%02d", i), time.Now().Add(-time.Hour))
	}
	note("z-live", time.Now().Add(time.Hour))
	if _, err := p.Drive.Commit(t.Context(), tenant, p.MemoryActor(ana), drive.Person(ana.Subject), drive.CommitInput{Base: drive.Head, Changes: changes, By: ana.Subject, Origin: "api"}); err != nil {
		t.Fatal(err)
	}
	if out := searchAs(t, p, run, "quarterly marker"); strings.Contains(out, "a-old") || !strings.Contains(out, "z-live") {
		t.Fatalf("memory_search = %s", out)
	}
}

// The read policy that withholds notes from a turn's context holds
// memory_search too, and the policy for other actions still does.
func TestMemorySearchFollowsTheReadPolicy(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rules map[operations.Category]operations.Level
		want  runs.Status
		found bool
	}{
		{"allow", map[operations.Category]operations.Level{operations.ReadContext: operations.Allow}, runs.Completed, true},
		{"ask", map[operations.Category]operations.Level{operations.ReadContext: operations.Ask}, runs.Parked, false},
		{"never", map[operations.Category]operations.Level{operations.ReadContext: operations.Never}, runs.Completed, false},
		{"other never", map[operations.Category]operations.Level{operations.ReadContext: operations.Allow, operations.Other: operations.Never}, runs.Completed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &cast{continues: true, tools: map[string][]string{"host": {platform.ToolMemorySearch}}, says: map[string][][]sdktypes.Delta{"host": {
				agenttest.ToolCallResponse("find", platform.ToolMemorySearch, map[string]any{"query": "quarterly"}), say("Done."),
			}}}
			p := stage(t, c, platform.Config{})
			setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
			seePeople(t, p, ana)
			n, err := p.Memory.Add(tenant, memory.PersonalOwner(ana.Subject), "The quarterly review is in March.", memory.Person, memory.Approved, ana.Subject, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			readPolicy(t, p, tc.rules)
			home, err := p.PersonalProject(ana)
			if err != nil {
				t.Fatal(err)
			}
			r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "policy", Agent: "host", Text: "When is it?", Project: home.Name, Actor: platform.ActorOf(ana)})
			if err != nil {
				t.Fatal(err)
			}
			await(t, p, r.ID, tc.want)
			sent := c.requests("host")
			if tc.want == runs.Completed && len(sent) != 2 {
				t.Fatalf("the model was asked %d times", len(sent))
			}
			// A hit names the note's file, which the turn's context never does.
			if found := strings.Contains(sent[len(sent)-1], memory.NotePath(n.ID)); found != tc.found {
				t.Fatalf("the note was found = %v, want %v:\n%s", found, tc.found, sent[len(sent)-1])
			}
		})
	}
}

// What memory_search found while a person was alone goes with that turn only:
// the session's transcript keeps the answer and not the tool's result, so
// neither the person's next turn nor the first turn of someone who joins is
// sent the note's file.
func TestAMemorySearchResultIsNotSentWithALaterTurn(t *testing.T) {
	for _, next := range []auth.Principal{ana, ben} {
		t.Run(next.Subject, func(t *testing.T) {
			c := &cast{continues: true, tools: map[string][]string{"host": {platform.ToolMemorySearch}}, says: map[string][][]sdktypes.Delta{"host": {
				agenttest.ToolCallResponse("find", platform.ToolMemorySearch, map[string]any{"query": secretNote}), say("Found."), say("Next."),
			}}}
			p := stage(t, c, platform.Config{})
			setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
			seePeople(t, p, ana, ben)
			chosen := prefs.DefaultPersonal()
			chosen.UsePersonalMemoryInProjects = true
			if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, chosen); err != nil {
				t.Fatal(err)
			}
			n, err := p.Memory.Add(tenant, memory.PersonalOwner(ana.Subject), secretNote, memory.Person, memory.Approved, ana.Subject, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "hello"})
			if err != nil {
				t.Fatal(err)
			}
			await(t, p, sessionRun(t, v).ID, runs.Completed)
			if next.Subject != ana.Subject {
				post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"})
			}
			asked := post(t, p, next, v.ID, platform.MessageInput{Text: "what next?"})
			await(t, p, asked.Runs[0].ID, runs.Completed)
			sent := c.requests("host")
			if len(sent) != 3 || !strings.Contains(sent[1], n.ID) {
				t.Fatalf("the search did not answer in the first turn: %d requests", len(sent))
			}
			if !strings.Contains(sent[2], "Found.") || strings.Contains(sent[2], n.ID) {
				t.Fatalf("the later turn was sent:\n%s", sent[2])
			}
			if next.Subject == ben.Subject && strings.Contains(sent[2], secretNote) {
				t.Fatalf("ben's turn was sent ana's note:\n%s", sent[2])
			}
		})
	}
}

// A run given its person's memory files says so after the conversation is
// shared, to that person; anyone else is told only that a tree is hidden.
func TestAPastRunStillShowsTheMemoryItWasGivenOnceShared(t *testing.T) {
	c := &cast{continues: true, says: map[string][][]sdktypes.Delta{"host": {say("Hello.")}}}
	p := stage(t, c, platform.Config{Sandbox: isolation.Sandbox{Leaser: &isolationtest.Leaser{Dir: t.TempDir()}, Name: "test"}})
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	seePeople(t, p, ana, ben)
	chosen := prefs.DefaultPersonal()
	chosen.UsePersonalMemoryInProjects = true
	if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, chosen); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Memory.Add(tenant, memory.PersonalOwner(ana.Subject), secretNote, memory.Person, memory.Approved, ana.Subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, sessionRun(t, v).ID, runs.Completed)
	req := runtime.Request{RunID: run.ID, Tenant: tenant, Definition: native.Revision{Spec: native.Spec{Name: "host"}, Version: wire.VersionOf(1)}}
	// lease gives the run an instance and lists its own memory files.
	lease := func() string {
		t.Helper()
		ctx, claim := p.Claim(t.Context(), req)
		out, err := useIn(t, ctx, p, req, platform.ToolShell, map[string]any{"command": "ls -R ../me ../project"})
		if err != nil {
			t.Fatal(err)
		}
		if err := claim.Release(t.Context()); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := lease(); !strings.Contains(out, "notes") {
		t.Fatalf("ana's notes are not in her private run's instance: %s", out)
	}
	post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"})
	for _, who := range []auth.Principal{ana, ben} {
		view, err := p.ConversationMemories(t.Context(), who, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		shown, hidden := false, 0
		for _, r := range view.Runs {
			hidden += r.Hidden
			for _, tr := range r.Trees {
				shown = shown || tr.Kind == string(drive.PersonKind) && tr.Installed
			}
		}
		if own := who.Subject == ana.Subject; shown != own || (hidden == 0) != own {
			t.Errorf("%s: personal tree shown = %v, hidden = %d", who.Subject, shown, hidden)
		}
	}
	if out := lease(); strings.Contains(out, "notes") {
		t.Fatalf("ana's notes are in an instance leased once ben reads the session: %s", out)
	}
}

// A run's memory files leave out expired notes, and hold none where the read
// policy asks or refuses. What was withheld is neither deleted nor
// overwritten when the run ends, and what the run wrote beside it is kept.
func TestInstalledMemoryLeavesOutExpiredAndWithheldNotes(t *testing.T) {
	for _, level := range []operations.Level{operations.Allow, operations.Ask, operations.Never} {
		t.Run(string(level), func(t *testing.T) {
			p, _ := personalWorld(t, "Hello.")
			home, err := p.PersonalProject(ana)
			if err != nil {
				t.Fatal(err)
			}
			r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "files", Agent: "host", Text: "Hello", Project: home.Name, Actor: platform.ActorOf(ana)})
			if err != nil {
				t.Fatal(err)
			}
			run := await(t, p, r.ID, runs.Completed)
			old, live := memory.NotePath("old"), memory.NotePath("live")
			file := func(at time.Time, text string) []byte {
				return fmt.Appendf(nil, "---\nkind: fact\nexpires_at: %s\n---\n%s\n", at.UTC().Format(time.RFC3339Nano), text)
			}
			mine := drive.Person(ana.Subject)
			if _, err := p.Drive.Commit(t.Context(), tenant, p.MemoryActor(ana), mine, drive.CommitInput{Base: drive.Head, By: ana.Subject, Origin: "api", Changes: []drive.Change{
				{Path: old, Data: file(time.Now().Add(-time.Hour), "old")}, {Path: live, Data: file(time.Now().Add(time.Hour), "live")},
			}}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.Memory.Add(tenant, memory.ProjectOwner(""), "Shared fact.", memory.Person, memory.Approved, ana.Subject, time.Now()); err != nil {
				t.Fatal(err)
			}
			readPolicy(t, p, map[operations.Category]operations.Level{operations.ReadContext: level})
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			target := drive.RootTarget(root)
			installed, err := p.InstallMemory(t.Context(), run, target, nil)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]bool{}
			for _, dir := range []string{"me", "project"} {
				if err := target.Walk(dir, func(name string, _ int64) error { files[name] = true; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			if files["me/memory/"+old] || files["me/memory/"+live] != (level == operations.Allow) || level != operations.Allow && len(files) != 0 {
				t.Fatalf("installed %v", files)
			}

			// The run writes over the note it was not given, and a new one.
			for name, text := range map[string]string{old: "over", memory.NotePath("new"): "new"} {
				if err := target.WriteFile("me/memory/"+name, []byte(text)); err != nil {
					t.Fatal(err)
				}
			}
			done, err := p.FinishMemory(t.Context(), run, installed, target)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(done, func(f drive.Finished) bool { return slices.Contains(f.Dropped, old) }) {
				t.Errorf("the write over a withheld note is not reported: %+v", done)
			}
			for path, want := range map[string]string{old: "old", live: "live", memory.NotePath("new"): "new"} {
				b, _, err := p.Drive.ReadFile(t.Context(), tenant, p.MemoryActor(ana), mine, 0, path)
				if err != nil || !strings.Contains(string(b), want) {
					t.Errorf("%s = %q, %v", path, b, err)
				}
			}
		})
	}
}
