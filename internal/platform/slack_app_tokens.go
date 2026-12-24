package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/connectionauth"
)

// SlackAppTokens are the two tokens a Slack app the server starts runs with.
// They are handed to that app, and never returned by the API, logged or put
// in an error.
type SlackAppTokens struct {
	// Bot is the bot user token (xoxb-), App the app-level token (xapp-).
	Bot, App string
}

// SlackAppSecrets writes those tokens, each as a value the workspace keeps or
// as a reference to one in the server's environment that the workspace was
// given. One left empty stays as it is.
type SlackAppSecrets struct {
	Bot, App clients.SecretInput
}

// maxSlackToken bounds one token written through the API.
const maxSlackToken = 1024

// SlackAppTokens are the tokens an administrator gave the Slack app a server
// starts in a team, each "" where the Platform document's is used.
func (p *Platform) SlackAppTokens(tenant, team string) SlackAppTokens {
	c, err := p.Clients.Get(tenant, SlackAppClient(team))
	if err != nil || c.Managed != clients.ManagedApp {
		return SlackAppTokens{}
	}
	held := func(name string, ref clients.SecretRef) string {
		var v string
		switch {
		case !ref.Set:
		case ref.Ref != "":
			v, _ = p.envSecret(tenant, ref.Ref)
		default:
			v, _ = p.secrets.Get(tenant, c.ID, name)
		}
		return v
	}
	return SlackAppTokens{Bot: held(clients.SecretToken, c.Credentials.Token), App: held(clients.SecretApp, c.Credentials.AppToken)}
}

// readSlackSecret is the token one input names, or "" for an empty one.
func (p *Platform) readSlackSecret(tenant, what string, in clients.SecretInput) (string, error) {
	switch {
	case in.Value != "" && in.Ref != "":
		return "", refusedTokens(fmt.Sprintf("Give the %s as a value or a reference, not both", what))
	case in.Ref == "":
		return in.Value, nil
	}
	v, ok := p.envSecret(tenant, in.Ref)
	if !ok {
		return "", errSecretRef
	}
	return v, nil
}

// refusedTokens says why tokens were not taken, in words for the person who
// gave them. It is clients.ErrInvalid to a caller.
type refusedTokens string

func (e refusedTokens) Error() string { return string(e) }

func (refusedTokens) Is(target error) bool { return target == clients.ErrInvalid }

// SetSlackAppTokens replaces the tokens of the Slack app the server starts,
// in place of the ones its Platform document names. One left empty stays as
// it is. Each is checked with Slack before it is kept (the bot token must
// answer for the app's own team), so a token that would take the app down is
// refused and the app keeps running on what it has. The app restarts with
// the new ones on whichever replica runs it.
func (p *Platform) SetSlackAppTokens(ctx context.Context, who auth.Principal, id string, given SlackAppSecrets) (clients.Client, error) {
	c, err := p.slackAppFor(who, id)
	if err != nil {
		return clients.Client{}, err
	}
	for _, s := range []*clients.SecretInput{&given.Bot, &given.App} {
		s.Value, s.Ref = strings.TrimSpace(s.Value), strings.TrimSpace(s.Ref)
	}
	var in SlackAppTokens
	if in.Bot, err = p.readSlackSecret(who.Tenant, "bot token", given.Bot); err != nil {
		return clients.Client{}, err
	}
	if in.App, err = p.readSlackSecret(who.Tenant, "app-level token", given.App); err != nil {
		return clients.Client{}, err
	}
	switch {
	case in.Bot == "" && in.App == "":
		return clients.Client{}, refusedTokens("Give a bot token, an app-level token or both")
	case len(in.Bot) > maxSlackToken || len(in.App) > maxSlackToken:
		return clients.Client{}, refusedTokens(fmt.Sprintf("A Slack token is at most %d characters", maxSlackToken))
	case in.Bot != "" && !strings.HasPrefix(in.Bot, "xoxb-"):
		return clients.Client{}, refusedTokens("A bot token starts with xoxb-")
	case in.App != "" && !strings.HasPrefix(in.App, "xapp-"):
		return clients.Client{}, refusedTokens("An app-level token starts with xapp-")
	}
	if in.Bot != "" {
		switch err := connectionauth.ProbeNative(ctx, string(clients.Slack), in.Bot, c.Identity.Team, p.cfg.ConnectionCheckHTTP); {
		case errors.Is(err, connectionauth.ErrRejected):
			return clients.Client{}, refusedTokens("Slack refused the bot token, so nothing changed")
		case err != nil:
			return clients.Client{}, refusedTokens(fmt.Sprintf("The bot token could not be checked for Slack team %s, so nothing changed", c.Identity.Team))
		}
	}
	if in.App != "" {
		switch err := connectionauth.ProbeSlackSocket(ctx, in.App, p.cfg.ConnectionCheckHTTP); {
		case errors.Is(err, connectionauth.ErrRejected):
			return clients.Client{}, refusedTokens("Slack refused the app-level token, so nothing changed")
		case err != nil:
			return clients.Client{}, refusedTokens("The app-level token could not open a connection to Slack, so nothing changed; it needs the connections:write scope")
		}
	}
	return p.writeSlackAppTokens(who, id, "PUT /api/v1/clients/{id}/app-tokens", given)
}

// ResetSlackAppTokens forgets the tokens an administrator gave the Slack app
// the server starts, so it runs with its Platform document's again.
func (p *Platform) ResetSlackAppTokens(_ context.Context, who auth.Principal, id string) (clients.Client, error) {
	if _, err := p.slackAppFor(who, id); err != nil {
		return clients.Client{}, err
	}
	return p.writeSlackAppTokens(who, id, "DELETE /api/v1/clients/{id}/app-tokens", SlackAppSecrets{})
}

// slackAppFor is the Slack app the server starts that id names, for someone
// who may change clients. Any other client's credentials are changed on its
// own record, or by connecting it again.
func (p *Platform) slackAppFor(who auth.Principal, id string) (clients.Client, error) {
	if !who.Can(auth.ClientsWrite) {
		return clients.Client{}, auth.ErrForbidden
	}
	c, err := p.Clients.Get(who.Tenant, id)
	if err != nil {
		return clients.Client{}, err
	}
	if c.Managed != clients.ManagedApp || c.Surface != clients.Slack {
		return clients.Client{}, refusedTokens("Only the Slack app this server starts has these tokens")
	}
	return c, nil
}

// writeSlackAppTokens keeps in and says so on the record, or forgets both
// when in is empty. The secrets are written before the record says they are
// set, and dropped after it stops saying so.
func (p *Platform) writeSlackAppTokens(who auth.Principal, id, route string, in SlackAppSecrets) (clients.Client, error) {
	p.clientsMu.Lock()
	defer p.clientsMu.Unlock()
	c, err := p.Clients.Get(who.Tenant, id)
	if err != nil {
		return clients.Client{}, err
	}
	reset := in == SlackAppSecrets{}
	next := c
	settle := func(had clients.SecretRef, in clients.SecretInput) clients.SecretRef {
		switch {
		case reset:
			return clients.SecretRef{}
		case in.Empty():
			return had
		}
		return clients.SecretRef{Set: true, Ref: in.Ref}
	}
	next.Credentials.Token = settle(c.Credentials.Token, in.Bot)
	next.Credentials.AppToken = settle(c.Credentials.AppToken, in.App)
	word := func(set, given bool) string {
		switch {
		case given:
			return "replaced"
		case set:
			return "kept"
		}
		return "the platform's"
	}
	attempt, err := p.BeginAudit(who, audit.Change{Action: "client.credentials", Resource: "client", ID: id, Route: route, Rule: string(auth.ClientsWrite), After: map[string]string{
		"bot_token": word(next.Credentials.Token.Set, !in.Bot.Empty()), "app_token": word(next.Credentials.AppToken.Set, !in.App.Empty()),
	}})
	if err != nil {
		return clients.Client{}, err
	}
	saved, err := func() (clients.Client, error) {
		for name, s := range map[string]clients.SecretInput{clients.SecretToken: in.Bot, clients.SecretApp: in.App} {
			if s.Empty() {
				continue
			}
			// A reference writes an empty value, which forgets the stored one.
			if err := p.secrets.Put(who.Tenant, id, name, s.Value); err != nil {
				return clients.Client{}, err
			}
		}
		saved, err := p.Clients.Update(who.Tenant, next, p.now())
		if err == nil && reset {
			err = p.secrets.Drop(who.Tenant, id)
		}
		return saved, err
	}()
	if done := attempt.Finish(err); done != nil {
		p.LogAuditCompletionFailure(done)
	}
	if err != nil {
		return clients.Client{}, err
	}
	p.touchClients()
	p.log.Info("platform: the Slack app's tokens changed", "tenant", who.Tenant, "client", id, "reset", reset, "by", who.Subject)
	return saved, nil
}

// slackAppBotToken is the bot token the Slack app the server starts runs
// with now: an administrator's, else its Platform document's.
func (p *Platform) slackAppBotToken(ctx context.Context, c clients.Client) (string, error) {
	if given := p.SlackAppTokens(c.Tenant, c.Identity.Team); given.Bot != "" {
		return given.Bot, nil
	}
	if p.cfg.SlackAppToken == nil {
		return "", connectionauth.ErrReconnect
	}
	return p.cfg.SlackAppToken(ctx, c.Tenant, c.Identity.Team)
}
