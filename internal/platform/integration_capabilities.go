package platform

import (
	"context"
	"fmt"
	"slices"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
)

type InstallationEvent struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}
type InstallationAction struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	Category    string `json:"category"`
}
type InstallationCapabilities struct {
	Version         int                  `json:"version"`
	Managed         bool                 `json:"managed"`
	Legacy          bool                 `json:"legacy"`
	Events          []InstallationEvent  `json:"events"`
	Actions         []InstallationAction `json:"actions"`
	DeliverOutcomes bool                 `json:"deliver_outcomes"`
}

// capabilitiesEditable reports whether an administrator chooses a client's
// events and actions: any client but one the server's own configuration keeps
// (its environment, its spec file, or a program built on it).
func capabilitiesEditable(c clients.Client) bool {
	return c.Managed == "" || c.Managed == clients.ManagedInstall || c.Managed == clients.ManagedApp
}

func (p *Platform) ClientCapabilities(tenant, id string) (InstallationCapabilities, error) {
	c, err := p.Clients.Get(tenant, id)
	if err != nil {
		return InstallationCapabilities{}, err
	}
	out := InstallationCapabilities{Version: c.Version, Managed: !capabilitiesEditable(c), Legacy: c.Capabilities == nil, Events: []InstallationEvent{}, Actions: []InstallationAction{}, DeliverOutcomes: c.AllowsOutcomes()}
	for _, id := range clients.EventIDs(c.Surface) {
		out.Events = append(out.Events, InstallationEvent{ID: id, Enabled: c.AllowsEvent(id)})
	}
	if c.Managed == clients.ManagedApp {
		// The app the server starts has no connector here to list actions.
		// It carries one: what someone says in the console, to the channels
		// it may post to (relayConsole).
		out.Actions = append(out.Actions, InstallationAction{ID: "slack_post_message", Description: "Post what someone sends from the console to the Slack channels this app may post to", Enabled: c.AllowsAction("slack_post_message"), Category: string(p.categoryOf("slack_post_message"))})
		return out, nil
	}
	st := p.surfaces[string(c.Surface)].seat(tenant, id)
	if st == nil && c.Managed == clients.ManagedInstall {
		_, secrets, err := p.credentials(tenant, id, c.Credentials, ClientInput{})
		if err != nil {
			return out, err
		}
		st, err = p.dial(c, secrets)
		if err != nil {
			return out, err
		}
	}
	if st != nil {
		for _, a := range st.peer.Actions() {
			if len(out.Actions) >= 32 {
				break
			}
			out.Actions = append(out.Actions, InstallationAction{ID: a.Name, Description: a.Description, Enabled: c.AllowsAction(a.Name), Category: string(p.categoryOf(a.Name))})
		}
		if _, ok := st.commenter.(transport.DraftPullAPI); st.installed != nil && ok && len(out.Actions) < 32 {
			out.Actions = append(out.Actions, InstallationAction{
				ID: ToolGitHubDraft, Description: "Open an approved draft pull request from a private coding session",
				Enabled: c.Capabilities != nil && c.AllowsAction(ToolGitHubDraft), Category: string(p.categoryOf(ToolGitHubDraft)),
			})
		}
		if st.pusher != nil && len(out.Actions) < 32 {
			out.Actions = append(out.Actions, InstallationAction{
				ID: ToolGitHubPushPR, Description: "Push a tested fix to a pull request's own branch, for the person who asked when they can write to the repository",
				Enabled: c.AllowsAction(ToolGitHubPushPR), Category: string(p.categoryOf(ToolGitHubPushPR)),
			})
		}
		if st.pusher != nil && st.workflows != nil && len(out.Actions) < 32 {
			out.Actions = append(out.Actions, InstallationAction{
				ID: ToolGitHubRerunCI, Description: "Rerun a failed GitHub Actions run once on a commit of a pull request someone asked to have watched",
				Enabled: c.AllowsAction(ToolGitHubRerunCI), Category: string(p.categoryOf(ToolGitHubRerunCI)),
			})
		}
	}
	return out, nil
}
func (p *Platform) SetClientCapabilities(_ context.Context, who auth.Principal, id string, version int, next clients.Capabilities) (InstallationCapabilities, error) {
	if !who.Can(auth.ClientsWrite) {
		return InstallationCapabilities{}, auth.ErrForbidden
	}
	p.clientsMu.Lock()
	defer p.clientsMu.Unlock()
	c, err := p.Clients.Get(who.Tenant, id)
	if err != nil {
		return InstallationCapabilities{}, err
	}
	if !capabilitiesEditable(c) {
		return InstallationCapabilities{}, clients.ErrManaged
	}
	if c.Version != version {
		return InstallationCapabilities{}, fmt.Errorf("%w: installation changed; reload", clients.ErrExists)
	}
	inventory, err := p.ClientCapabilities(who.Tenant, id)
	if err != nil {
		return InstallationCapabilities{}, err
	}
	for _, name := range next.Actions {
		if !slices.ContainsFunc(inventory.Actions, func(a InstallationAction) bool { return a.ID == name }) {
			return InstallationCapabilities{}, fmt.Errorf("%w: action is not registered by this installation", clients.ErrInvalid)
		}
	}
	c.Capabilities = &next
	if err := c.Validate(); err != nil {
		return InstallationCapabilities{}, err
	}
	attempt, err := p.BeginAudit(who, audit.Change{Action: "client.capabilities", Resource: "client", ID: id, Route: "PUT /api/clients/{id}/capabilities", Rule: string(auth.ClientsWrite), After: map[string]string{"events": fmt.Sprint(len(next.Events)), "actions": fmt.Sprint(len(next.Actions)), "deliver_outcomes": fmt.Sprint(next.DeliverOutcomes)}})
	if err != nil {
		return InstallationCapabilities{}, err
	}
	_, err = p.Clients.Update(who.Tenant, c, p.now())
	if done := attempt.Finish(err); done != nil {
		p.LogAuditCompletionFailure(done)
	}
	if err != nil {
		return InstallationCapabilities{}, err
	}
	return p.ClientCapabilities(who.Tenant, id)
}
