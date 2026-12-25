package platform_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/connectors/cron"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/agentlooks"
	"github.com/urmzd/humagen/pkg/callpolicy"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/corpora"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

const (
	formerWriter  = "humagen-writer"
	formerAnalyst = "humagen-analyst"
	formerCoder   = "humagen-coder"
)

// formerWorkspace is a workspace as a release before the rename left it: the
// writer and the code agent under their former names, the code agent changed by
// a person, and every kind of setting made for it.
func formerWorkspace(t *testing.T, b platform.Backends) *platform.Platform {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	spec := func(name, prompt string) wire.AgentSpec {
		return wire.AgentSpec{Name: name, Provider: "offline", Model: "offline", SystemPrompt: prompt, Package: &wire.PackageBase{Name: "humagen/core", Version: "1"}}
	}
	for _, name := range []string{"humagen", formerWriter, formerCoder} {
		_, err := b.Agents.Create(ctx, tenant, spec(name, "Shipped."), "platform")
		must(err)
	}
	_, err := b.Agents.Revise(ctx, tenant, spec(formerCoder, "Use our style guide."), 1, "ada")
	must(err)
	_, err = b.Agents.Create(ctx, tenant, wire.AgentSpec{Name: "lead", Provider: "offline", Model: "offline", SystemPrompt: "Plan.", Access: wire.Access{Spawn: []string{formerCoder}}}, "ada")
	must(err)

	p := shipping(t, platform.Config{Backends: b})
	_, err = p.Operations.SetControl(tenant, formerCoder, operations.Control{Paused: true, Manager: "ada"}, 0, "ada", at)
	must(err)
	_, err = p.Operations.SetPolicy(tenant, operations.Policy{Scope: operations.Scope{Kind: "agent", Name: formerCoder}, Rules: map[operations.Category]operations.Level{operations.ExternalMessages: operations.Never}}, 0, "ada", at)
	must(err)
	_, err = p.CallPolicies.Put(tenant, callpolicy.Policy{Agent: formerCoder, Callers: callpolicy.Listed, Allow: []string{"lead"}, Approval: callpolicy.Never}, func(string) bool { return true }, "ada", at)
	must(err)
	_, err = p.CallPolicies.Put(tenant, callpolicy.Policy{Agent: "lead", Callers: callpolicy.Listed, Allow: []string{formerCoder}, Approval: callpolicy.Unlisted, Trusted: []string{formerCoder}}, func(string) bool { return true }, "ada", at)
	must(err)
	_, err = p.Policies.Put(tenant, policy.Policy{Scope: policy.Scope{Kind: policy.Agent, Name: formerCoder}, Period: policy.Day, MaxRuns: 7, Action: policy.Block}, "ada", at)
	must(err)
	govern := projects.Writer{By: "ada", Govern: true}
	_, err = p.SetProjectAgents(ctx, tenant, "~", govern, platform.AgentsInput{Allow: []string{"humagen", "lead", formerCoder}, Default: formerCoder})
	must(err)
	must(p.Projects.SetHome(tenant, formerCoder, projects.Root, govern, at, nil))
	_, err = p.CreateClient(ctx, tenant, "ada", platform.ClientInput{
		Client: clients.Client{Name: "slack", Surface: clients.Slack, Identity: clients.Identity{AppID: "A0CODE", Team: "T01ACME"}, Enabled: true, DefaultAgent: formerCoder, Bots: map[string]string{"U01CODE": formerCoder}},
		Token:  clients.SecretInput{Value: "xoxb-1"}, SigningSecret: clients.SecretInput{Value: "secret"},
	})
	must(err)
	_, err = p.RepoSettings.Put(tenant, "gh-1", reposettings.Settings{Repository: "acme/app", Agent: formerCoder}, 0, "ada", at)
	must(err)
	must(p.Schedules.Add(cron.Schedule{Name: "nightly", Expression: "0 3 * * *", Agent: formerCoder, Text: "Tidy up.", Tenant: tenant}, platform.About{}))
	// The clock's place in it, which names the version of its record.
	sched, err := p.SharedState().Lookup(ctx, "schedules", tenant, "nightly")
	must(err)
	must(p.SharedState().Write(ctx, "schedules", state.Put(tenant, "#cursor:nightly", must1(json.Marshal(map[string]any{"at": at, "version": sched.Version}))(t))))
	st := p.Settings(tenant)
	st.TitleAgent = formerWriter
	must(p.SetSettings(ctx, tenant, st))
	_, err = p.Corpora.Create(tenant, corpora.Corpus{Name: "hr", Owner: "ada", Readers: []corpora.Reader{{Kind: corpora.Person, Name: "ada"}}, Members: []corpora.Member{{Kind: corpora.Catalog, Name: "ledger"}}, Agents: []string{formerCoder}}, at)
	must(err)
	must(p.Evals.Put(tenant, evals.Suite{Name: "checks", Target: evals.Agent, Subject: formerCoder, Cases: []evals.Case{{ID: "c1", Input: "hello", Checks: []evals.Check{{Kind: evals.Contains, Value: "offline"}}}}}, false))
	_, err = p.AgentSkillDefaults.Set(tenant, formerCoder, 2, 0, []library.SkillRef{{ID: "style", Version: 1}})
	must(err)
	_, err = p.AgentLooks.Set(tenant, formerCoder, agentlooks.Look{DisplayName: "Barbara"}, nil)
	must(err)
	must(p.AgentColors.Choose(tenant, formerCoder, 75))
	for _, owner := range []string{formerCoder, memory.AgentOwnerIn("Field", formerCoder)} {
		_, err = p.Memory.Add(tenant, owner, "Tests run with make test, noted in "+owner, memory.Person, memory.Approved, "ada", at)
		must(err)
		_, err = p.Memory.Add(tenant, owner, "Maybe use tabs, noted in "+owner, memory.Person, memory.Pending, "ada", at)
		must(err)
	}
	return p
}

// everything is every record in the store, by namespace and key.
func everything(t *testing.T, st state.Store, namespaces ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, ns := range namespaces {
		recs, err := st.Load(t.Context(), ns)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			out[ns+" "+r.Tenant+"/"+r.Key] = string(r.Value)
		}
	}
	return out
}

var renamedNamespaces = []string{"operations", "callpolicy", "policy", "projects", "clients", "github_repo_settings", "schedules", "settings",
	"corpora", "evals", "library.agent_defaults", "agent-looks", "agent-colors", "drive.trees", "drive.versions", "drive.dir", "memory", "agents.version"}

// The migration moves an agent to its new name with its history and all the
// workspace set for it, tells first what it would do, and does it once.
func TestBuiltinRenameCarriesWhatWasSet(t *testing.T) {
	eachBackend(t, func(t *testing.T, b platform.Backends, _ func() platform.Backends) {
		ctx := t.Context()
		p := formerWorkspace(t, b)
		before := everything(t, p.SharedState(), renamedNamespaces...)
		was, err := p.Agents.History(ctx, tenant, formerCoder)
		if err != nil {
			t.Fatal(err)
		}

		would, err := p.RenameBuiltins(ctx, tenant, false)
		if err != nil {
			t.Fatal(err)
		}
		if after := everything(t, p.SharedState(), renamedNamespaces...); !reflect.DeepEqual(before, after) {
			t.Fatal("a dry run wrote to the store")
		}
		did, err := p.RenameBuiltins(ctx, tenant, true)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(would, did) {
			t.Fatalf("the dry run said %+v, and applying did %+v", would, did)
		}
		want := []platform.BuiltinRename{{Former: formerCoder, Current: "coder", Revisions: 2}, {Former: formerWriter, Current: "writer", Revisions: len(must1(p.Agents.History(ctx, tenant, formerWriter))(t))}}
		if !reflect.DeepEqual(did.Agents, want) || len(did.Left) != 0 || !slices.Equal(did.Callers, []string{"lead"}) {
			t.Fatalf("renamed %+v, left %+v, callers %v", did.Agents, did.Left, did.Callers)
		}

		// The agent, its history and who wrote it.
		now := must1(p.Agents.History(ctx, tenant, "coder"))(t)
		for i, r := range now {
			if r.CreatedBy != was[i].CreatedBy || !r.CreatedAt.Equal(was[i].CreatedAt) || r.Spec.SystemPrompt != was[i].Spec.SystemPrompt {
				t.Fatalf("revision %d = %+v, was %+v", i+1, r, was[i])
			}
		}
		if got := directory(t, p); !slices.Equal(got, []string{"coder", "humagen", "lead", "writer"}) {
			t.Fatalf("agents listed = %v", got)
		}

		// What limits it holds under either name.
		for _, name := range []string{"coder", formerCoder} {
			if c := must1(p.AgentControl(tenant, name))(t); !c.Paused || c.Manager != "ada" {
				t.Errorf("control of @%s = %+v", name, c)
			}
			if err := p.Available(tenant, "", name); err != nil {
				t.Errorf("@%s: %v", name, err)
			}
			pols, err := p.Policies.For(tenant, nil, name, "")
			if err != nil || len(pols) != 1 || pols[0].MaxRuns != 7 || pols[0].Scope.Name != name {
				t.Errorf("limits of @%s = %+v, %v", name, pols, err)
			}
			if !must1(p.Corpora.Get(tenant, "hr"))(t).Grants(name) {
				t.Errorf("@%s lost its document collection", name)
			}
			if d := must1(p.AgentSkillDefaults.Get(tenant, name))(t); d.Agent != name || d.AgentRevision != 2 || len(d.Skills) != 1 {
				t.Errorf("default skills of @%s = %+v", name, d)
			}
		}
		act, err := p.Operations.Policy(tenant, operations.Scope{Kind: "agent", Name: "coder"})
		if err != nil || act.Scope.Name != "coder" || act.Rules[operations.ExternalMessages] != operations.Never {
			t.Errorf("action policy = %+v, %v", act, err)
		}
		pol, stored, err := p.CallPolicies.Get(tenant, "coder")
		if err != nil || !stored || pol.Agent != "coder" || pol.Callers != callpolicy.Listed || !slices.Equal(pol.Allow, []string{"lead"}) {
			t.Errorf("call policy = %+v, %v, %v", pol, stored, err)
		}
		if lead, _, _ := p.CallPolicies.Get(tenant, "lead"); !lead.Admits("coder") || lead.NeedsApproval("coder") || !lead.Admits(formerCoder) {
			t.Errorf("@lead's call policy = %+v", lead)
		}

		// What names one agent names it by its name now.
		if got, _ := p.ProjectTree(tenant).DefaultOf(projects.Root); got != "coder" {
			t.Errorf("workspace default = %q", got)
		}
		cs := must1(p.Clients.List(tenant))(t)
		if len(cs) != 1 || cs[0].DefaultAgent != "coder" || cs[0].Bots["U01CODE"] != "coder" || !cs[0].Routes(formerCoder) || cs[0].Routes("lead") {
			t.Errorf("connections = %+v", cs)
		}
		if s := must1(p.RepoSettings.Get(tenant, "gh-1", "acme/app"))(t); s.Agent != "coder" {
			t.Errorf("repository settings = %+v", s)
		}
		if s, paused, err := p.Schedules.Get(tenant, "nightly"); err != nil || paused || s.Agent != "coder" {
			t.Errorf("schedule = %+v, %v", s, err)
		}
		// The clock goes on from where it was, so nothing due is missed.
		var cursor struct{ Version int64 }
		if err := json.Unmarshal(must1(p.SharedState().Lookup(ctx, "schedules", tenant, "#cursor:nightly"))(t).Value, &cursor); err != nil {
			t.Fatal(err)
		}
		if rec := must1(p.SharedState().Lookup(ctx, "schedules", tenant, "nightly"))(t); cursor.Version != rec.Version {
			t.Errorf("the clock's place names version %d of the schedule, which is at %d", cursor.Version, rec.Version)
		}
		if got := p.Settings(tenant).TitleAgent; got != "writer" {
			t.Errorf("title agent = %q", got)
		}
		if s := must1(p.Evals.Get(tenant, "checks"))(t); s.Subject != "coder" {
			t.Errorf("evaluation suite = %+v", s)
		}
		if l := must1(p.AgentLooks.Get(tenant, []string{"coder", formerCoder}))(t); l["coder"].DisplayName != "Barbara" || len(l) != 1 {
			t.Errorf("looks = %+v", l)
		}
		if h := must1(p.AgentColors.Assign(tenant, []string{"coder"}))(t); h["coder"] != 75 {
			t.Errorf("color = %v", h)
		}
		for project, notes := range map[string]string{"": "coder", "Field": "agent:Field/coder"} {
			got := must1(p.Memory.List(tenant, memory.AgentOwnerIn(project, "coder")))(t)
			if len(got) != 2 || !strings.HasPrefix(got[0].Text, "Tests run with make test") || got[1].Status != memory.Pending {
				t.Errorf("notes kept for %s = %+v", notes, got)
			}
			if left := must1(p.Memory.List(tenant, memory.AgentOwnerIn(project, formerCoder)))(t); len(left) != 0 {
				t.Errorf("notes left under the former name = %+v", left)
			}
		}

		// A conversation begun under the former name has the same memory,
		// and calls under it are held to the same policy.
		if got := p.NotesAgent(tenant, formerCoder); got != "coder" {
			t.Errorf("the memory of @%s is @%s's", formerCoder, got)
		}
		if err := p.Memory.SetOff(tenant, "coder", true); err != nil {
			t.Fatal(err)
		}
		held := must1(p.SetCallPolicy(ctx, tenant, formerCoder, "ada", callpolicy.Policy{Callers: callpolicy.Nobody, Approval: callpolicy.Never}))(t)
		if held.Agent != "coder" || must1(p.CallPolicy(ctx, tenant, "coder"))(t).Callers != callpolicy.Nobody || must1(p.CallPolicy(ctx, tenant, formerCoder))(t).Callers != callpolicy.Nobody {
			t.Errorf("a call policy set under the former name = %+v", held)
		}
		for _, m := range p.MemoryMounts(runs.Run{ID: "r1", Tenant: tenant, Agent: formerCoder}) {
			if m.Tree.Agent != "" {
				t.Errorf("a run as @%s mounts %+v, though its memory is off", formerCoder, m.Tree)
			}
		}

		// Again finds the first one's work.
		once := everything(t, p.SharedState(), renamedNamespaces...)
		again, err := p.RenameBuiltins(ctx, tenant, true)
		if err != nil || again.Changes() != 0 || !reflect.DeepEqual(once, everything(t, p.SharedState(), renamedNamespaces...)) {
			t.Fatalf("a second apply = %+v, %v", again, err)
		}
	})
}

// must1 is a value and an error read in one call.
func must1[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// A name that one of the workspace's agents or people has stays theirs: the
// built-in agent keeps its former one, with everything set for it.
func TestBuiltinRenameLeavesATakenName(t *testing.T) {
	b := platform.Backends{State: state.NewMemory(), Agents: wire.NewMemoryAgents()}
	p := formerWorkspace(t, b)
	if _, err := p.Agents.Create(t.Context(), tenant, wire.AgentSpec{Name: "coder", Provider: "offline", Model: "offline", SystemPrompt: "Ours."}, "ada"); err != nil {
		t.Fatal(err)
	}
	rep, err := p.RenameBuiltins(t.Context(), tenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Left) != 1 || rep.Left[0].Former != formerCoder || !strings.Contains(rep.Left[0].Why, "its own agent called @coder") {
		t.Fatalf("left = %+v", rep.Left)
	}
	if len(rep.Agents) != 1 || rep.Agents[0].Current != "writer" {
		t.Fatalf("renamed = %+v", rep.Agents)
	}
	if ours := must1(p.Agents.Get(t.Context(), tenant, "coder", 0))(t); ours.Spec.SystemPrompt != "Ours." {
		t.Fatalf("the workspace's own @coder = %+v", ours)
	}
	if c := must1(p.AgentControl(tenant, "coder"))(t); c.Paused {
		t.Fatalf("the workspace's own @coder took on the built-in one's pause: %+v", c)
	}
	if c := must1(p.AgentControl(tenant, formerCoder))(t); !c.Paused {
		t.Fatal("@humagen-coder is no longer paused")
	}
}

// A setting already kept for the new name is somebody's: the agent it would
// replace is left whole, and nothing of it is written.
func TestBuiltinRenameNeverReplacesASetting(t *testing.T) {
	b := platform.Backends{State: state.NewMemory(), Agents: wire.NewMemoryAgents()}
	p := formerWorkspace(t, b)
	if _, err := p.CallPolicies.Put(tenant, callpolicy.Policy{Agent: "coder", Callers: callpolicy.Nobody, Approval: callpolicy.Never}, func(string) bool { return true }, "bo", time.Now()); err != nil {
		t.Fatal(err)
	}
	rep, err := p.RenameBuiltins(t.Context(), tenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Left) != 1 || rep.Left[0].Former != formerCoder || !strings.Contains(rep.Left[0].Why, "call policies") {
		t.Fatalf("left = %+v", rep.Left)
	}
	for key, value := range everything(t, p.SharedState(), "operations", "schedules", "policy") {
		var v any
		if json.Unmarshal([]byte(value), &v) == nil && strings.Contains(value, `"coder"`) {
			t.Errorf("%s was written: %s", key, value)
		}
	}
}
