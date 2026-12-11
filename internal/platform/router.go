package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/usage"
)

// The router is the model a workspace chooses to ask its agents whether to
// take a message that names none (join.Route), and to read what a message
// posted while agents work does to that work (join.Classify).
//
// It is off until a workspace turns it on, and then runs on a provider that
// is set up: one the deployment declares, or one the workspace's
// administrators set up, whose key is a credential reference or a value kept
// in the secret store, never in the settings. Each question is one short,
// low-effort call with a deadline and a capped answer, counted in the usage
// ledger as a model call and held to the spend and token limits of the
// workspace, the project and the agent asked about. A workspace at its limit
// asks nothing: every question reads as a no, and a follow-up queues.

// Router is a workspace's router setting.
type Router struct {
	// Enabled turns the router on. Off, which is the default, no agent
	// takes a message on its own and every follow-up queues.
	Enabled bool `json:"enabled"`
	// Provider is the provider the router runs on: one the deployment
	// declares, or one the workspace set up and left on.
	Provider string `json:"provider"`
	// Model is the provider's model, such as a small, fast one.
	Model string `json:"model"`
}

// Bounds on one router question.
const (
	// routerTimeout bounds one question, below join's own deadline.
	routerTimeout = 8 * time.Second
	// routerMaxOutput caps an answer, which is one line of JSON.
	routerMaxOutput = 256
	// routerEffort is the reasoning effort asked of a model that takes one.
	routerEffort = "low"
	// maxRouterModel bounds a router's model name.
	maxRouterModel = 200
)

// checkRouter refuses a router setting that cannot run: on, it names a
// provider set up for the workspace and a model. Off, what it names is kept
// for when it is turned on, and only its shape is checked.
func (p *Platform) checkRouter(tenant string, r Router) error {
	for _, v := range []string{r.Provider, r.Model} {
		if len(v) > maxRouterModel || strings.ContainsFunc(v, unicode.IsControl) {
			return fmt.Errorf("%w: the router's provider and model are names of at most %d characters on one line", ErrSettings, maxRouterModel)
		}
	}
	if !r.Enabled {
		return nil
	}
	switch {
	case r.Provider == "" || r.Model == "":
		return fmt.Errorf("%w: the router needs a provider and a model to be turned on", ErrSettings)
	case r.Provider == PolicyProvider:
		return fmt.Errorf("%w: the router runs on one model, not a model policy", ErrSettings)
	case !p.routerCanRun(tenant, r.Provider):
		return fmt.Errorf("%w: the router's provider %q is not one the deployment declares or the workspace set up and left on", ErrSettings, r.Provider)
	}
	return nil
}

// routerCanRun reports whether a provider is set up for tenant: declared by
// the deployment, or the workspace's own and on.
func (p *Platform) routerCanRun(tenant, name string) bool {
	if p.cfg.Ext.Providers[name] != nil {
		return true
	}
	m, ok := p.workspaceProvider(tenant, name)
	return ok && !m.Disabled
}

// normalRouter is r with its names trimmed.
func normalRouter(r Router) Router {
	r.Provider, r.Model = strings.TrimSpace(r.Provider), strings.TrimSpace(r.Model)
	return r
}

// asker is what asks a workspace's agents whether to join, and reads a
// follow-up, for a message posted in project: a program's own
// (Config.Router), else the workspace's router when it is on, else nobody,
// so no agent takes a message on its own.
func (p *Platform) asker(tenant, project string) join.Asker {
	if p.cfg.Router != nil {
		if a := p.cfg.Router(tenant); a != nil {
			return a
		}
	}
	r := p.Settings(tenant).Router
	if !r.Enabled {
		return nil
	}
	project = projects.NameOf(project)
	var within []string
	if project != projects.Root {
		within = p.Projects.Tree(tenant).Ancestors(project)
	}
	return &routerAsker{p: p, tenant: tenant, project: project, within: within, r: r}
}

// routerAsker is a workspace's router, for one message's place.
type routerAsker struct {
	p       *Platform
	tenant  string
	project string
	within  []string
	r       Router
}

// Ask asks the router whether c takes message.
func (a *routerAsker) Ask(ctx context.Context, c join.Candidate, message string) (join.Decision, error) {
	m, err := a.model(c.Name)
	if err != nil {
		return join.Decision{}, err
	}
	return m.Ask(ctx, c, message)
}

// Followup asks the router what message does to the work on current.
func (a *routerAsker) Followup(ctx context.Context, current, message string) (join.Followup, error) {
	m, err := a.model("")
	if err != nil {
		return join.Followup{}, err
	}
	return m.Followup(ctx, current, message)
}

// model is the router's model for one question about agent ("" for none),
// once the limits the question falls under leave room for it. Its usage is
// counted as the question's.
func (a *routerAsker) model(agent string) (join.Model, error) {
	p := a.p
	applied, err := p.applied(a.tenant, chainOf(a.project, a.within), agent, "", p.now())
	if err != nil {
		return join.Model{}, err
	}
	if d := policy.Decide(spendLimits(applied), policy.Request{}); d.Verdict == policy.Deny || d.Verdict == policy.NeedsApproval {
		return join.Model{}, fmt.Errorf("the router asks nothing at a limit: %s", d.Reason)
	}
	prov, err := p.routerProvider(a.tenant, a.r)
	if err != nil {
		return join.Model{}, err
	}
	return join.Model{
		Provider: prov, Timeout: routerTimeout, MaxOutput: routerMaxOutput,
		Meter: func(u sdktypes.UsageDelta) { p.meterRouter(a.tenant, a.project, a.within, agent, prov, u) },
	}, nil
}

// spendLimits is applied with only the spend and token limits left: a
// router question starts no run and holds no lease or storage, so a limit
// on runs started, runs in flight, a lease, storage or clients says nothing
// about it, and must not turn routing or the follow-up classifier off.
func spendLimits(applied []policy.Applied) []policy.Applied {
	out := make([]policy.Applied, 0, len(applied))
	for _, a := range applied {
		if a.Policy.SpendLimit == 0 && a.Policy.MaxTokens == 0 {
			continue
		}
		a.Policy.MaxRuns, a.Policy.MaxConcurrent, a.Policy.MaxLease, a.Policy.MaxStorage = 0, 0, 0, 0
		a.Policy.MaxClients, a.Policy.MaxClientsPerSurface = 0, 0
		out = append(out, a)
	}
	return out
}

// routerProvider builds the router's provider as a turn would: a declared
// one by its own function, a workspace's with its key.
func (p *Platform) routerProvider(tenant string, r Router) (sdktypes.Provider, error) {
	spec := native.Spec{Name: "router", Provider: r.Provider, Model: r.Model}
	if p.takesEffort(tenant, r.Provider, r.Model, routerEffort) {
		spec.Effort = routerEffort
	}
	fn := p.cfg.Ext.Providers[r.Provider]
	if fn == nil {
		if m, ok := p.workspaceProvider(tenant, r.Provider); ok && !m.Disabled {
			fn, _ = p.resolveProvider(workspaceRef(tenant, r.Provider))
		}
	}
	if fn == nil {
		return nil, fmt.Errorf("%w: the router's provider %q is not set up", ErrModelProvider, r.Provider)
	}
	return fn(spec)
}

// meterRouter records one router call in the usage ledger, where it counts
// toward the workspace's, the project's and the agent's spend and tokens as
// a run's model call does. It is priced on the provider's rate card, as a
// turn prices its calls; a call with no price is counted as unpriced. Each
// call has a key of its own and no run.
func (p *Platform) meterRouter(tenant, project string, within []string, agent string, prov sdktypes.Provider, u sdktypes.UsageDelta) {
	if p.Usage == nil {
		return
	}
	call := event.UsageCall{
		PromptTokens: u.PromptTokens, CachedPromptTokens: u.CachedPromptTokens, CacheWriteTokens: u.CacheWriteTokens,
		CompletionTokens: u.CompletionTokens, ResponseCacheHit: u.CacheHit,
	}
	billed := sdktypes.UsageFromDelta(u)
	caps, _ := sdktypes.ProviderCapabilities(prov)
	if pr := caps.Pricing; !u.CacheHit && billed.Total() > 0 && !pr.IsZero() && !pr.Unpriced(billed) {
		currency := pr.Currency
		if currency == "" {
			currency = sdktypes.DefaultCurrency
		}
		call.Cost = &event.Cost{Micros: int64(pr.Cost(billed)), Currency: currency, AsOf: pr.AsOf}
	}
	spend := usage.OfCall(call)
	var id [8]byte
	_, _ = rand.Read(id[:])
	_, _, err := p.Usage.Record(usage.Entry{
		Kind: usage.Spent, Key: "router:" + hex.EncodeToString(id[:]), Tenant: tenant, Project: project, Within: within, Agent: agent,
		At: p.now(), Spend: &spend,
	})
	if err != nil {
		p.log.Error("platform: router usage could not be written", "tenant", tenant, "error", err)
	}
}

// SetRouter replaces a workspace's router setting alone, as checkRouter
// allows it, and returns it as saved. The route that calls it takes
// clients:write: the router spends on the workspace's provider keys.
func (p *Platform) SetRouter(tenant string, r Router) (Router, error) {
	r = normalRouter(r)
	if err := p.checkRouter(tenant, r); err != nil {
		return Router{}, err
	}
	err := p.settings.update(tenant, func(v *storedSettings) error {
		if v.Router == r {
			return state.ErrUnchanged
		}
		v.Router = r
		return nil
	})
	if err != nil {
		return Router{}, err
	}
	return r, nil
}
