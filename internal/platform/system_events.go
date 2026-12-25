package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/bus"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/approve"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// System events (RFC 0021, decision 7).
//
// A system event is something the platform announces about itself: a
// message that names no agent, a call held for approval, a session that
// starts, a turn that ends, an alert that opens. Each has a default handler,
// an agent or the platform itself, and an admin may give it another agent
// that meets the event's contract (EventContract): the tools its runs get,
// its model, the shape of its answer. The contract is the event's, not the
// agent's: an agent that holds an event may still take other work.
//
// The workspace's choices are Settings.Events, by event key. The older
// fields title_agent, memory_agent and triage_agent read into it, and are
// written from it, so a client that knows only them keeps working.
//
// Each job an event starts moves onto the bus one at a time
// (system_event_groups.go): its Dispatch is "hook", the code path it ran on
// before, "shadow", where the event's consumer group records the run it
// would start and starts nothing, or "bus", where the group starts it and
// the hook returns. Both name the run sys-<hook>-<key>, so a job started on
// both while the switch flips is accepted once.

// Event keys, as Settings.Events and the Events page name them.
const (
	EventUnaddressed    = "message.unaddressed"
	EventCallHeld       = "call.held"
	EventSessionStarted = "session.started"
	EventTurnEnded      = "turn.ended"
	EventSummaryDue     = "summary.due"
	EventAlertOpened    = "alert.opened"
	EventSkillLoaded    = "skill.loaded"
	EventScheduleFired  = "schedule.fired"
	EventPullMerged     = "pull_request.merged"
	EventMaintenance    = "maintenance"
	EventScheduledEvals = "evals.scheduled"
)

// How a job an event starts is dispatched (EventSetting.Dispatch).
const (
	DispatchHook   = "hook"
	DispatchShadow = "shadow"
	DispatchBus    = "bus"
)

// DefaultDispatch is a job's dispatch until a workspace flips it: its
// group reads every event and records what it would start, and the hook
// still starts it (the switch-over's second step).
const DefaultDispatch = DispatchShadow

// Naming's own settings.
const (
	// DefaultTitleLength is the longest generated title, in characters.
	DefaultTitleLength = 60
	// MinTitleLength is the shortest maximum a workspace may set.
	MinTitleLength = 20
)

// EventContract is what a handler of an event must be, and what its runs
// get: the tools, the model class and the answer's shape. The platform
// checks it when an admin picks an agent, and again as each run starts.
type EventContract struct {
	// Tools is "own" when runs keep the agent's tools, "read" for read
	// tools the work narrows, and "none".
	Tools string `json:"tools"`
	// Model is "any", "small" or "structured": a model that answers in the
	// event's output schema.
	Model string `json:"model"`
	// Output is the answer's shape, in words.
	Output string `json:"output"`
	// Reads is what the handler is sent, in words.
	Reads string `json:"reads"`
}

// EventInfo describes one system event: what it is, what it produces, its
// default handler and what may change.
type EventInfo struct {
	Key string `json:"key"`
	// Name is the event's name in a person's words.
	Name string `json:"name"`
	// Job is the item's name on the Events and Housekeeping pages.
	Job string `json:"job"`
	// Type is the catalog type the event arrives as.
	Type string `json:"type"`
	// Produces is what the platform keeps from a handler's answer.
	Produces string `json:"produces"`
	// Many is true for an event that takes Automations besides its default
	// handler; false is exactly one handler.
	Many bool `json:"many"`
	// Default is the default handler: an agent's name, or "" when the
	// platform handles it with no agent of its own (DefaultNote says how).
	Default     string `json:"default,omitempty"`
	DefaultNote string `json:"default_note,omitempty"`
	// Pick is true when an admin may choose its agent.
	Pick bool `json:"pick"`
	// Switch is true when the event may be turned off safely.
	Switch bool `json:"switch"`
	// Housekeeping is the meter's job the event's runs count under, ""
	// for none.
	Housekeeping string `json:"housekeeping,omitempty"`
	// Bus is true for an event whose job has a consumer group, so its
	// Dispatch may be set.
	Bus      bool          `json:"bus"`
	Contract EventContract `json:"contract"`
}

// SystemEvents are the system events, in the order the Events page lists
// them.
func SystemEvents() []EventInfo {
	return []EventInfo{
		{Key: EventUnaddressed, Name: "A message names no agent", Job: "Coordinator", Type: "message.posted.v1",
			Produces: "An answer, or a hand-off", Default: "", DefaultNote: "The workspace's default agent, set in the platform file",
			Contract: EventContract{Tools: "own", Model: "any", Output: "Free text", Reads: "The message and its session"}},
		{Key: EventCallHeld, Name: "A call is held", Job: "Approval", Type: "run.parked.v1",
			Produces: "Allow, deny with a reason, or ask a person", Default: BuiltinApprover, Pick: true,
			Housekeeping: HousekeepingApproval, Bus: true,
			Contract: EventContract{Tools: "none", Model: "structured", Output: "The approval schema, with a decision and a reason", Reads: "The call as the approval agent is shown it, and the session so far"}},
		{Key: EventSessionStarted, Name: "A session starts", Job: "Session Naming", Type: "session.started.v1",
			Produces: "A title", DefaultNote: "A small model of the session's own provider", Pick: true, Switch: true,
			Housekeeping: HousekeepingNaming, Bus: true,
			Contract: EventContract{Tools: "none", Model: "small", Output: "One line, within the maximum length", Reads: "The first message that asks for something, which every reader of the session reads"}},
		{Key: EventTurnEnded, Name: "A turn ends", Job: "Memory", Type: "run.completed.v1",
			Produces: "Proposed notes", Default: BuiltinHousekeeper, Pick: true, Switch: true,
			Housekeeping: HousekeepingMemory, Bus: true,
			Contract: EventContract{Tools: "none", Model: "any", Output: "Notes, one a line", Reads: "The turn, unless it carried private context"}},
		{Key: EventSummaryDue, Name: "A conversation grows long", Job: "Summaries", Type: "session.summary_due.v1",
			Produces: "A summary", Default: BuiltinHousekeeper, Pick: true, Switch: true,
			Housekeeping: HousekeepingSummaries, Bus: true,
			Contract: EventContract{Tools: "none", Model: "any", Output: "A summary", Reads: "The extract to summarize"}},
		{Key: EventAlertOpened, Name: "An alert opens", Job: "Alert Triage", Type: "alert.opened.v1",
			Produces: "A label: cause, severity, next step and related alerts", DefaultNote: "The rules, with no model", Pick: true, Switch: true, Many: true,
			Housekeeping: HousekeepingTriage, Bus: true,
			Contract: EventContract{Tools: "none", Model: "any", Output: "The triage shape", Reads: "The alert, its run's error and related alerts"}},
		{Key: EventSkillLoaded, Name: "A skill is loaded", Job: "Skills", Type: "an agent call",
			Produces: "Findings", Default: BuiltinSkillRunner,
			Contract: EventContract{Tools: "read", Model: "structured", Output: "Findings", Reads: "The task and the skill"}},
		{Key: EventScheduleFired, Name: "A schedule fires", Job: "Schedules", Type: "cron.tick.v1",
			Produces: "A session", DefaultNote: "Each schedule's own agent", Many: true,
			Contract: EventContract{Tools: "own", Model: "any", Output: "Free text", Reads: "The schedule's request"}},
		{Key: EventPullMerged, Name: "A pull request merges", Job: "Merges", Type: "github.pull_request.closed.v1",
			Produces: "A session", DefaultNote: "None, until an Automation is added", Many: true,
			Contract: EventContract{Tools: "own", Model: "any", Output: "Free text", Reads: "The pull request"}},
		{Key: EventMaintenance, Name: "Maintenance pass, every 15 minutes", Job: "Maintenance", Type: "cron.tick.v1",
			Produces: "Suggestions", DefaultNote: "The platform, with no model",
			Contract: EventContract{Tools: "none", Model: "none", Output: "Suggestions", Reads: "The workspace's agents and projects"}},
		{Key: EventScheduledEvals, Name: "Scheduled evals", Job: "Evals", Type: "cron.tick.v1",
			Produces: "Eval results", DefaultNote: "The platform",
			Contract: EventContract{Tools: "none", Model: "none", Output: "Eval results", Reads: "The suites a schedule names"}},
	}
}

// systemEvent is one event's description, and false for a key that names
// none.
func systemEvent(key string) (EventInfo, bool) {
	i := slices.IndexFunc(SystemEvents(), func(e EventInfo) bool { return e.Key == key })
	if i < 0 {
		return EventInfo{}, false
	}
	return SystemEvents()[i], true
}

// EventSetting is what a workspace chose for one system event.
type EventSetting struct {
	// Agent handles the event. Empty is its default handler.
	Agent string `json:"agent,omitempty"`
	// Off turns the event's agent off, where that is safe (EventInfo.Switch).
	Off bool `json:"off,omitempty"`
	// Dispatch is how its job starts: hook, shadow or bus. Empty is
	// DefaultDispatch.
	Dispatch string `json:"dispatch,omitempty"`
	// Rename, for Session Naming, names a session again as its topic moves.
	// Nil is on. It never replaces a title a person gave.
	Rename *bool `json:"rename,omitempty"`
	// MaxLength, for Session Naming, is the longest title in characters:
	// zero is DefaultTitleLength, and it is at most threads.MaxTitle.
	MaxLength int `json:"max_length,omitempty"`
}

// eventSettings reads a tenant's choices for each event, the older agent
// fields read into them: title_agent is Session Naming's agent,
// memory_agent Memory's and, until a workspace picks one, Summaries', and
// triage_agent Alert Triage's. A memory or triage event with no agent is
// off, as those fields were when empty.
func (s Settings) eventSettings() map[string]EventSetting {
	out := make(map[string]EventSetting, len(s.Events)+4)
	for k, v := range s.Events {
		out[k] = v
	}
	fill := func(key, agent string, offWhenNone bool) {
		// An explicit empty agent selects the event's default.
		if _, chosen := out[key]; !chosen {
			out[key] = EventSetting{Agent: agent, Off: offWhenNone && agent == ""}
		}
	}
	fill(EventSessionStarted, s.TitleAgent, false)
	fill(EventTurnEnded, s.MemoryAgent, true)
	fill(EventSummaryDue, s.MemoryAgent, true)
	fill(EventAlertOpened, s.TriageAgent, true)
	return out
}

// Event is a tenant's effective setting for one event: the agent that
// handles it ("" for the platform's own default with no agent), whether it
// is on, and its dispatch.
func (s Settings) Event(key string) EventSetting {
	v := s.eventSettings()[key]
	info, _ := systemEvent(key)
	if v.Agent == "" {
		v.Agent = info.Default
	}
	if !info.Switch {
		v.Off = false
	}
	switch {
	case !info.Bus:
		// An event with no group of its own has no dispatch.
		v.Dispatch = ""
	case v.Dispatch == "":
		v.Dispatch = DefaultDispatch
	}
	if key == EventSessionStarted && v.MaxLength == 0 {
		v.MaxLength = DefaultTitleLength
	}
	return v
}

// renames reports whether Session Naming names a session again as its topic
// moves.
func (v EventSetting) renames() bool { return v.Rename == nil || *v.Rename }

// dispatchOf is how a tenant's job for an event starts now. Settings that
// cannot be read keep the hook, which is how it ran before.
func (p *Platform) dispatchOf(tenant, key string) string {
	if _, ok := p.broker.(bus.Groups); !ok {
		return DispatchHook
	}
	cfg, err := p.settings.get(tenant)
	if err != nil {
		return DispatchHook
	}
	return cfg.Event(key).Dispatch
}

// A dispatch boundary keeps the old mode through an inclusive source timestamp.
// Only a settings change after a newer observed source needs another boundary.
type dispatchBoundary struct {
	Through time.Time `json:"through"`
	Mode    string    `json:"mode"`
}
type dispatchClock struct {
	Observed time.Time          `json:"observed"`
	Past     []dispatchBoundary `json:"past,omitempty"`
}

// sealDispatch runs in the same settings CAS as the change. Any source that a
// handler already observed keeps its mode, even when its other path arrives late.
func (s *storedSettings) sealDispatch(next Settings) {
	for key, clock := range s.DispatchClocks {
		old := s.Event(key).Dispatch
		if old == next.Event(key).Dispatch {
			continue
		}
		n := len(clock.Past)
		if n != 0 && !clock.Observed.After(clock.Past[n-1].Through) {
			continue
		}
		if n != 0 && clock.Past[n-1].Mode == old {
			clock.Past[n-1].Through = clock.Observed
		} else {
			clock.Past = append(clock.Past, dispatchBoundary{Through: clock.Observed, Mode: old})
		}
		s.DispatchClocks[key] = clock
	}
}

// dispatchAt and a settings change serialize on the same tenant record. Both
// paths supply the same immutable time of the parked event, alert, session, or run.
// Advancing the maximum before acting prevents a later settings save from
// retroactively changing an event's owner, including on another replica.
func (s *settings) dispatchAt(tenant, key string, source time.Time) (string, error) {
	var mode string
	err := s.update(tenant, func(v *storedSettings) error {
		clock, seen := v.DispatchClocks[key]
		mode = v.Event(key).Dispatch
		for _, boundary := range clock.Past {
			if !source.After(boundary.Through) {
				mode = boundary.Mode
				return state.ErrUnchanged
			}
		}
		if seen && !source.After(clock.Observed) {
			return state.ErrUnchanged
		}
		if v.DispatchClocks == nil {
			v.DispatchClocks = make(map[string]dispatchClock)
		}
		clock.Observed = source.UTC()
		v.DispatchClocks[key] = clock
		return nil
	})
	return mode, err
}

// A broker without durable groups leaves every job on its compatibility hook.
func (p *Platform) dispatchAt(tenant, key string, source time.Time) (string, error) {
	if _, ok := p.broker.(bus.Groups); !ok {
		return DispatchHook, nil
	}
	return p.settings.dispatchAt(tenant, key, source)
}

// A producer without a retryable return keeps the compatibility hook if the
// store cannot confirm that the group owns this event.
func (p *Platform) onBusAt(tenant, key string, source time.Time) bool {
	mode, err := p.dispatchAt(tenant, key, source)
	if err != nil {
		p.log.Warn("platform: could not establish system event dispatch; using its hook", "tenant", tenant, "event", key, "error", err)
		return false
	}
	return mode == DispatchBus
}

// normalEvents checks and canonicalizes the events a settings write names,
// and writes the older agent fields from them. stored is what the
// workspace held before; an agent is checked against its event's contract
// only when it changed, as automation rules are.
//
// An agent that reached an event only through an older field (legacy) is
// held to what that field held it to before: it is not checked against the
// contract here, and its runs are checked as they start.
func (p *Platform) normalEvents(ctx context.Context, tenant string, next *Settings, stored Settings, legacy map[string]bool) error {
	before := stored.eventSettings()
	out := make(map[string]EventSetting, len(next.Events))
	for key, v := range next.Events {
		info, ok := systemEvent(key)
		if !ok {
			return fmt.Errorf("%w: %q is not a system event", ErrSettings, key)
		}
		switch v.Dispatch {
		case "", DispatchHook, DispatchShadow, DispatchBus:
		default:
			return fmt.Errorf("%w: an event's dispatch is hook, shadow or bus", ErrSettings)
		}
		if v.Dispatch != "" && !info.Bus {
			return fmt.Errorf("%w: %s has no consumer group to dispatch on", ErrSettings, info.Name)
		}
		if _, supported := p.broker.(bus.Groups); !supported && v.Dispatch == DispatchBus && before[key].Dispatch != DispatchBus {
			return fmt.Errorf("%w: this broker has no durable consumer groups for %s", ErrSettings, info.Name)
		}
		if v.Off && !info.Switch {
			return fmt.Errorf("%w: %s cannot be turned off", ErrSettings, info.Name)
		}
		if key != EventSessionStarted && (v.Rename != nil || v.MaxLength != 0) {
			return fmt.Errorf("%w: only Session Naming has a title length and renames", ErrSettings)
		}
		if v.MaxLength != 0 && (v.MaxLength < MinTitleLength || v.MaxLength > threads.MaxTitle) {
			return fmt.Errorf("%w: a title's maximum length is from %d to %d characters", ErrSettings, MinTitleLength, threads.MaxTitle)
		}
		v.Agent = strings.TrimSpace(v.Agent)
		if v.Agent != "" && !info.Pick {
			return fmt.Errorf("%w: %s's handler is not chosen here", ErrSettings, info.Name)
		}
		if v.Agent != "" {
			rev, err := p.Catalog().Get(ctx, tenant, v.Agent, 0)
			if err != nil {
				return fmt.Errorf("%w: %q", ErrNoBaseline, v.Agent)
			}
			v.Agent = rev.Spec.Name
			if v.Agent != before[key].Agent && v.Agent != info.Default && !legacy[key] {
				if err := p.meetsContract(tenant, key, rev.Spec); err != nil {
					return err
				}
			}
		}
		if v.Agent == info.Default {
			// The default is kept as no choice, so a later default moves.
			v.Agent = ""
		}
		out[key] = v
	}
	next.Events = out
	next.TitleAgent = out[EventSessionStarted].Agent
	next.TriageAgent = triageAgentOf(out[EventAlertOpened])
	next.MemoryAgent = memoryAgentOf(out[EventTurnEnded])
	return nil
}

// triageAgentOf and memoryAgentOf are the older fields' values for an
// event's setting: its agent, or empty when it is off.
func triageAgentOf(v EventSetting) string {
	if v.Off {
		return ""
	}
	return v.Agent
}

func memoryAgentOf(v EventSetting) string {
	if v.Off {
		return ""
	}
	if v.Agent == "" {
		return BuiltinHousekeeper
	}
	return v.Agent
}

// ErrContract reports an agent that does not meet an event's contract.
var ErrContract = errors.New("platform: the agent does not meet the event's contract")

// meetsContract checks spec against the contract of the event key: its
// output shape, its model class and its home, which must let it read every
// event of its kind in the workspace.
func (p *Platform) meetsContract(tenant, key string, spec wire.AgentSpec) error {
	info, ok := systemEvent(key)
	if !ok {
		return fmt.Errorf("%w: %q is not a system event", ErrSettings, key)
	}
	if !info.Pick {
		return fmt.Errorf("%w: %s's handler is not chosen", ErrContract, info.Name)
	}
	switch info.Contract.Model {
	case "structured":
		if key == EventCallHeld && (spec.Output == nil || approve.CheckSchema(spec.Output.Schema) != nil) {
			return fmt.Errorf("%w: @%s does not answer in the approval schema, with a decision and a reason", ErrContract, spec.Name)
		}
	case "small":
		if !smallModel(spec.Model) {
			return fmt.Errorf("%w: @%s does not run on a small model", ErrContract, spec.Name)
		}
	}
	tree, err := p.Projects.Read(tenant)
	if err != nil {
		return err
	}
	if home, homed := tree.Home(spec.Name); homed && home != projects.Root {
		return fmt.Errorf("%w: @%s lives in a project, so it cannot read every event of its kind", ErrContract, spec.Name)
	}
	return nil
}

// smallModel reports whether model is a small one: a provider's small model
// (smallModels), or one its maker names small.
func smallModel(model string) bool {
	m := strings.ToLower(model)
	for _, small := range smallModels {
		if m == small {
			return true
		}
	}
	for _, word := range []string{"haiku", "mini", "flash", "nano", "small", "lite"} {
		if strings.Contains(m, word) {
			return true
		}
	}
	return false
}

// eventAgent is the agent that handles key in tenant now, "" for none: off,
// or the platform's own default with no agent.
func (p *Platform) eventAgent(tenant, key string) string {
	v := p.Settings(tenant).Event(key)
	if v.Off {
		return ""
	}
	return v.Agent
}

// EventsActedOn are the events each agent handles in tenant, by agent name,
// for the "Acts on" line of an agent's page.
func (p *Platform) EventsActedOn(tenant string) map[string][]string {
	cfg := p.Settings(tenant)
	out := map[string][]string{}
	for _, info := range SystemEvents() {
		v := cfg.Event(info.Key)
		if v.Off || v.Agent == "" {
			continue
		}
		name := wire.NormalizeName(v.Agent)
		if current, err := p.currentAgent(tenant, name); err == nil {
			name = current
		}
		out[name] = append(out[name], info.Key)
	}
	return out
}

// legacyEvents are the stored events changed by the older agent fields a
// client sent: an agent named there is the event's, and an empty memory or
// triage field turns its event off.
func legacyEvents(stored, next Settings) map[string]EventSetting {
	out := make(map[string]EventSetting, len(stored.Events)+3)
	for k, v := range stored.Events {
		out[k] = v
	}
	set := func(key, agent string, offWhenNone bool) {
		v := out[key]
		v.Agent = agent
		if offWhenNone {
			v.Off = agent == ""
		}
		out[key] = v
	}
	set(EventSessionStarted, next.TitleAgent, false)
	set(EventTurnEnded, next.MemoryAgent, true)
	set(EventAlertOpened, next.TriageAgent, true)
	return out
}
