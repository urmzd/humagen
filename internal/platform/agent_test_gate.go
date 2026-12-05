package platform

import (
	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
)

// AgentTestGate verifies a durable setup-owner/revision capability. It may
// exempt only an inactive draft agent's own pause, never workspace pause or
// action policy. Implementations must not infer authority from client metadata.
type AgentTestGate interface {
	Ready(tenant, agent string) bool
	AllowTag(event.Envelope) bool
	AllowRequest(runtime.Request) bool
}

func (p *Platform) RegisterAgentTestGate(gate AgentTestGate) error {
	if gate == nil {
		return operations.ErrInvalid
	}
	if _, loaded := p.agentTestGates.LoadOrStore("setup", gate); loaded {
		return operations.ErrConflict
	}
	return nil
}
func (p *Platform) operationAdmissionTag(tag event.Envelope) error {
	workspace, err := p.Operations.Control(tag.Tenant, "")
	if err != nil {
		return err
	}
	if workspace.Paused {
		return operations.ErrPaused
	}
	agent, err := p.AgentControl(tag.Tenant, tag.Agent)
	if err != nil {
		return err
	}
	if !agent.Paused && p.agentReady(tag.Tenant, tag.Agent) {
		return nil
	}
	if wire.Meta(tag)[operations.MetaForceAsk] == "true" {
		if v, ok := p.agentTestGates.Load("setup"); ok && v.(AgentTestGate).AllowTag(tag) {
			return nil
		}
	}
	return operations.ErrPaused
}
func (p *Platform) operationAdmissionRequest(req runtime.Request) error {
	if err := p.CheckAssignmentSourceHealth(req); err != nil {
		return err
	}
	workspace, err := p.Operations.Control(req.Tenant, "")
	if err != nil {
		return err
	}
	if workspace.Paused {
		return operations.ErrPaused
	}
	agent, err := p.Operations.Control(req.Tenant, legacy.BuiltinAgent(req.Agent()))
	if err != nil {
		return err
	}
	// A run a skill was loaded for stops with its caller: a paused caller
	// does not go on working through it.
	if caller, ok := p.loadedCaller(req.Tenant, req.RunID); ok && !agent.Paused {
		held, err := p.Operations.Control(req.Tenant, legacy.BuiltinAgent(caller))
		if err != nil {
			return err
		}
		agent.Paused = held.Paused
	}
	if !agent.Paused && p.agentReady(req.Tenant, req.Agent()) {
		return nil
	}
	force := p.operationForced(req)
	if force {
		if v, ok := p.agentTestGates.Load("setup"); ok && v.(AgentTestGate).AllowRequest(req) {
			return nil
		}
	}
	return operations.ErrPaused
}

func (p *Platform) agentReady(tenant, agent string) bool {
	if v, ok := p.agentTestGates.Load("setup"); ok {
		return v.(AgentTestGate).Ready(tenant, agent)
	}
	return true
}
