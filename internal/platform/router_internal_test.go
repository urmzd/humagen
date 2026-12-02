package platform

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/threads"
)

// A listened reply in a thread with no agents of its own asks only the best
// few agents search finds for it, as a message that names none does
// elsewhere, never every agent in the workspace: a reply no agent matches
// asks nobody.
func TestAListenedReplyAsksOnlyTheBestFewAgents(t *testing.T) {
	var asked atomic.Int32
	p, err := New(Config{Workspace: t.TempDir(), Router: func(string) join.Asker {
		return join.AskerFunc(func(_ context.Context, c join.Candidate, _ string) (join.Decision, error) {
			asked.Add(1)
			return join.Decision{Agent: c.Name}, nil
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	const tenant = "acme"
	for i := range 30 {
		spec := wire.AgentSpec{Name: fmt.Sprintf("agent-%02d", i), Model: "offline", Provider: "offline", SystemPrompt: "You help with the office."}
		if i < 2 {
			spec.SystemPrompt = "You answer renewal and invoice questions."
		}
		if _, err := p.Agents.Create(t.Context(), tenant, spec, "test"); err != nil {
			t.Fatal(err)
		}
	}
	cur, err := p.ProjectAgentsOf(tenant, projects.Root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetProjectAgents(t.Context(), tenant, projects.Root, projects.Writer{By: "root", Govern: true}, AgentsInput{Enable: []string{"*"}, Default: "*", Version: cur.Version}); err != nil {
		t.Fatal(err)
	}
	unrouted := threads.Thread{Project: projects.Root}

	p.callsFor(t.Context(), tenant, unrouted, "", "ok")
	if n := asked.Load(); n != 0 {
		t.Fatalf("a reply no agent matches asked %d agents", n)
	}
	p.callsFor(t.Context(), tenant, unrouted, Open, "and the renewal invoice?")
	if n := asked.Load(); n == 0 || n > join.Shortlist {
		t.Fatalf("a reply asked %d agents, want 1 to %d", n, join.Shortlist)
	}
}
