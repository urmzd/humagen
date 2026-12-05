package platform_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/journal"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	saigetypes "github.com/urmzd/saige/agent/types"
	"github.com/urmzd/saige/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestPersonalMemoryStaysWithOwnerAndNeedsSharedProjectOptIn(t *testing.T) {
	model := &sentLog{}
	p := startWith(t, platform.Config{Limits: call.Limits{}, AgentOptions: []native.Option{model.option()}})
	who := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
	personal, err := p.PersonalProject(who)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), tenant, govern, platform.ProjectInput{Name: "Shared"}); err != nil {
		t.Fatal(err)
	}
	owner := memory.PersonalOwner(who.Subject)
	note, err := p.Memory.Add(tenant, owner, "Prefer a brief executive summary", memory.Person, memory.Approved, who.Subject, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []auth.Principal{{Kind: auth.User, Tenant: tenant, Subject: "governor", Roles: []auth.Role{auth.Admin}}, {Kind: auth.Machine, Tenant: tenant, Subject: "ada", Scopes: []auth.Permission{auth.ProjectsGovern}}} {
		if p.Seer(other).MemoryOwner(owner) {
			t.Fatal("governance or machine credential granted private memory")
		}
	}
	// run is what the model was sent for one turn.
	run := func(id, project string) string {
		t.Helper()
		got, err := p.Converse(t.Context(), tenant, platform.Turn{ID: id, Agent: "lead", Text: "Hello", Project: project, Actor: platform.ActorOf(who)})
		if err != nil {
			t.Fatal(err)
		}
		done := await(t, p, got.ID, runs.Completed)
		// The run's record keeps the turn's text, never its person's own
		// layers: they were sent with the turn alone.
		if strings.Contains(wire.TextOf(done.Tag()), note.Text) || wire.EphemeralOf(done.Tag()) != "" {
			t.Fatalf("%s: the run's record keeps the person's own context", id)
		}
		return model.last()
	}
	if !strings.Contains(run("personal-context", personal.Name), note.Text) {
		t.Fatal("own personal context missing")
	}
	if sent := run("shared-without-opt-in", "Shared"); strings.Contains(sent, note.Text) {
		t.Fatal("private memory sent to shared project by default")
	}
	next := prefs.DefaultPersonal()
	next.UsePersonalMemoryInProjects = true
	next.Briefing = "Start with the conclusion"
	if _, err := p.Prefs.SetPersonal(tenant, who.Subject, next); err != nil {
		t.Fatal(err)
	}
	// A run of a shared project with no conversation is read by the
	// project's readers: the person's own layers stay out of it even with
	// the opt-in (TestOptedInNotesReachOnlyWhereThePersonAloneReads).
	if sent := run("shared-with-opt-in", "Shared"); strings.Contains(sent, note.Text) || strings.Contains(sent, next.Briefing) {
		t.Fatal("personal context sent to a run other people read")
	}
	if sent := run("own-with-briefing", personal.Name); !strings.Contains(sent, note.Text) || !strings.Contains(sent, next.Briefing) {
		t.Fatal("explicit personal context choices ignored")
	}
	before := notesOf(t, p.Memory, tenant, owner)[0].Uses
	if _, err := p.ProjectContextAs(t.Context(), who, personal.Name, projects.General, "lead"); err != nil {
		t.Fatal(err)
	}
	if notesOf(t, p.Memory, tenant, owner)[0].Uses != before {
		t.Fatal("preview increased use count")
	}
	if err := p.RemoveMemory(tenant, owner, note.ID); err != nil {
		t.Fatal(err)
	}
	if sent := run("after-personal-forget", personal.Name); strings.Contains(sent, note.Text) {
		t.Fatal("forgotten memory sent to later turn")
	}
}

// The security classification is durable before runtime acceptance. A failed
// flag write dispatches nothing, and a retry never rewrites the accepted input.
func TestPersonalContextClassificationFailsClosedAndSurvivesJournalExpiry(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := &faultyIn{Store: open(t)}
		provider := &privateContextWitness{Provider: script(say("Done.")), calls: make(chan struct{}, 10)}
		p := startWith(t, platform.Config{Backends: platform.Backends{State: st}, AgentOptions: []native.Option{native.WithProvider(native.ProviderOffline, func(native.Spec) (saigetypes.Provider, error) { return provider, nil })}})
		who := auth.Principal{Kind: auth.User, Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
		home, err := p.PersonalProject(who)
		if err != nil {
			t.Fatal(err)
		}
		note, err := p.Memory.Add(tenant, memory.PersonalOwner(who.Subject), "Prefer concise answers", memory.Person, memory.Approved, who.Subject, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		turn := platform.Turn{ID: "private-context-classification", Agent: "lead", Project: home.Name, Text: "Hello", Actor: platform.ActorOf(who)}
		st.fail("context.flags")
		if _, err := p.Converse(t.Context(), tenant, turn); err == nil {
			t.Fatal("failed classification admitted")
		}
		select {
		case <-provider.calls:
			t.Fatal("model saw notes without durable classification")
		default:
		}
		if notesOf(t, p.Memory, tenant, memory.PersonalOwner(who.Subject))[0].Uses != 0 {
			t.Fatal("refused turn counted as use")
		}
		st.fail("")
		run, err := p.Converse(t.Context(), tenant, turn)
		if err != nil {
			t.Fatal(err)
		}
		done := await(t, p, run.ID, runs.Completed)
		if wire.Meta(done.Tag())["_humagen.context.personal_memory"] != "true" || !p.ContextFlags.Has(tenant, done.ID) {
			t.Fatal("classification missing before model")
		}
		if _, err := p.Memory.Add(tenant, memory.PersonalOwner(who.Subject), "A later private note", memory.Person, memory.Approved, who.Subject, time.Now()); err != nil {
			t.Fatal(err)
		}
		joined, err := p.Converse(t.Context(), tenant, turn)
		if err != nil || joined.ID != done.ID || wire.TextOf(joined.Tag()) != wire.TextOf(done.Tag()) {
			t.Fatal("same ID changed accepted context")
		}
		if got := notesOf(t, p.Memory, tenant, memory.PersonalOwner(who.Subject))[0]; got.ID != note.ID || got.Uses != 1 {
			t.Fatalf("replay counted context twice: %+v", got)
		}
		if _, err := journal.Open(st, 1); err != nil {
			t.Fatal(err)
		}
		again, err := runs.Open(st)
		if err != nil {
			t.Fatal(err)
		}
		replayed, err := again.Get(tenant, done.ID)
		if err != nil || wire.Meta(replayed.Tag())["_humagen.context.personal_memory"] != "true" || !p.ContextFlags.Has(tenant, done.ID) {
			t.Fatal("journal expiry lost private classification")
		}
	})
}

// sentLog is a model that answers every turn and keeps what each was sent.
type sentLog struct {
	mu   sync.Mutex
	sent []string
}

func (l *sentLog) option() native.Option {
	return native.WithProvider(native.ProviderOffline, func(native.Spec) (saigetypes.Provider, error) {
		return &sentTo{Provider: script(say("Done.")), log: l}, nil
	})
}

func (l *sentLog) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.sent) == 0 {
		return ""
	}
	return l.sent[len(l.sent)-1]
}

type sentTo struct {
	saigetypes.Provider
	log *sentLog
}

func (s *sentTo) Stream(ctx context.Context, req saigetypes.Request) (<-chan saigetypes.Delta, error) {
	s.log.mu.Lock()
	s.log.sent = append(s.log.sent, fmt.Sprintf("%+v", req.Messages.All()))
	s.log.mu.Unlock()
	return s.Provider.Stream(ctx, req)
}

type privateContextWitness struct {
	saigetypes.Provider
	calls chan struct{}
}

func (p *privateContextWitness) Stream(ctx context.Context, request saigetypes.Request) (<-chan saigetypes.Delta, error) {
	p.calls <- struct{}{}
	return p.Provider.Stream(ctx, request)
}
