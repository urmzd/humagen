package platform

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"time"

	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
)

// The data guard's policy file, which the deployment holds, says which
// projects may send where and how each is inspected. Where the deployment
// also lets the console set policy (Config.GuardConsolePolicy, and the guard's
// own setting), a workspace's administrators fill in what the file leaves
// open:
//
//   - the address of a provider they set up (GuardApproval). It covers that
//     provider in that workspace, at the address it had: one that moves needs
//     another.
//   - projects the file does not list, and the inspection where it names none
//     (GuardPolicy).
//
// What the file states wins: a restricted term, a tenant's name or an
// inspection it names is never loosened here. Until an administrator sets
// anything, the guard decides by its file alone.

// guardPolicyKey is the record a workspace's guard policy is kept under, in
// the settings namespace.
const guardPolicyKey = "guard-policy"

// ErrGuardPolicy is a guard policy that cannot be set as given.
var ErrGuardPolicy = errors.New("platform: data guard")

// GuardPolicy is what a workspace's administrators set for the data guard.
type GuardPolicy struct {
	// OpenProjects lets projects the deployment's policy does not list use
	// models, at the addresses it allows and those approved here.
	OpenProjects bool `json:"open_projects"`
	// Inspect is "model", the full inspection, or "secrets": credentials,
	// keys and the policy's own terms alone.
	Inspect string    `json:"inspect"`
	SetBy   string    `json:"set_by,omitempty"`
	SetAt   time.Time `json:"set_at,omitzero"`
}

// GuardApproval is an administrator's approval of a provider's address.
type GuardApproval struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// GuardState is the data guard as the console shows it.
type GuardState struct {
	// Configurable says administrators may set its policy here.
	Configurable bool `json:"configurable"`
	GuardPolicy
}

// Guard is the deployment's data guard with what tenant set for it, or nil
// when the deployment has none.
func (p *Platform) Guard(tenant string) *GuardState {
	if p.cfg.ProtectedChat == nil {
		return nil
	}
	return &GuardState{Configurable: p.cfg.GuardConsolePolicy, GuardPolicy: p.guardPolicy(tenant)}
}

// guardPolicy is what tenant set, or the strictest where nothing is set or it
// cannot be read.
func (p *Platform) guardPolicy(tenant string) GuardPolicy {
	strict := GuardPolicy{Inspect: dataguard.InspectModel}
	if !p.cfg.GuardConsolePolicy || tenant == "" || p.settings.rec.st == nil {
		return strict
	}
	var v GuardPolicy
	switch _, err := p.settings.rec.lookup(tenant, guardPolicyKey, &v); {
	case errors.Is(err, state.ErrNotFound):
		return strict
	case err != nil:
		p.log.Error("platform: the data guard's policy could not be read", "tenant", tenant, "error", err)
		return strict
	}
	return v
}

// SetGuardPolicy sets who's workspace's policy for the data guard. Only
// someone who may manage the workspace's providers may.
func (p *Platform) SetGuardPolicy(who auth.Principal, in GuardPolicy) (*GuardState, error) {
	if !who.Can(auth.ClientsWrite) {
		return nil, auth.ErrForbidden
	}
	switch {
	case p.cfg.ProtectedChat == nil:
		return nil, fmt.Errorf("%w: this deployment has none", ErrGuardPolicy)
	case !p.cfg.GuardConsolePolicy:
		return nil, fmt.Errorf("%w: this deployment sets its policy in its own configuration", ErrGuardPolicy)
	case in.Inspect != dataguard.InspectModel && in.Inspect != dataguard.InspectSecrets:
		return nil, fmt.Errorf("%w: inspect is model or secrets", ErrGuardPolicy)
	}
	op, err := recordOp(who.Tenant, guardPolicyKey, GuardPolicy{OpenProjects: in.OpenProjects, Inspect: in.Inspect, SetBy: who.Subject, SetAt: p.now()}, 0)
	if err != nil {
		return nil, err
	}
	if err := p.settings.rec.write(op); err != nil {
		return nil, err
	}
	p.log.Info("platform: data guard policy set", "tenant", who.Tenant, "open_projects", in.OpenProjects, "inspect", in.Inspect, "by", who.Subject)
	return p.Guard(who.Tenant), nil
}

// guardConsole is what tenant set for the guard, for one request to provider
// name at b's address. It is read for each request, so a change applies to
// the next one. Nothing set is the zero value.
func (p *Platform) guardConsole(tenant, name string, b spec.ModelBlock, own bool) dataguard.ConsolePolicy {
	if !p.cfg.GuardConsolePolicy {
		return dataguard.ConsolePolicy{}
	}
	set := p.guardPolicy(tenant)
	out := dataguard.ConsolePolicy{OpenProjects: set.OpenProjects, Approved: own && p.guardApproves(tenant, name, b)}
	if set.Inspect == dataguard.InspectSecrets {
		out.Inspect = set.Inspect
	}
	return out
}

// sameAddress says two blocks send their requests to the same place.
func sameAddress(a, b spec.ModelBlock) bool {
	return a.BaseURL == b.BaseURL && reflect.DeepEqual(a.Vertex, b.Vertex) && reflect.DeepEqual(a.Bedrock, b.Bedrock)
}

// checkGuardApproval refuses an approval that could not take effect.
func (p *Platform) checkGuardApproval(m ModelProvider) error {
	switch {
	case p.cfg.ProtectedChat == nil:
		return fmt.Errorf("%w: this deployment has no data guard to approve an address for", ErrModelProvider)
	case !p.cfg.GuardConsolePolicy:
		return fmt.Errorf("%w: this deployment's data guard allows only the addresses in its own configuration", ErrModelProvider)
	}
	if m.BaseURL != "" {
		if u, err := url.Parse(m.BaseURL); err != nil || u.Scheme != "https" {
			return fmt.Errorf("%w: the data guard sends only to an https address", ErrModelProvider)
		}
	}
	return nil
}

// guardApproves says whether tenant's provider name is approved at the
// address b has.
func (p *Platform) guardApproves(tenant, name string, b spec.ModelBlock) bool {
	m, ok := p.workspaceProvider(tenant, name)
	return ok && !m.Disabled && m.GuardApproval != nil && sameAddress(spec.ModelDefaults(m.Kind, p.providerBlock(m)), b)
}

// SetGuardApproval approves the address of who's workspace's provider for
// the data guard, or takes the approval back. Only someone who may manage the
// workspace's providers may.
func (p *Platform) SetGuardApproval(_ context.Context, who auth.Principal, name string, approved bool) (ModelProvider, error) {
	if !who.Can(auth.ClientsWrite) {
		return ModelProvider{}, auth.ErrForbidden
	}
	if err := p.checkProviderName(name); err != nil {
		return ModelProvider{}, err
	}
	var next ModelProvider
	changed := false
	err := p.settings.update(who.Tenant, func(v *storedSettings) error {
		i := slices.IndexFunc(v.ModelProviders, func(m ModelProvider) bool { return m.Name == name })
		if i < 0 {
			return wire.ErrNotFound
		}
		next = v.ModelProviders[i]
		if changed = (next.GuardApproval != nil) != approved; !changed {
			return state.ErrUnchanged
		}
		next.GuardApproval = nil
		if approved {
			if err := p.checkGuardApproval(next); err != nil {
				return err
			}
			next.GuardApproval = &GuardApproval{By: who.Subject, At: p.now()}
		}
		v.ModelProviders[i] = next
		return nil
	})
	if err != nil {
		return ModelProvider{}, err
	}
	if changed {
		p.log.Info("platform: data guard approval changed", "tenant", who.Tenant, "provider", name, "approved", approved, "by", who.Subject)
	}
	return next, nil
}
