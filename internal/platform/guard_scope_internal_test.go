package platform

import (
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// A call the platform makes for a session (its title) is scoped to the
// session's project only while the session has one and the person who
// started it is active. Nothing else gains a scope: a session with no
// project, a session that is not there, and a run that acts for nobody
// that no seated GitHub client raised.
func TestSessionAndClientModelScopesFailClosed(t *testing.T) {
	const tenant, project = "acme", "weather"
	shared := state.NewMemory()
	p, err := New(Config{Workspace: t.TempDir(), RequirePrimaryPerson: true, Backends: Backends{Shared: shared}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	owner, err := p.People.SignIn(t.Context(), tenant, "https://primary.example", "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	filed, err := p.Threads.Create(tenant, threads.Thread{ID: "th-0000000000000001", Project: project, CreatedBy: owner, Channel: "weather", Visibility: threads.Private, Participants: participantsNamed(owner)}, p.now())
	if err != nil {
		t.Fatal(err)
	}
	unfiled, err := p.Threads.Create(tenant, threads.Thread{ID: "th-0000000000000002", CreatedBy: owner, Channel: "general", Visibility: threads.Private, Participants: participantsNamed(owner)}, p.now())
	if err != nil {
		t.Fatal(err)
	}
	want := egressscope.Scope{Tenant: tenant, Project: project}
	if got := p.ModelEgressScope(withSessionModelScope(t.Context(), tenant, filed.ID)); got != want {
		t.Fatalf("session scope = %+v, want %+v", got, want)
	}
	for name, got := range map[string]egressscope.Scope{
		"no project":    p.ModelEgressScope(withSessionModelScope(t.Context(), tenant, unfiled.ID)),
		"no session":    p.ModelEgressScope(withSessionModelScope(t.Context(), tenant, "th-0000000000000009")),
		"other tenant":  p.ModelEgressScope(withSessionModelScope(t.Context(), "other", filed.ID)),
		"no session id": p.ModelEgressScope(withSessionModelScope(t.Context(), tenant, "")),
	} {
		if got != (egressscope.Scope{}) {
			t.Fatalf("%s: session scope = %+v", name, got)
		}
	}
	// A GitHub run that acts for nobody is its client's work; with no such
	// client seated, it sends nothing.
	tag := wire.NewEvent(wire.Raise{ID: "gh-orphan", Tenant: tenant, Agent: "lead", Origin: runs.OriginGitHub, Actor: event.Actor{ID: "octocat"}, At: p.now(), Context: map[string]string{runs.MetaThread: filed.ID, runs.MetaProject: project, runs.MetaClient: "gh-gone"}})
	id := runtime.RunID(tenant, tag.ID)
	if err := p.Runs.Record(id, tag, 1); err != nil {
		t.Fatal(err)
	}
	if r, err := p.Runs.Get(tenant, id); err != nil || r.Client != "gh-gone" || r.Project != project || r.Actor.User != "" {
		t.Fatalf("recorded %+v, %v", r, err)
	}
	if got := p.ModelEgressScope(isolation.WithRun(t.Context(), isolation.NewRun(nil, isolation.Request{Tenant: tenant, Run: id}, nil))); got != (egressscope.Scope{}) {
		t.Fatalf("a run no seated client owns received model scope %+v", got)
	}
	if err := people.DisableSignIn(t.Context(), shared, tenant, owner); err != nil {
		t.Fatal(err)
	}
	if got := p.ModelEgressScope(withSessionModelScope(t.Context(), tenant, filed.ID)); got != (egressscope.Scope{}) {
		t.Fatalf("an offboarded person's session kept model scope %+v", got)
	}
}
