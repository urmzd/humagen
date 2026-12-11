package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/provider/openai"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/knowledge"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

type setupFault struct {
	state.Store
	mu         sync.Mutex
	operations int
	fail       bool
}

func (s *setupFault) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	s.mu.Lock()
	// Writes to the tenant "" are the store's own bookkeeping (its tenant
	// directory and conversion marker), not a step of the setup.
	if namespace == "operations" && slices.ContainsFunc(ops, func(op state.Op) bool { return op.Tenant != "" }) {
		s.operations++
		if s.fail && s.operations == 2 {
			s.fail = false
			s.mu.Unlock()
			return statetest.ErrInjected
		}
	}
	s.mu.Unlock()
	return s.Store.Write(ctx, namespace, ops...)
}
func setupPlan(name string) platform.AgentSetupPlan {
	return platform.AgentSetupPlan{Spec: wire.AgentSpec{Name: name, Provider: "openai", Model: "gpt-4o-mini", SystemPrompt: "Help the company."}, Project: "~", Rules: map[operations.Category]operations.Level{operations.Other: operations.Ask}}
}
func publishedSetupSkill(t *testing.T, p *platform.Platform, tools []string) platform.AgentSkillRef {
	t.Helper()
	scope := library.Scope{Kind: "workspace"}
	draft, err := p.SkillLibrary.Draft(tenant, admin.Subject, scope, library.Definition{Skill: projects.Skill{Name: "setup-checklist", Description: "Review native setup", Instructions: "FOLLOW THE EXACT PUBLISHED SETUP CHECKLIST"}, Tools: tools}, 0, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SkillLibrary.Tested(tenant, scope, draft.Name, draft.Version, "trusted-published-fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SkillLibrary.Publish(tenant, admin.Subject, scope, draft.Name, draft.Version, time.Now()); err != nil {
		t.Fatal(err)
	}
	return platform.AgentSkillRef{ID: draft.ID, Version: draft.Version}
}

func TestAgentSetupResumesAfterRegistryCreationAndNeverHijacksExistingNames(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := &setupFault{Store: open(t), fail: true}
		p, err := platform.New(platform.Config{Workspace: t.TempDir(), Backends: platform.Backends{State: st}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		plan := setupPlan("draft")
		plan.Skills = []platform.AgentSkillRef{publishedSetupSkill(t, p, []string{})}
		saved, err := p.CreateAgentSetup(t.Context(), admin, plan)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Phase != "skills" || saved.Problem == "" {
			t.Fatalf("saved partial=%+v", saved)
		}
		bindings, err := p.AgentSkills(tenant, "draft")
		if err != nil || bindings.Version == 0 || len(bindings.Skills) != 1 || saved.SkillBindingsVersion != bindings.Version {
			t.Fatalf("skill phase=%+v,%v", bindings, err)
		}
		first, err := p.Agents.Get(t.Context(), tenant, "draft", 0)
		if err != nil {
			t.Fatal(err)
		}
		if !paused(t, p, tenant, "draft") {
			t.Fatal("partially configured draft is active")
		}
		if _, err := p.Invoke(t.Context(), tag("ordinary-draft", "draft")); !errors.Is(err, operations.ErrPaused) {
			t.Fatalf("ordinary draft invocation=%v", err)
		}
		resumed, err := p.ResumeAgentSetup(t.Context(), admin, "draft")
		if err != nil || resumed.Phase != "configured" || resumed.SkillBindingsVersion != bindings.Version {
			t.Fatalf("resume=%+v,%v", resumed, err)
		}
		after, _ := p.Agents.Get(t.Context(), tenant, "draft", 0)
		if after.Rev != first.Rev || after.Hash != first.Hash {
			t.Fatal("resume duplicated or revised the registry entry")
		}
		other := admin
		other.Subject = "ben"
		if _, err := p.AgentSetup(other, "draft"); !errors.Is(err, operations.ErrNotFound) {
			t.Fatalf("foreign setup=%v", err)
		}
		if _, err := p.CreateAgentBy(t.Context(), other, setupPlan("DRAFT").Spec); !errors.Is(err, operations.ErrConflict) {
			t.Fatalf("normalized reservation=%v", err)
		}
		oldSpec := setupPlan("existing").Spec
		original, err := p.CreateAgentBy(t.Context(), other, oldSpec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.CreateAgentSetup(t.Context(), admin, setupPlan("existing")); !errors.Is(err, wire.ErrConflict) {
			t.Fatalf("existing name=%v", err)
		}
		kept, _ := p.Agents.Get(t.Context(), tenant, "existing", 0)
		if kept.Hash != original.Hash || paused(t, p, tenant, "existing") {
			t.Fatal("losing setup changed the existing agent")
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		restarted, err := platform.New(platform.Config{Workspace: t.TempDir(), Backends: platform.Backends{State: st, Agents: p.Agents}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = restarted.Close() }()
		loaded, err := restarted.AgentSetup(admin, "draft")
		if err != nil || loaded.Phase != "configured" || loaded.RevisionHash != first.Hash {
			t.Fatalf("restart=%+v,%v", loaded, err)
		}
		if _, err := restarted.Invoke(t.Context(), tag("restart-draft", "draft")); !errors.Is(err, operations.ErrPaused) {
			t.Fatalf("restart admission=%v", err)
		}
	})
}
func TestAgentSetupNormalCreateRaceKeepsTheWinningAgentUnchanged(t *testing.T) {
	for i := 0; i < 8; i++ {
		p, err := platform.New(platform.Config{Workspace: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("race-%d", i)
		plan := setupPlan(name)
		other := admin
		other.Subject = "ben"
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var normalErr, setupErr error
		go func() { defer wg.Done(); <-start; _, normalErr = p.CreateAgentBy(t.Context(), other, plan.Spec) }()
		go func() { defer wg.Done(); <-start; _, setupErr = p.CreateAgentSetup(t.Context(), admin, plan) }()
		close(start)
		wg.Wait()
		rev, err := p.Agents.Get(t.Context(), tenant, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if normalErr == nil {
			if setupErr == nil || rev.CreatedBy != other.Subject || paused(t, p, tenant, name) {
				t.Fatalf("normal winner was changed: %v,%v,%+v", normalErr, setupErr, rev)
			}
		} else if setupErr != nil {
			t.Fatalf("neither create won: %v,%v", normalErr, setupErr)
		}
		_ = p.Close()
	}
}
func TestAgentSetupDryRunUsesRealAdapterAndApprovalBeforeActivation(t *testing.T) {
	var requests atomic.Int32
	var skillSeen atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		hasTool := false
		for _, message := range request.Messages {
			hasTool = hasTool || message.Role == "tool"
			if strings.Contains(string(message.Content), "FOLLOW THE EXACT PUBLISHED SETUP CHECKLIST") {
				skillSeen.Store(true)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		requests.Add(1)
		if !hasTool {
			fmt.Fprint(w, "data: {\"id\":\"tool\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"write\",\"type\":\"function\",\"function\":{\"name\":\"file_write\",\"arguments\":\"{\\\"path\\\":\\\"draft.md\\\",\\\"content\\\":\\\"Reviewed local test\\\"}\"}}]},\"finish_reason\":null}]}\n\ndata: {\"id\":\"tool\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"id\":\"answer\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Created the reviewed test draft.\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"answer\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	p, err := platform.New(platform.Config{Workspace: t.TempDir(), Ext: platform.Extensions{Providers: map[string]native.ProviderFunc{"local-real": func(spec native.Spec) (sdktypes.Provider, error) {
		return openai.New(openai.Config{APIKey: "isolated-fixture", Model: sdktypes.ModelID(spec.Model)}, openai.WithBaseURL(server.URL+"/v1"))
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	plan := setupPlan("real-draft")
	plan.Spec.Provider = "local-real"
	plan.Spec.Tools = []string{platform.ToolFileWrite}
	plan.Skills = []platform.AgentSkillRef{publishedSetupSkill(t, p, []string{platform.ToolFileWrite})}
	saved, err := p.CreateAgentSetup(t.Context(), admin, plan)
	if err != nil || saved.Phase != "configured" {
		t.Fatalf("setup=%+v,%v", saved, err)
	}
	if _, err := p.ActivateAgentSetup(t.Context(), admin, saved.Name); err == nil {
		t.Fatal("draft activated before test")
	}
	tested, err := p.TestAgentSetup(t.Context(), admin, saved.Name, "Write a local draft.")
	if err != nil || tested.TestRun == "" {
		t.Fatalf("test=%+v,%v", tested, err)
	}
	parked := await(t, p, tested.TestRun, runs.Parked)
	if parked.Question == nil {
		t.Fatal("real tool call has no native approval")
	}
	if _, err := os.Stat(filepath.Join(p.SandboxDir(tenant, parked.Thread), "draft.md")); err == nil {
		t.Fatal("unapproved test tool executed")
	}
	if _, err := p.AnswerQuestion(t.Context(), admin, parked.ID, parked.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err == nil {
		t.Fatal("setup owner approved their own test tool")
	}
	reviewer := auth.Principal{Tenant: tenant, Subject: "ben", Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	if _, err := p.AnswerQuestion(t.Context(), reviewer, parked.ID, parked.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []inbox.Kind{inbox.KindApproval, inbox.KindClarification, inbox.KindFailure} {
		if messages := p.Inbox.OpenOf(tenant, kind); len(messages) != 0 {
			t.Fatalf("setup validation notified people: %+v", messages)
		}
	}
	if page, _, err := p.ThreadPage(tenant, runs.ThreadQuery{}); err != nil || len(page) != 0 {
		t.Fatalf("setup validation entered ordinary history: %+v %v", page, err)
	}
	if alerts, err := p.Alerts.Alerts(tenant); err != nil || len(alerts) != 0 {
		t.Fatalf("setup validation raised alerts: %+v %v", alerts, err)
	}

	completed := await(t, p, tested.TestRun, runs.Completed)
	if completed.Answer == "" || requests.Load() < 2 || !skillSeen.Load() {
		t.Fatal("native adapter did not complete the real approved tool round trip")
	}
	// A reviewed correction must invalidate this successful test and use the
	// same real adapter and native approval lifecycle for the new revision.
	currentSetup, err := p.AgentSetup(admin, saved.Name)
	if err != nil {
		t.Fatal(err)
	}
	correctedPlan := currentSetup.Plan
	correctedPlan.Spec.Model = "gpt-4o"
	correctedPlan.Spec.SystemPrompt = "Write only the reviewed corrected draft."
	correctedPlan.Spec.Approvals = []string{platform.ToolFileWrite}
	correctedPlan.Spec.SelfApproval = true
	corrected, err := p.AmendAgentSetup(t.Context(), admin, saved.Name, correctedPlan, currentSetup.Version)
	if err != nil || corrected.Phase != "configured" || corrected.Revision != currentSetup.Revision+1 {
		t.Fatalf("corrected=%+v,%v", corrected, err)
	}
	if _, err := p.ActivateAgentSetup(t.Context(), admin, saved.Name); err == nil {
		t.Fatal("corrected draft reused the old successful test")
	}
	retested, err := p.TestAgentSetup(t.Context(), admin, saved.Name, "Write the corrected local draft.")
	if err != nil || retested.TestRun == tested.TestRun {
		t.Fatalf("retest=%+v,%v", retested, err)
	}
	reparked := await(t, p, retested.TestRun, runs.Parked)
	if reparked.Question == nil {
		t.Fatal("reviewed self-approval bypassed the native Ask state")
	}
	if _, err := os.Stat(filepath.Join(p.SandboxDir(tenant, reparked.Thread), "draft.md")); err == nil {
		t.Fatal("amended tool executed before explicit self-approval")
	}
	if _, err := p.AnswerQuestion(t.Context(), admin, reparked.ID, reparked.Question.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
		t.Fatal(err)
	}
	await(t, p, retested.TestRun, runs.Completed)
	if requests.Load() < 4 {
		t.Fatal("amended test did not execute the real model/tool round trip")
	}
	active, err := p.ActivateAgentSetup(t.Context(), admin, saved.Name)
	if err != nil || active.Phase != "ready" || paused(t, p, tenant, saved.Name) {
		t.Fatalf("activate=%+v,%v", active, err)
	}
	again, err := p.ActivateAgentSetup(t.Context(), admin, saved.Name)
	if err != nil || again.Revision != active.Revision {
		t.Fatalf("activation retry=%+v,%v", again, err)
	}
}

func TestAgentSetupReadOmitsSourcesWhoseAudienceChanged(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		p, err := platform.New(platform.Config{Workspace: t.TempDir(), Backends: platform.Backends{State: open(t)}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		if _, err := p.Knowledge.Create(tenant, "retained-source", "", admin.Subject, time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Projects.Create(tenant, projects.Project{Name: "Owned", Members: []projects.Entry{{Who: admin.Subject, Role: projects.Owner}}}, platform.WriterOf(admin), time.Now()); err != nil {
			t.Fatal(err)
		}
		plan := setupPlan("source-draft")
		plan.Project = "Owned"
		plan.Spec.Sources = []wire.Source{{Name: "retained-source", URI: "https://private.example.test/source"}}
		saved, err := p.CreateAgentSetup(t.Context(), admin, plan)
		if err != nil || saved.Phase != "configured" {
			t.Fatalf("saved=%+v,%v", saved, err)
		}
		ben := admin
		ben.Subject = "ben"
		personal, err := p.PersonalProject(ben)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Knowledge.Configure(tenant, "retained-source", knowledge.SourceConfig{Mode: knowledge.Indexed, Provider: "manual", Owner: "ben", Project: personal.Name}, time.Now()); err != nil {
			t.Fatal(err)
		}
		reader := admin
		reader.Roles = []auth.Role{auth.Manager}
		shown, err := p.AgentSetup(reader, saved.Name)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(shown)
		if len(shown.Plan.Spec.Sources) != 0 || strings.Contains(string(raw), "retained-source") || strings.Contains(string(raw), "private.example.test") {
			t.Fatalf("hidden source leaked=%s", raw)
		}
		changed := shown.Plan
		changed.Spec.SystemPrompt = "Updated visible instructions."
		amended, err := p.AmendAgentSetup(t.Context(), reader, saved.Name, changed, shown.Version)
		if err != nil || amended.Phase != "configured" {
			t.Fatalf("confined amendment=%+v,%v", amended, err)
		}
		stored, err := p.Agents.Get(t.Context(), tenant, saved.Name, 0)
		if err != nil || len(stored.Spec.Sources) != 1 || stored.Spec.Sources[0].Name != "retained-source" {
			t.Fatalf("unseen reference lost=%+v,%v", stored, err)
		}

	})
}

type observedSetupRegistry struct {
	wire.AgentStore
	after func(wire.Revision)
}

func (s *observedSetupRegistry) Create(ctx context.Context, tenant string, spec wire.AgentSpec, by string) (wire.Revision, error) {
	rev, err := s.AgentStore.Create(ctx, tenant, spec, by)
	if err == nil && s.after != nil {
		s.after(rev)
	}
	return rev, err
}
func TestAgentSetupReservesPrivateHomeBeforeRegistryVisibility(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		store := &observedSetupRegistry{AgentStore: wire.NewMemoryAgents()}
		p, err := platform.New(platform.Config{Workspace: t.TempDir(), Backends: platform.Backends{State: open(t), Agents: store}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		personal, err := p.PersonalProject(admin)
		if err != nil {
			t.Fatal(err)
		}
		observed := false
		store.after = func(rev wire.Revision) {
			if rev.Spec.Name != "private-draft" {
				return
			}
			observed = true
			foreign := auth.Principal{Tenant: tenant, Subject: "ben", Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
			if p.Seer(foreign).Agent(rev.Spec.Name) {
				t.Fatal("private draft was briefly readable in Company after registry creation")
			}
			if home, ok := p.Projects.Tree(tenant).Home(rev.Spec.Name); !ok || home != personal.Name {
				t.Fatalf("audience before visibility=%q,%v", home, ok)
			}
		}
		plan := setupPlan("private-draft")
		plan.Project = personal.Name
		plan.Spec.SystemPrompt = "Private internal planning instructions"
		saved, err := p.CreateAgentSetup(t.Context(), admin, plan)
		if err != nil || saved.Phase != "configured" || !observed {
			t.Fatalf("private setup=%+v,%v,observed=%v", saved, err, observed)
		}
	})
}

type setupAmendRegistry struct {
	wire.AgentStore
	afterRevise func()
}

func (r setupAmendRegistry) Revise(ctx context.Context, tenant string, spec wire.AgentSpec, expected int, by string) (wire.Revision, error) {
	revision, err := r.AgentStore.Revise(ctx, tenant, spec, expected, by)
	if err == nil && r.afterRevise != nil {
		r.afterRevise()
	}
	return revision, err
}

func TestAgentSetupAmendmentRestartsAcrossRealRegistryAndStateBackends(t *testing.T) {
	eachBackend(t, func(t *testing.T, b platform.Backends, again func() platform.Backends) {
		// Setups are kept on the shared store when there is one.
		shared := b.State
		if b.Shared != nil {
			shared = b.Shared
		}
		fault := statetest.NewFaulty(shared)
		if b.Shared != nil {
			b.Shared = fault
		} else {
			b.State = fault
		}
		p, stop := running(t, b)
		saved, err := p.CreateAgentSetup(t.Context(), admin, setupPlan("registry-correction"))
		if err != nil {
			t.Fatal(err)
		}
		corrected := saved.Plan
		corrected.Spec.Model = "gpt-4o"
		corrected.Spec.SystemPrompt = "Reviewed corrected configuration."
		p.Agents = setupAmendRegistry{AgentStore: p.Agents, afterRevise: func() { fault.Fail(statetest.ErrInjected) }}
		if _, err := p.AmendAgentSetup(t.Context(), admin, saved.Name, corrected, saved.Version); !errors.Is(err, statetest.ErrInjected) {
			t.Fatalf("partial registry/state failure=%v", err)
		}
		fault.Fail(nil)
		stop()
		restarted, stop2 := running(t, again())
		defer stop2()
		resumed, err := restarted.ResumeAgentSetup(t.Context(), admin, saved.Name)
		if err != nil || resumed.Phase != "configured" || resumed.Revision != saved.Revision+1 || resumed.TestRun != "" {
			t.Fatalf("cross-store replay=%+v,%v", resumed, err)
		}
		repeated, err := restarted.ResumeAgentSetup(t.Context(), admin, saved.Name)
		if err != nil || repeated.Revision != resumed.Revision || repeated.RevisionHash != resumed.RevisionHash {
			t.Fatalf("replay duplicated registry revision: %+v,%v", repeated, err)
		}
		current, err := restarted.Agents.Get(t.Context(), tenant, saved.Name, 0)
		if err != nil || current.Spec.Model != "gpt-4o" || !paused(t, restarted, tenant, saved.Name) {
			t.Fatalf("wrong or active corrected revision: %+v,%v", current, err)
		}
	})
}

// paused reads whether an agent is paused, failing the test when it cannot.
func paused(t *testing.T, p *platform.Platform, tenant, agent string) bool {
	t.Helper()
	c, err := p.AgentControl(tenant, agent)
	if err != nil {
		t.Fatal(err)
	}
	return c.Paused
}
