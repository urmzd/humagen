package platform

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/provider/catalog"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
)

// PolicyProvider is the provider an agent names to run on one of its
// workspace's model policies. Its model is the policy's name. The platform
// puts the policy's models in its place just before each call, so the
// workspace decides, in one place, which models every such agent runs on and
// when a call moves to the next one.
const PolicyProvider = "policy"

// MaxModelPolicies bounds how many model policies a workspace keeps.
const MaxModelPolicies = 32

// Errors.
var (
	// ErrModelPolicy is a model policy that is malformed or missing.
	ErrModelPolicy = errors.New("platform: model policy")
	// ErrModelPolicyInUse is a policy an agent still runs on.
	ErrModelPolicyInUse = errors.New("platform: model policy in use")
)

var validPolicyName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ModelPolicy is a named, ordered list of models and the errors that move a
// call from one to the next. The first model answers; the rest are fallbacks.
type ModelPolicy struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Models      []wire.ModelRef `json:"models"`
	// FallbackOn names the classes of error that move a call on (see
	// wire.FallbackConditions). Empty falls through on any error another
	// model could get past.
	FallbackOn []string `json:"fallback_on,omitempty"`
}

// providers is what an agent spec may name on this platform: orchestration's built-in
// providers, and a workspace model policy.
func providers() []string { return append(wire.KnownProviders(), PolicyProvider) }

// spec is the policy written as the agent fields orchestration runs, so orchestration's own
// rules check it.
func (m ModelPolicy) spec(agent string) wire.AgentSpec {
	s := wire.AgentSpec{Name: agent, SystemPrompt: "-"}
	if len(m.Models) > 0 {
		s.Provider, s.Model = m.Models[0].Provider, m.Models[0].Model
		if len(m.Models) > 1 {
			s.Fallbacks = slices.Clone(m.Models[1:])
		}
	}
	if len(m.FallbackOn) > 0 {
		s.FallbackOn = slices.Clone(m.FallbackOn)
	}
	return s
}

// checkModelPolicies checks each policy as orchestration checks an agent, against the
// providers this deployment has: orchestration's built-in ones and every model the
// spec names, such as a second OpenAI-compatible server.
func checkModelPolicies(list []ModelPolicy, known ...string) error {
	return checkPoliciesAgainst(list, append(wire.KnownProviders(), known...), nil)
}

// checkPoliciesAgainst checks each policy against exactly the providers
// named, with none of orchestration's built-ins added. A policy kept exactly as it
// was stored (kept) is not held to them again: it was checked when it was
// written, a provider it names may have left the deployment since, and a run
// on it goes to the providers still enabled (resolveModel). So a settings
// write, such as the one every start makes, never fails on stored data.
func checkPoliciesAgainst(list []ModelPolicy, providers []string, kept []ModelPolicy) error {
	if len(list) > MaxModelPolicies {
		return fmt.Errorf("%w: a workspace keeps at most %d model policies", ErrModelPolicy, MaxModelPolicies)
	}
	seen := map[string]bool{}
	for i, m := range list {
		switch {
		case !validPolicyName.MatchString(m.Name):
			return fmt.Errorf("%w: policy %d: a name is lowercase letters, digits and dashes", ErrModelPolicy, i+1)
		case seen[m.Name]:
			return fmt.Errorf("%w: two policies are named %q", ErrModelPolicy, m.Name)
		case len(m.Description) > 300 || strings.ContainsAny(m.Description, "<>"):
			return fmt.Errorf("%w: %q: a description is plain text, at most 300 characters", ErrModelPolicy, m.Name)
		case len(m.Models) == 0:
			return fmt.Errorf("%w: %q names no model", ErrModelPolicy, m.Name)
		}
		for _, ref := range m.Models {
			if ref.Provider == PolicyProvider {
				return fmt.Errorf("%w: %q: a policy names models, not another policy", ErrModelPolicy, m.Name)
			}
		}
		seen[m.Name] = true
		if old, ok := policyIn(kept, m.Name); ok && samePolicy(old, m) {
			continue
		}
		// A policy is checked exactly as orchestration checks the agent fields it becomes.
		if err := m.spec("policy-" + m.Name).ValidateWith(providers); err != nil {
			return fmt.Errorf("%w: %q: %v", ErrModelPolicy, m.Name, err)
		}
	}
	return nil
}

// samePolicy reports whether two policies say the same thing.
func samePolicy(a, b ModelPolicy) bool {
	return a.Name == b.Name && a.Description == b.Description && slices.Equal(a.Models, b.Models) && slices.Equal(a.FallbackOn, b.FallbackOn)
}

// policyIn finds a policy by name.
func policyIn(list []ModelPolicy, name string) (ModelPolicy, bool) {
	i := slices.IndexFunc(list, func(m ModelPolicy) bool { return m.Name == name })
	if i < 0 {
		return ModelPolicy{}, false
	}
	return list[i], true
}

// CheckAgentModel refuses a spec that names a model policy the workspace does
// not have, or that names its own fallbacks on top of one. It runs before a
// spec is saved, so an agent is never left pointing at nothing.
func (p *Platform) CheckAgentModel(tenant string, spec wire.AgentSpec) error {
	if spec.Provider != PolicyProvider {
		return nil
	}
	if len(spec.Fallbacks) > 0 || len(spec.FallbackOn) > 0 {
		return fmt.Errorf("%w: an agent on a model policy takes its fallbacks from the policy", ErrModelPolicy)
	}
	if _, ok := policyIn(p.Settings(tenant).ModelPolicies, spec.Model); !ok {
		return fmt.Errorf("%w: the workspace has no model policy named %q", ErrModelPolicy, spec.Model)
	}
	return nil
}

// policyUsers lists the agents whose latest revision runs on a policy.
func (p *Platform) policyUsers(ctx context.Context, tenant, name string) []string {
	var users []string
	page := wire.Page{}
	// Agents are listed a page at a time, up to a bound.
	for range 100 {
		all, next, err := p.Catalog().List(ctx, tenant, page)
		if err != nil {
			return users
		}
		for _, rev := range all {
			if rev.Spec.Provider == PolicyProvider && rev.Spec.Model == name {
				users = append(users, rev.Spec.Name)
			}
		}
		if next == "" {
			return users
		}
		page.Token = next
	}
	return users
}

// resolveModel puts a workspace policy's models in place of the policy an
// agent names, for one call. The pinned revision is not changed: the policy
// is read as it stands when the call starts, which is what lets a workspace
// move every agent off a failing provider at once.
//
// It then names each workspace provider the call runs on by its
// workspaceRef, which carries the workspace, so the runtime builds it with
// that workspace's key (resolveProvider). A declared provider keeps its name.
func (p *Platform) resolveModel(req runtime.Request) (runtime.Request, error) {
	return p.resolveRevisionModel(req, wire.Revision{})
}

// Only a platform-written package revision follows the workspace defaults.
// A person's model list may exactly match a shipped chain by coincidence.
func (p *Platform) resolveRevisionModel(req runtime.Request, rev wire.Revision) (runtime.Request, error) {
	spec := req.Definition.Spec
	// A provider stored under a name since renamed runs as the new one.
	has := func(name string) bool { return p.hasProvider(req.Tenant, name) }
	spec.Provider = p.readProvider(req.Tenant, spec.Provider, has)
	if len(spec.Fallbacks) > 0 {
		spec.Fallbacks = slices.Clone(spec.Fallbacks)
		for i := range spec.Fallbacks {
			spec.Fallbacks[i].Provider = p.readProvider(req.Tenant, spec.Fallbacks[i].Provider, has)
		}
	}
	if spec.Provider == PolicyProvider {
		m, ok := policyIn(p.Settings(req.Tenant).ModelPolicies, spec.Model)
		if !ok {
			return req, fmt.Errorf("%w: agent %q runs on the model policy %q, which the workspace no longer has", ErrModelPolicy, spec.Name, spec.Model)
		}
		resolved := m.spec(spec.Name)
		// A shared chain names no effort: its models run at their defaults.
		spec.Provider, spec.Model, spec.FallbackOn, spec.Effort = resolved.Provider, resolved.Model, resolved.FallbackOn, ""
		spec.Fallbacks = make([]native.ModelRef, 0, len(resolved.Fallbacks))
		for _, f := range resolved.Fallbacks {
			spec.Fallbacks = append(spec.Fallbacks, native.ModelRef{Provider: f.Provider, Model: f.Model})
		}
		if len(spec.Fallbacks) == 0 {
			spec.Fallbacks = nil
		}
	}
	// Pass over disabled providers and, when configured models are required,
	// names no one has set up. A chain with none reports what it needs. The
	// workspace's providers are read once, so the chain is decided on one
	// view of them.
	stored, readErr := p.settings.get(req.Tenant)
	providers := stored.withDefaults().ModelProviders
	chain := append([]native.ModelRef{{Provider: spec.Provider, Model: spec.Model, Effort: spec.Effort}}, spec.Fallbacks...)
	shipped := chain
	if req.Definition.Spec.Provider != PolicyProvider && rev.CreatedBy == "platform" && rev.Spec.Package != nil && p.cfg.TestBuiltinProvider == "" {
		base := BuiltinChain
		if rev.Spec.Name == BuiltinHousekeeper {
			base = housekeeperChain()
		}
		chain = p.shippedChain(providers, chain, base)
	}
	want := modelRequirements(len(spec.Tools) > 0 || len(spec.Access.Spawn) > 0, spec.Output != nil)
	var closest []sdktypes.Capability
	kept := slices.DeleteFunc(slices.Clone(chain), func(m native.ModelRef) bool {
		if !p.enabledIn(providers, m.Provider) {
			return true
		}
		missing := p.missingCapabilities(providers, m.Provider, m.Model, want)
		if len(missing) > 0 && (closest == nil || len(missing) < len(closest)) {
			closest = missing
		}
		return len(missing) > 0
	})
	if len(kept) > wire.MaxFallbacks+1 {
		kept = kept[:wire.MaxFallbacks+1]
	}
	if len(kept) == 0 {
		// Settings that could not be read read as the defaults, which set up
		// no provider: the run is retried, since the next read may find one,
		// and its error names the read rather than a provider to enable.
		if readErr != nil {
			return req, fmt.Errorf("platform: @%s: the workspace's settings could not be read to choose a model: %w", spec.Name, readErr)
		}
		if closest != nil {
			return req, turn.WithRepeats(fmt.Errorf("%w: %s", ErrModelProvider, missingModelReason(spec.Name, closest)), true)
		}
		var named []string
		for _, m := range shipped {
			if !slices.Contains(named, m.Provider) {
				named = append(named, m.Provider)
			}
		}
		// Read as they are stored, the settings enable none of the chain.
		// Retrying cannot enable one, so the run fails on its first attempt
		// rather than repeat a turn that ends the same way.
		return req, turn.WithRepeats(fmt.Errorf("%w: @%s needs a model provider its models name (%s); an administrator enables one in Settings, under Model providers", ErrModelProvider, spec.Name, strings.Join(named, ", ")), true)
	}
	if p.cfg.ConfiguredModelsOnly || len(kept) != len(chain) || !slices.Equal(chain, shipped) {
		// The first model kept answers first, at the effort chosen for it.
		spec.Provider, spec.Model, spec.Effort = kept[0].Provider, kept[0].Model, kept[0].Effort
		spec.Fallbacks = kept[1:]
		if len(spec.Fallbacks) == 0 {
			spec.Fallbacks, spec.FallbackOn = nil, nil
		}
	}
	// Each model runs at the effort chosen for it. One the model does not
	// take runs it at its default rather than fail before its first call.
	if spec.Effort != "" && !p.takesEffort(req.Tenant, spec.Provider, spec.Model, spec.Effort) {
		spec.Effort = ""
	}
	if len(spec.Fallbacks) > 0 {
		spec.Fallbacks = slices.Clone(spec.Fallbacks)
		for i, fb := range spec.Fallbacks {
			if fb.Effort != "" && !p.takesEffort(req.Tenant, fb.Provider, fb.Model, fb.Effort) {
				spec.Fallbacks[i].Effort = ""
			}
		}
	}
	spec.Provider = p.runName(req.Tenant, spec.Provider)
	if len(spec.Fallbacks) > 0 {
		spec.Fallbacks = slices.Clone(spec.Fallbacks)
		for i := range spec.Fallbacks {
			spec.Fallbacks[i].Provider = p.runName(req.Tenant, spec.Fallbacks[i].Provider)
		}
	}
	req.Definition.Spec = spec
	return req, nil
}

// enabledIn reports whether a provider can run in a workspace whose
// providers are those given: the deployment declares it, the workspace set
// it up and left it on, or the platform allows providers beyond those
// configured for the workspace.
func (p *Platform) enabledIn(providers []ModelProvider, name string) bool {
	if p.cfg.Ext.Providers[name] != nil {
		return true
	}
	if i := slices.IndexFunc(providers, func(m ModelProvider) bool { return m.Name == name }); i >= 0 {
		return !providers[i].Disabled
	}
	return !p.cfg.ConfiguredModelsOnly
}

// ModelProviderChoice describes configuration names, never credential values.
// Declared records that someone set it up: the deployment, or the
// workspace's administrators (Source). Actual connectivity requires a run.
type ModelProviderChoice struct {
	Name     string `json:"name"`
	Declared bool   `json:"declared"`
	// Kind is anthropic, google or openai, where it is known.
	Kind string `json:"kind,omitempty"`
	// Source is "deployment" or "workspace" for a declared provider.
	Source string `json:"source,omitempty"`
	// NativeTools are the tools the provider may run itself
	// (native_tools.go). Empty allows none.
	NativeTools []string `json:"native_tools,omitempty"`
}

func (p *Platform) ModelProviderChoices(tenant string) []ModelProviderChoice {
	names := p.agentProviders(tenant)
	slices.Sort(names)
	names = slices.Compact(names)
	out := []ModelProviderChoice{}
	for _, name := range names {
		if name == PolicyProvider {
			continue
		}
		c := ModelProviderChoice{Name: name}
		if p.cfg.Ext.Providers[name] != nil {
			c.Declared, c.Source, c.Kind = true, "deployment", p.cfg.DeclaredKinds[name]
		} else if m, ok := p.workspaceProvider(tenant, name); ok && !m.Disabled {
			c.Declared, c.Source, c.Kind = true, "workspace", m.Kind
		}
		if c.Declared {
			c.NativeTools = p.allowedNativeTools(tenant, name)
		}
		out = append(out, c)
		if len(out) >= 100 {
			break
		}
	}
	return out
}

// providerKind is the kind of the provider an agent names in tenant's
// workspace: a declared provider's, a workspace provider's, or for the
// built-in kinds the name itself.
func (p *Platform) providerKind(tenant, name string) string {
	if kind := p.cfg.DeclaredKinds[name]; kind != "" {
		return kind
	}
	if m, ok := p.workspaceProvider(tenant, name); ok {
		return m.Kind
	}
	return name
}

// takesEffort reports whether model, behind the provider named provider,
// takes reasoning effort effort, as the model catalog the runners build
// with says.
func (p *Platform) takesEffort(tenant, provider, model, effort string) bool {
	caps, ok := catalog.Lookup(sdktypes.ProviderName(p.providerKind(tenant, provider)), model)
	return ok && caps.Supports(sdktypes.CapReasoningEffort) && slices.Contains(caps.ReasoningEfforts, effort)
}

// withEffort puts what the platform keeps with the pinned revision, since
// the Humagen SDK's definitions carry none of it, on the request's copy of its spec:
// its reasoning effort (wire.AgentSpec.Effort), which resolveModel decides
// whether to send, its step limit (MaxSteps, and failsAtStepLimit), and the
// schema its answer is asked for under (outputSchema). A revision that
// cannot be read runs at the model's default effort, the platform's step
// limit, and with no schema.
func (p *Platform) withEffort(req runtime.Request) (runtime.Request, wire.Revision) {
	rev, err := p.Catalog().Get(context.Background(), req.Tenant, req.Definition.Name, wire.RevOf(req.Definition.Version))
	if err == nil {
		req.Definition.Spec.Effort = rev.Spec.Effort
		// Each fallback's, which the SDK's definition has no field for, by
		// its place in the chain the definition was built from.
		if fbs := req.Definition.Spec.Fallbacks; len(fbs) == len(rev.Spec.Fallbacks) {
			fbs = slices.Clone(fbs)
			for i := range fbs {
				fbs[i].Effort = rev.Spec.Fallbacks[i].Effort
			}
			req.Definition.Spec.Fallbacks = fbs
		}
		req.Definition.Spec.MaxSteps = rev.Spec.MaxSteps
		req.Definition.Spec.FailAtStepLimit = failsAtStepLimit(rev.Spec)
		if schema := outputSchema(rev); schema != nil {
			req.Definition.Spec.Output = &turn.Output{Schema: schema}
		}
	}
	return req, rev
}

// readProvider is what a stored provider name reads as in tenant's workspace:
// a name since renamed (legacy.ProviderName) reads as its new name, unless
// something there still goes by the old one (has), and the first such read
// for a workspace is noted. Any other name is itself.
func (p *Platform) readProvider(tenant, name string, has func(string) bool) string {
	to, renamed := legacy.ProviderName(name)
	if !renamed || has(name) {
		return name
	}
	if _, noted := p.renamedProviders.LoadOrStore(tenant+"\x00"+name, true); !noted {
		p.log.Info("platform: a stored model provider name reads as its new name", "tenant", tenant, "stored", name, "reads_as", to)
	}
	return to
}

// hasProvider recognizes the deployment's providers, a workspace's setup
// and the kinds an administrator can enable. A disabled provider keeps
// its name when reading an agent or policy that already refers to it.
func (p *Platform) hasProvider(tenant, name string) bool {
	return slices.Contains(p.providersIn(p.Settings(tenant)), name)
}

// readPolicies is a workspace's stored model policies with each provider
// name read as it is now. has says what the workspace has by name.
func (p *Platform) readPolicies(tenant string, list []ModelPolicy, has func(string) bool) []ModelPolicy {
	out, copied := list, false
	for i := range out {
		for j, ref := range out[i].Models {
			now := p.readProvider(tenant, ref.Provider, has)
			if now == ref.Provider {
				continue
			}
			if !copied {
				out = slices.Clone(list)
				for k := range out {
					out[k].Models = slices.Clone(out[k].Models)
				}
				copied = true
			}
			out[i].Models[j].Provider = now
		}
	}
	return out
}

// readChain is spec with each provider name it names read as it is now.
func (p *Platform) readChain(tenant string, spec wire.AgentSpec) wire.AgentSpec {
	has := func(name string) bool { return p.hasProvider(tenant, name) }
	spec.Provider = p.readProvider(tenant, spec.Provider, has)
	if len(spec.Fallbacks) > 0 {
		spec.Fallbacks = slices.Clone(spec.Fallbacks)
		for i := range spec.Fallbacks {
			spec.Fallbacks[i].Provider = p.readProvider(tenant, spec.Fallbacks[i].Provider, has)
		}
	}
	return spec
}

// ModelEfforts is what one model behind one provider takes of reasoning
// effort, as the model catalog the runners build with lists it. A model
// that takes none has an empty list, and runs at its default.
type ModelEfforts struct {
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Efforts  []string `json:"efforts"`
}

// ModelEfforts reports the efforts model behind the provider an agent names
// in tenant's workspace takes. A provider the workspace has not got is not
// found.
func (p *Platform) ModelEfforts(tenant, provider, model string) (ModelEfforts, error) {
	if !p.hasProvider(tenant, provider) || provider == PolicyProvider {
		return ModelEfforts{}, wire.ErrNotFound
	}
	model = strings.TrimSpace(model)
	if model == "" || len(model) > 200 {
		return ModelEfforts{}, fmt.Errorf("%w: a model is 1 to 200 characters", ErrModelProvider)
	}
	out := ModelEfforts{Provider: provider, Model: model, Efforts: []string{}}
	caps, ok := catalog.Lookup(sdktypes.ProviderName(p.providerKind(tenant, provider)), model)
	if ok && caps.Supports(sdktypes.CapReasoningEffort) {
		out.Efforts = append(out.Efforts, caps.ReasoningEfforts...)
	}
	return out, nil
}
