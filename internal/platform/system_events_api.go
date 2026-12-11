package platform

import (
	"context"
	"slices"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
)

// What Settings › Workspace › Events and Automations › Housekeeping read.

// maxEventAgents bounds the agents one Events read checks against the
// contracts: a page of the directory.
const maxEventAgents = wire.MaxPageSize

// EventItem is one system event as Settings › Workspace › Events shows it.
type EventItem struct {
	EventInfo
	// Setting is the workspace's effective choice: its agent, on or off,
	// dispatch and the event's own settings.
	Setting EventSetting `json:"setting"`
	// Agents are the agents that meet the event's contract, which its
	// picker lists. Empty for an event whose handler is not chosen here.
	Agents []string `json:"agents"`
	// Runs and SpendMicros are its job's last 7 days. A reader without
	// billing:read is sent no spend.
	Runs        int   `json:"runs"`
	SpendMicros int64 `json:"spend_micros,omitempty"`
}

// SettingsEvents lists every system event with the workspace's choice for
// it and the agents its picker may offer, for who.
func (p *Platform) SettingsEvents(ctx context.Context, who auth.Principal) ([]EventItem, error) {
	cfg := p.Settings(who.Tenant)
	usage, err := p.HousekeepingUsage(who.Tenant)
	if err != nil {
		return nil, err
	}
	revs, _, err := p.Catalog().List(ctx, who.Tenant, wire.Page{Size: maxEventAgents})
	if err != nil {
		return nil, err
	}
	seer := p.Seer(who)
	billing := who.Can(auth.BillingRead)
	out := make([]EventItem, 0, len(SystemEvents()))
	for _, info := range SystemEvents() {
		item := EventItem{EventInfo: info, Setting: cfg.Event(info.Key), Agents: []string{}}
		// An agent the reader may not read is not named to them.
		if item.Setting.Agent != "" && !seer.Agent(item.Setting.Agent) {
			item.Setting.Agent = ""
		}
		if info.Pick {
			for _, r := range revs {
				name := r.Spec.Name
				if !seer.Agent(name) || p.AgentRetired(who.Tenant, name) {
					continue
				}
				if name == info.Default || name == item.Setting.Agent || p.meetsContract(who.Tenant, info.Key, r.Spec) == nil {
					item.Agents = append(item.Agents, name)
				}
			}
			slices.Sort(item.Agents)
		}
		for _, j := range usage.Jobs {
			if j.Job == info.Housekeeping {
				item.Runs = j.Runs
				if billing {
					item.SpendMicros = j.SpendMicros
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// HousekeepingEvent is one default handler's row in Automations ›
// Housekeeping: its last 7 days and its newest record who may read. An
// admin (agents:write and projects:govern) also reads its consumer group:
// lag, dead events and, in shadow, the comparison with its hook.
type HousekeepingEvent struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Job  string `json:"job"`
	// Housekeeping is the meter's job its runs are listed under.
	Housekeeping string            `json:"housekeeping"`
	Agent        string            `json:"agent,omitempty"`
	Off          bool              `json:"off,omitempty"`
	Runs         int               `json:"runs"`
	SpendMicros  int64             `json:"spend_micros,omitempty"`
	Last         *HousekeepingRun  `json:"last,omitempty"`
	Group        *EventGroupStatus `json:"group,omitempty"`
	NoticeGroup  *EventGroupStatus `json:"notice_group,omitempty"`
}

// HousekeepingEvents lists each default handler's row for who.
func (p *Platform) HousekeepingEvents(ctx context.Context, who auth.Principal) ([]HousekeepingEvent, error) {
	cfg := p.Settings(who.Tenant)
	usage, err := p.HousekeepingUsage(who.Tenant)
	if err != nil {
		return nil, err
	}
	// A group's state names runs and sessions across the workspace: only
	// someone who reads every project reads it.
	billing, admin := who.Can(auth.BillingRead), who.Can(auth.AgentsWrite) && who.Can(auth.ProjectsGovern)
	seer := p.Seer(who)
	var out []HousekeepingEvent
	for _, info := range SystemEvents() {
		if info.Housekeeping == "" {
			continue
		}
		v := cfg.Event(info.Key)
		row := HousekeepingEvent{Key: info.Key, Name: info.Name, Job: info.Job, Housekeeping: info.Housekeeping, Agent: v.Agent, Off: v.Off}
		// An agent the reader may not read is not named to them.
		if row.Agent != "" && !seer.Agent(row.Agent) {
			row.Agent = ""
		}
		for _, j := range usage.Jobs {
			if j.Job == info.Housekeeping {
				row.Runs = j.Runs
				if billing {
					row.SpendMicros = j.SpendMicros
				}
			}
		}
		page, _, err := p.HousekeepingRuns(ctx, who, info.Housekeeping, "")
		if err != nil {
			return nil, err
		}
		if len(page) > 0 {
			last := page[0]
			row.Last = &last
		}
		for _, g := range p.systemGroups() {
			if !admin || g.event != info.Key {
				continue
			}
			status, err := p.groupStatus(ctx, who.Tenant, g)
			if err != nil {
				return nil, err
			}
			if g.name == groupAlertNotice {
				row.NoticeGroup = &status
			} else {
				row.Group = &status
			}
		}
		out = append(out, row)
	}
	return out, nil
}
