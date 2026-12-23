package platform

import (
	"fmt"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/provider/catalog"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/wire"
)

// Derive the requirements from the same declarations used to build a turn.
// Effort is optional. The runner drops it when the model does not support it.
func modelRequirements(tools, output bool) []sdktypes.Capability {
	want := []sdktypes.Capability{sdktypes.CapStreaming}
	if tools {
		want = append(want, sdktypes.CapTools)
	}
	if output {
		want = append(want, sdktypes.CapStructuredOutput)
	}
	return want
}

func agentRequirements(s wire.AgentSpec) []sdktypes.Capability {
	return modelRequirements(len(s.Tools) > 0 || len(s.Access.Spawn) > 0, s.Output != nil)
}

// Use the provider kind, not its workspace alias. A server can advertise a
// private model absent from the catalog. Leave those to its runtime checks.
func (p *Platform) missingCapabilities(providers []ModelProvider, provider, model string, want []sdktypes.Capability) []sdktypes.Capability {
	kind := provider
	if p.cfg.Ext.Providers[provider] != nil {
		if declared := p.cfg.DeclaredKinds[provider]; declared != "" {
			kind = declared
		}
	} else {
		for _, m := range providers {
			if m.Name == provider {
				kind = m.Kind
				break
			}
		}
	}
	caps, known := catalog.Lookup(sdktypes.ProviderName(kind), model)
	if !known && caps.Family == "" {
		return nil
	}
	return caps.Missing(want...)
}

func missingModelReason(name string, missing []sdktypes.Capability) string {
	labels := make([]string, len(missing))
	for i, c := range missing {
		labels[i] = strings.ReplaceAll(string(c), "_", " ")
	}
	return fmt.Sprintf("@%s needs a model with %s. Configure a compatible model in Model providers", name, strings.Join(labels, " and "))
}

// Apply the fallback limit after filtering. A compatible provider may be
// further down the list than the maximum number of stored fallbacks.
func (p *Platform) compatibleModels(providers []ModelProvider, candidates []wire.ModelRef, s wire.AgentSpec) ([]wire.ModelRef, string) {
	want := agentRequirements(s)
	var out []wire.ModelRef
	var closest []sdktypes.Capability
	for _, ref := range candidates {
		missing := p.missingCapabilities(providers, ref.Provider, ref.Model, want)
		if len(missing) > 0 {
			if closest == nil || len(missing) < len(closest) {
				closest = missing
			}
			continue
		}
		out = append(out, ref)
		if len(out) == wire.MaxFallbacks+1 {
			break
		}
	}
	if len(out) == 0 && closest != nil {
		return nil, missingModelReason(s.Name, closest)
	}
	return out, ""
}

// Check a person's chosen chain without adding any other provider. A model
// may be named before setup, but a known incompatible chain cannot work.
func (p *Platform) checkChosenModels(tenant string, s wire.AgentSpec) error {
	settings := p.Settings(tenant)
	candidates := append([]wire.ModelRef{{Provider: s.Provider, Model: s.Model}}, s.Fallbacks...)
	if s.Provider == PolicyProvider {
		policy, ok := policyIn(settings.ModelPolicies, s.Model)
		if !ok {
			return ErrModelPolicy
		}
		candidates = policy.Models
	}
	if _, reason := p.compatibleModels(settings.ModelProviders, candidates, s); reason != "" {
		return fmt.Errorf("%w: %s", ErrModelProvider, reason)
	}
	return nil
}
