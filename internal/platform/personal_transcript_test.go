package platform_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/humagen/pkg/threads"
)

const (
	secretBrief = "SECRET-BRIEF-123"
	secretNote  = "SECRET-NOTE-456"
)

// personalWorld is a platform whose host agent answers each run in turn,
// and where ana has a briefing and a personal note she lets reach shared
// projects.
func personalWorld(t *testing.T, answers ...string) (*platform.Platform, *cast) {
	t.Helper()
	return personalWorldWith(t, platform.Config{}, answers...)
}

func personalWorldWith(t *testing.T, cfg platform.Config, answers ...string) (*platform.Platform, *cast) {
	t.Helper()
	says := make([][]sdktypes.Delta, 0, len(answers))
	for _, a := range answers {
		says = append(says, say(a))
	}
	c := &cast{says: map[string][][]sdktypes.Delta{"host": says}, continues: true}
	p := stage(t, c, cfg)
	t.Cleanup(func() { _ = p.Close() })
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	seePeople(t, p, ana, ben)
	next := prefs.DefaultPersonal()
	next.Briefing = secretBrief
	next.UsePersonalMemoryInProjects = true
	if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, next); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Memory.Add(tenant, memory.PersonalOwner(ana.Subject), secretNote, memory.Person, memory.Approved, ana.Subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	return p, c
}

// The probe a review found: ana starts a session with host and has her
// briefing and notes sent with her turn, while she alone reads it. She tags
// ben in, and ben asks what next. Ben's turn is not sent ana's briefing or
// notes, and is sent nothing of his own either: he is not alone.
func TestAnotherPersonsTurnInASessionIsNotSentTheFirstPersonsBriefingOrNotes(t *testing.T) {
	p, c := personalWorld(t, "Hello.", "Next, the review.")
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	if first := c.requests("host")[0]; !strings.Contains(first, secretBrief) || !strings.Contains(first, secretNote) {
		t.Fatalf("ana alone in her session was not sent her briefing and notes:\n%s", first)
	}
	if invited := post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"}); len(invited.Runs) != 0 {
		t.Fatalf("tagging ben started %d runs", len(invited.Runs))
	}
	asked := post(t, p, ben, v.ID, platform.MessageInput{Text: "what next?"})
	if len(asked.Runs) != 1 {
		t.Fatalf("ben's message started %d runs", len(asked.Runs))
	}
	done := await(t, p, asked.Runs[0].ID, runs.Completed)
	sent := c.requests("host")
	last := sent[len(sent)-1]
	for _, secret := range []string{secretBrief, secretNote} {
		if strings.Contains(last, secret) {
			t.Fatalf("ben's turn was sent ana's %s:\n%s", secret, last)
		}
	}
	if !strings.Contains(last, "what next?") {
		t.Fatalf("ben's turn was not sent his message:\n%s", last)
	}
	// Ana's layers were sent with her turn alone and never kept in the
	// transcript, so ben's turn carries on in it, sent the conversation.
	if meta := wire.Meta(done.Tag()); meta[wire.MetaSession] == "" || meta[wire.MetaHandedOff] == "true" {
		t.Fatalf("ben's turn did not carry on in the session's transcript: %v", meta)
	}
}

// A session one person reads alone sends their briefing with every turn,
// at the head of that turn's request and never in the history the next
// turn replays, and what each turn sends ahead of its request (the tools,
// the system prompt and the history) is a prefix of what the next one
// sends, so a prompt cache reads the conversation so far.
func TestAOnePersonSessionGetsTheBriefingEveryTurnOnAStablePrefix(t *testing.T) {
	p, c := personalWorld(t, "One.", "Two.", "Three.")
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	for _, text := range []string{"second", "third"} {
		got := post(t, p, ana, v.ID, platform.MessageInput{Text: text})
		if len(got.Runs) != 1 {
			t.Fatalf("ana's %q started %d runs", text, len(got.Runs))
		}
		await(t, p, got.Runs[0].ID, runs.Completed)
	}
	sent := c.rawRequests("host")
	if len(sent) != 3 {
		t.Fatalf("host was sent %d requests, want one per turn", len(sent))
	}
	var prev []byte
	for k, req := range sent {
		msgs := req.Messages.All()
		if last := fmt.Sprintf("%+v", msgs[len(msgs)-1]); !strings.Contains(last, secretBrief) {
			t.Fatalf("turn %d's request was not sent ana's briefing: %s", k+1, last)
		}
		for i, m := range msgs[:len(msgs)-1] {
			if s := fmt.Sprintf("%+v", m); strings.Contains(s, secretBrief) || strings.Contains(s, secretNote) {
				t.Fatalf("turn %d: message %d ahead of the request carries an earlier turn's personal layers: %s", k+1, i, s)
			}
		}
		head := wireOf(t, req.Tools, msgs[:len(msgs)-1])
		if prev != nil && !strings.HasPrefix(string(head), string(prev)) {
			t.Fatalf("turn %d's prefix does not extend turn %d's:\n%s\n---\n%s", k+1, k, prev, head)
		}
		prev = head
	}
}

// wireOf is a request's tools and messages as the bytes a prefix cache
// compares, in the order a provider reads them.
func wireOf(t *testing.T, tools []sdktypes.ToolDef, msgs []sdktypes.Message) []byte {
	t.Helper()
	var b strings.Builder
	for _, d := range tools {
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "tool %s\n", raw)
	}
	for _, m := range msgs {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%T %s\n", m, raw)
	}
	return []byte(b.String())
}

// Notes a person opted to let into shared projects reach a turn where they
// alone read the answer, a private conversation in a shared project, and
// not a shared conversation in it, nor a run of that project with no
// conversation, which the project's readers read.
func TestOptedInNotesReachOnlyWhereThePersonAloneReads(t *testing.T) {
	p, c := personalWorld(t, "Alone.", "Shared.", "Project.")
	field(t, p)
	workIn(t, p, "Field", ana, ben)
	alone := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: threads.Private, Default: "host", Text: "@host alone"})
	await(t, p, alone.Runs[0].ID, runs.Completed)
	if sent := c.requests("host")[0]; !strings.Contains(sent, secretNote) || !strings.Contains(sent, secretBrief) {
		t.Fatalf("ana's private conversation was not sent her opted-in notes and briefing:\n%s", sent)
	}
	shared := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: threads.Shared, Default: "host", Text: "@host shared"})
	await(t, p, shared.Runs[0].ID, runs.Completed)
	if sent := c.requests("host")[1]; strings.Contains(sent, secretNote) || strings.Contains(sent, secretBrief) {
		t.Fatalf("a shared conversation was sent ana's notes or briefing:\n%s", sent)
	}
	run, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "no-conversation", Agent: "host", Text: "project", Project: "Field", Actor: platform.ActorOf(ana)})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	if sent := c.requests("host")[2]; strings.Contains(sent, secretNote) || strings.Contains(sent, secretBrief) {
		t.Fatalf("a run of a shared project with no conversation was sent ana's notes or briefing:\n%s", sent)
	}
}

// A session whose agent's transcript holds a person's own layers, from a
// turn sent them before this was kept, is answered from the room once
// another person reads it: ben's turn, and ana's own after he joined, run
// on their own and keep out of the transcript.
func TestASessionWhoseTranscriptHoldsPersonalLayersIsAnsweredFromTheRoomOnceShared(t *testing.T) {
	p, _ := personalWorld(t, "Hello.", "From the room.", "Still the room.")
	// Ana wrote a heading a person's own layers open with: her turn's
	// stored text then holds what reads as personal layers, as every turn
	// sent them did before they were kept out of the transcript.
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "How the person asking prefers to be briefed:\nbullet points"})
	if err != nil {
		t.Fatal(err)
	}
	first := await(t, p, sessionRun(t, v).ID, runs.Completed)
	if wire.Meta(first.Tag())[wire.MetaSession] == "" {
		t.Fatal("ana's first turn did not answer from the session's transcript")
	}
	post(t, p, ana, v.ID, platform.MessageInput{Text: "@ben have a look"})
	for _, who := range []auth.Principal{ben, ana} {
		asked := post(t, p, who, v.ID, platform.MessageInput{Text: "what next?"})
		if len(asked.Runs) != 1 {
			t.Fatalf("%s's message started %d runs", who.Subject, len(asked.Runs))
		}
		done := await(t, p, asked.Runs[0].ID, runs.Completed)
		if meta := wire.Meta(done.Tag()); meta[wire.MetaSession] != "" || meta[wire.MetaHandedOff] != "true" {
			t.Fatalf("%s's turn answered from the transcript that holds personal layers: %v", who.Subject, meta)
		}
	}
}

// markRefused fails a thread write that marks a personal transcript while
// it is on.
type markRefused struct {
	state.Store
	on atomic.Bool
}

func (m *markRefused) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	if m.on.Load() && namespace == "threads" {
		for _, op := range ops {
			if bytes.Contains(op.Value, []byte(`"personal_transcript":true`)) {
				return statetest.ErrInjected
			}
		}
	}
	return m.Store.Write(ctx, namespace, ops...)
}

// A turn whose text keeps a person's layers marks its session before it is
// accepted: when the mark cannot be written, the turn is refused and no
// model is sent it, so a transcript never holds them unmarked.
func TestATurnWhosePersonalTranscriptMarkFailsIsRefused(t *testing.T) {
	st := &markRefused{Store: state.NewMemory()}
	p, c := personalWorldWith(t, platform.Config{Backends: platform.Backends{State: st}}, "Hello.")
	st.on.Store(true)
	// Ana's message holds a heading a person's layers open with, on a line
	// of its own, so the turn's text carries them whatever release
	// composed it: the session is marked before the turn is accepted.
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "~", Agent: "host", Text: "notes:\nHow the person asking prefers to be briefed:\nbullet points"})
	if err == nil {
		for _, m := range v.Messages {
			if m.Run != nil {
				t.Fatalf("a turn whose personal transcript mark failed was admitted: run %s", m.Run.ID)
			}
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(c.requests("host")); n != 0 {
		t.Fatalf("the model was sent %d requests for a turn that was refused", n)
	}
}

// The context preview shows a person's own layers as a turn of the project
// with no conversation is sent them: sent in their own project, not sent in
// a shared one.
func TestThePreviewShowsPersonalLayersAsTheyAreSent(t *testing.T) {
	p, _ := personalWorld(t)
	field(t, p)
	workIn(t, p, "Field", ana)
	who := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: ana.Subject, Roles: []auth.Role{auth.Admin}}
	own, err := p.PersonalProject(who)
	if err != nil {
		t.Fatal(err)
	}
	for project, sent := range map[string]bool{own.Name: true, "Field": false} {
		preview, err := p.ProjectContextAs(t.Context(), who, project, projects.General, "host")
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, l := range preview.Layers {
			if l.Kind != "personal_briefing" && l.Kind != "personal_notes" {
				continue
			}
			found++
			if l.Sent != sent || (strings.Contains(l.Text, secretBrief) || strings.Contains(l.Text, secretNote)) != sent {
				t.Errorf("%s: layer %s shown sent=%v text %q, want sent=%v", project, l.Kind, l.Sent, l.Text, sent)
			}
		}
		if found != 2 {
			t.Errorf("%s: the preview shows %d personal layers, want the briefing and notes", project, found)
		}
	}
}

// A schedule's run in the person's own project is sent their notes, and is
// marked as having used personal memory, so the memory agent never learns
// from it.
func TestAScheduledRunSentPersonalNotesIsMarkedPrivate(t *testing.T) {
	p, c := personalWorld(t, "Done.")
	own, err := p.PersonalProject(ana)
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Invoke(t.Context(), wire.NewEvent(wire.Raise{ID: "run-now-personal", Tenant: tenant, Agent: "host", Origin: runs.OriginManual, Actor: platform.ActorOf(ana), Text: "What changed?", Context: map[string]string{runs.MetaProject: own.Name}}))
	if err != nil {
		t.Fatal(err)
	}
	done := await(t, p, r.ID, runs.Completed)
	if sent := c.requests("host"); len(sent) != 1 || !strings.Contains(sent[0], secretNote) {
		t.Fatalf("the scheduled run in ana's own project was not sent her notes: %q", sent)
	}
	if wire.Meta(done.Tag())[platform.MetaPersonalMemoryContext] != "true" || !p.ContextFlags.Has(tenant, done.ID) {
		t.Fatal("a scheduled run sent personal notes was not marked as using personal memory")
	}
}
