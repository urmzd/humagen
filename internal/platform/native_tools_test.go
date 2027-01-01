package platform_test

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
)

// nativeBuild is one provider a turn built: whether it was asked for native
// tools, which, and the tools the model was offered.
type nativeBuild struct {
	provider string
	native   []sdktypes.ServerTool
	offered  *agenttest.ScriptedProvider
}

// nativeRecorder builds scripted providers for a workspace's own providers
// and records each build.
type nativeRecorder struct {
	mu     sync.Mutex
	builds []nativeBuild
}

func (r *nativeRecorder) kinds() platform.ModelKinds {
	build := func(name string, tools []sdktypes.ServerTool) native.ProviderFunc {
		return func(native.Spec) (sdktypes.Provider, error) {
			sp := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{agenttest.TextResponse("done")}}
			r.mu.Lock()
			r.builds = append(r.builds, nativeBuild{provider: name, native: tools, offered: sp})
			r.mu.Unlock()
			return sp, nil
		}
	}
	return platform.ModelKinds{
		Build: func(_, name string, _ spec.ModelBlock, _ platform.KeyFunc) native.ProviderFunc {
			return build(name, nil)
		},
		BuildNative: func(_, name string, _ spec.ModelBlock, _ platform.KeyFunc, tools []sdktypes.ServerTool) native.ProviderFunc {
			return build(name, tools)
		},
	}
}

// offered1 is the names of the tools the first build's model was offered.
func (b nativeBuild) offered1() []string {
	reqs := b.offered.Requests()
	if len(reqs) == 0 {
		return nil
	}
	var out []string
	for _, d := range reqs[0].Tools {
		out = append(out, d.Name)
	}
	return out
}

// An agent granted web_search runs the provider's own search when its model
// has one and its provider allows it: eligible Anthropic models are given
// the server tool and keep web_fetch. Gemini and OpenAI models keep
// Humagen's web_search with the current adapters. A provider that
// allows none is the default, and a chain whose fallback cannot search
// natively keeps Humagen's tool for every model: each keeps web_search. So
// does a turn whose search a person must approve, or that could read with a
// person's own account or call another agent, since a native search cannot
// wait for anyone. Loading skills changes nothing: an agent with load_skill,
// or with a When needed skill that grants it, keeps the native search, and
// in that turn loads no person's own skill (loadingPerson).
// An agent not granted web_search gets neither (default deny).
func TestNativeWebSearchReplacesTheWebSearchToolOnlyWhereAllowedAndSupported(t *testing.T) {
	webSearch := []sdktypes.ServerTool{sdktypes.WebSearchTool(5)}
	both := []string{platform.ToolWebSearch, platform.ToolWebFetch}
	for _, c := range []struct {
		name      string
		kind      string
		model     string
		allow     []string
		grant     []string
		fallback  *wire.ModelRef
		approvals []string
		spawn     []string
		loadable  []string
		native    []sdktypes.ServerTool
		offered   []string
		notOffers []string
	}{
		{name: "anthropic", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch}, grant: both,
			native: webSearch, offered: []string{platform.ToolWebFetch}, notOffers: []string{platform.ToolWebSearch}},
		{name: "google keeps the function", kind: platform.KindGoogle, model: "gemini-3-flash-preview", allow: []string{spec.NativeWebSearch}, grant: both, offered: both},
		{name: "unpriced Anthropic model keeps the function", kind: platform.KindAnthropic, model: "claude-haiku-5", allow: []string{spec.NativeWebSearch}, grant: both, offered: both},
		{name: "openai keeps the function", kind: platform.KindOpenAI, model: "gpt-5", allow: []string{spec.NativeWebSearch}, grant: both,
			offered: both},
		{name: "not allowed keeps the function", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", grant: both,
			offered: both},
		{name: "a fallback without it keeps the function", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch}, grant: both,
			fallback: &wire.ModelRef{Provider: "o", Model: "gpt-5"}, offered: both},
		{name: "asking approval keeps the function", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch}, grant: both,
			approvals: []string{platform.ToolWebSearch}, offered: both},
		{name: "a tool that reads as the person keeps the function", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch},
			grant: append(slices.Clone(both), platform.ToolSourceSearch), offered: both},
		{name: "skill loading keeps the native search", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch},
			grant:  append(slices.Clone(both), platform.ToolLoadSkill),
			native: webSearch, offered: []string{platform.ToolWebFetch, platform.ToolLoadSkill}, notOffers: []string{platform.ToolWebSearch}},
		{name: "a When needed skill keeps the native search", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch},
			grant: both, loadable: []string{wire.AnySkill},
			native: webSearch, offered: []string{platform.ToolWebFetch, platform.ToolLoadSkill}, notOffers: []string{platform.ToolWebSearch}},
		{name: "agent calls keep the function", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch},
			grant: both, spawn: []string{"native-helper"}, offered: both},
		{name: "not granted gets neither", kind: platform.KindAnthropic, model: "claude-sonnet-5-5", allow: []string{spec.NativeWebSearch}, grant: []string{platform.ToolWebFetch},
			offered: []string{platform.ToolWebFetch}, notOffers: []string{platform.ToolWebSearch}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := &nativeRecorder{}
			p := startWith(t, platform.Config{ConfiguredModelsOnly: true, ModelKinds: rec.kinds()})
			ctx := t.Context()
			admin := auth.Principal{Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
			allow := c.allow
			if _, err := p.SetModelProvider(ctx, admin, "m", platform.ModelProviderInput{Kind: c.kind, Key: "k", NativeTools: &allow, ModelCapabilities: spec.ModelCapabilities{c.model: {"streaming", "tools"}}}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.SetModelProvider(ctx, admin, "o", platform.ModelProviderInput{Kind: platform.KindOpenAI, Key: "k", NativeTools: &[]string{spec.NativeWebSearch}}); err != nil {
				t.Fatal(err)
			}
			agent := wire.AgentSpec{Name: "researcher", Provider: "m", Model: c.model, SystemPrompt: "Research.", Tools: c.grant}
			if len(c.spawn) > 0 {
				if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: c.spawn[0], Provider: "m", Model: c.model, SystemPrompt: "Help."}, "ada"); err != nil {
					t.Fatal(err)
				}
				agent.Access.Spawn = c.spawn
			}
			agent.Approvals = c.approvals
			if c.loadable != nil {
				agent.Skills = &wire.Skills{Loadable: c.loadable}
			}
			if c.fallback != nil {
				agent.Fallbacks = []wire.ModelRef{*c.fallback}
			}
			if slices.Contains(c.offered, platform.ToolLoadSkill) {
				publishSkill(t, p, admin.Subject, library.Scope{Kind: "workspace"}, "go-style", "GO STYLE", nil)
			}
			if _, err := p.Agents.Create(ctx, tenant, agent, "ada"); err != nil {
				t.Fatal(err)
			}
			r, err := p.Converse(ctx, tenant, platform.Turn{ID: "t-" + c.kind, Agent: "researcher", Text: "look it up"})
			if err != nil {
				t.Fatal(err)
			}
			await(t, p, r.ID, runs.Completed)
			rec.mu.Lock()
			defer rec.mu.Unlock()
			if len(rec.builds) == 0 {
				t.Fatal("no provider was built")
			}
			for _, b := range rec.builds {
				if !reflect.DeepEqual(b.native, c.native) {
					t.Fatalf("%s was built with native tools %+v, want %+v", b.provider, b.native, c.native)
				}
			}
			got := rec.builds[0].offered1()
			t.Logf("built %s with native %+v; offered %v", rec.builds[0].provider, rec.builds[0].native, got)
			for _, want := range c.offered {
				if !slices.Contains(got, want) {
					t.Fatalf("offered %v, want %s among them", got, want)
				}
			}
			for _, not := range c.notOffers {
				if slices.Contains(got, not) {
					t.Fatalf("offered %v, which includes %s", got, not)
				}
			}
		})
	}
}

// What a model has of native tools is read from the Humagen SDK's catalog, what its
// provider allows from the provider, and a model runs only what both say.
// An unknown native tool is refused, a replaced provider keeps its list
// when the new one names none, and another workspace's provider is not
// found.
func TestModelNativeToolsReportsAvailableAllowedAndRuns(t *testing.T) {
	p := startWith(t, platform.Config{ConfiguredModelsOnly: true, ModelKinds: (&nativeRecorder{}).kinds()})
	ctx := t.Context()
	admin := auth.Principal{Tenant: tenant, Subject: "ada", Roles: []auth.Role{auth.Admin}}
	if _, err := p.SetModelProvider(ctx, admin, "a", platform.ModelProviderInput{Kind: platform.KindAnthropic, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	got, err := p.ModelNativeTools(tenant, "a", "claude-sonnet-5-5")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Available, spec.NativeWebSearch) || len(got.Allowed) != 0 || len(got.Runs) != 0 {
		t.Fatalf("a provider that allows nothing: %+v", got)
	}
	if _, err := p.SetModelProvider(ctx, admin, "a", platform.ModelProviderInput{Kind: platform.KindAnthropic, Key: "k", NativeTools: &[]string{"code_execution"}}); !errors.Is(err, platform.ErrModelProvider) {
		t.Fatalf("an unknown native tool: %v", err)
	}
	if _, err := p.SetModelProvider(ctx, admin, "a", platform.ModelProviderInput{Kind: platform.KindAnthropic, Key: "k", NativeTools: &[]string{spec.NativeWebSearch}}); err != nil {
		t.Fatal(err)
	}
	m, err := p.SetModelProvider(ctx, admin, "a", platform.ModelProviderInput{Kind: platform.KindAnthropic, Key: "k2"})
	if err != nil || !slices.Equal(m.NativeTools, []string{spec.NativeWebSearch}) {
		t.Fatalf("a replacement that names no list: %+v, %v", m, err)
	}
	if got, err = p.ModelNativeTools(tenant, "a", "claude-sonnet-5-5"); err != nil || !slices.Equal(got.Runs, []string{spec.NativeWebSearch}) || got.Kind != platform.KindAnthropic {
		t.Fatalf("allowed: %+v, %v", got, err)
	}
	if _, err := p.SetModelProvider(ctx, admin, "o", platform.ModelProviderInput{Kind: platform.KindOpenAI, Key: "k", NativeTools: &[]string{spec.NativeWebSearch}}); err != nil {
		t.Fatal(err)
	}
	if got, err = p.ModelNativeTools(tenant, "o", "gpt-5"); err != nil || len(got.Available) != 0 || len(got.Runs) != 0 || !slices.Equal(got.Allowed, []string{spec.NativeWebSearch}) {
		t.Fatalf("openai: %+v, %v", got, err)
	}
	if _, err := p.SetModelProvider(ctx, admin, "g", platform.ModelProviderInput{Kind: platform.KindGoogle, Key: "k", NativeTools: &[]string{spec.NativeWebSearch}}); err != nil {
		t.Fatal(err)
	}
	if got, err = p.ModelNativeTools(tenant, "g", "gemini-3-flash-preview"); err != nil || slices.Contains(got.Available, spec.NativeWebSearch) || len(got.Runs) != 0 {
		t.Fatalf("google: %+v, %v", got, err)
	}
	if _, err := p.ModelNativeTools("globex", "a", "claude-sonnet-5-5"); !errors.Is(err, wire.ErrNotFound) {
		t.Fatalf("another workspace's provider: %v", err)
	}
	choices := p.ModelProviderChoices(tenant)
	if i := slices.IndexFunc(choices, func(c platform.ModelProviderChoice) bool { return c.Name == "a" }); i < 0 || !slices.Equal(choices[i].NativeTools, []string{spec.NativeWebSearch}) {
		t.Fatalf("choices = %+v", choices)
	}
}

// A provider the deployment declares runs native
// web search when its block allows it: the turn builds it through its native
// model, and the agent is not offered Humagen's web_search.
func TestADeclaredProviderRunsNativeWebSearch(t *testing.T) {
	rec := &nativeRecorder{}
	kinds := rec.kinds()
	fromFile := platform.Extensions{
		Providers: map[string]native.ProviderFunc{"anthropic": kinds.Build(platform.KindAnthropic, "anthropic", spec.ModelBlock{}, nil)},
		Native: map[string]platform.NativeModel{"anthropic": {
			Allowed: []string{spec.NativeWebSearch},
			Build: func(tools []sdktypes.ServerTool) native.ProviderFunc {
				return kinds.BuildNative(platform.KindAnthropic, "anthropic", spec.ModelBlock{}, nil, tools)
			},
		}},
	}
	options := platform.Extensions{Native: map[string]platform.NativeModel{"option": fromFile.Native["anthropic"]}}
	merged, err := fromFile.Merge(options)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := merged.Native["option"]; !ok || len(fromFile.Native) != 1 || len(options.Native) != 1 {
		t.Fatalf("native extensions: merged %v, input sizes %d and %d", merged.Native, len(fromFile.Native), len(options.Native))
	}
	p := startWith(t, platform.Config{
		ConfiguredModelsOnly: true,
		DeclaredKinds:        map[string]string{"anthropic": platform.KindAnthropic},
		Ext:                  merged,
	})
	ctx := t.Context()
	if _, err := p.Agents.Create(ctx, tenant, wire.AgentSpec{Name: "writer", Provider: "anthropic", Model: "claude-sonnet-5-5", SystemPrompt: "Write.", Tools: []string{platform.ToolWebSearch, platform.ToolWebFetch}}, "ada"); err != nil {
		t.Fatal(err)
	}
	r, err := p.Converse(ctx, tenant, platform.Turn{ID: "t-anthropic", Agent: "writer", Text: "look it up"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, r.ID, runs.Completed)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.builds) == 0 || !reflect.DeepEqual(rec.builds[0].native, []sdktypes.ServerTool{sdktypes.WebSearchTool(5)}) {
		t.Fatalf("builds = %+v", rec.builds)
	}
	if got := rec.builds[0].offered1(); slices.Contains(got, platform.ToolWebSearch) || !slices.Contains(got, platform.ToolWebFetch) {
		t.Fatalf("offered %v", got)
	}
}
