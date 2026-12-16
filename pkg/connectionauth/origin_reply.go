package connectionauth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
)

// OriginReply lives only inside the sealed, one-use browser transaction.
// The callback cannot replace the text, linked identity or destination.
type OriginReply struct {
	Session, Client, Channel, Thread, Team, User, Text string
}

// BeginReply authorizes only the reviewed reply, independently of account linking.
func (m *Manager) BeginReply(ctx context.Context, tenant, person, provider, binding string, reply OriginReply) (Authorization, error) {
	if m == nil || !identity(tenant, person) || binding == "" || len(binding) > 512 || reply.User == "" || reply.Session == "" || reply.Text == "" {
		return Authorization{}, ErrInvalid
	}
	p, ok := m.providers[provider]
	if !ok {
		return Authorization{}, ErrUnavailable
	}
	switch provider {
	case "slack-account":
		if p.Revoke != RevokeSlack || p.Resource != "https://slack.com/api/" || reply.Team == "" {
			return Authorization{}, ErrInvalid
		}
		p.AuthorizationURL = "https://slack.com/oauth/v2/authorize"
		p.TokenURL = "https://slack.com/api/oauth.v2.access"
		p.Scopes = nil
	case "github-account":
		if p.Revoke != RevokeGitHubApp || p.Resource != "https://api.github.com/" {
			return Authorization{}, ErrInvalid
		}
	default:
		return Authorization{}, ErrInvalid
	}
	if err := m.limitPending(tenant, person, provider); err != nil {
		return Authorization{}, err
	}
	return m.begin(ctx, tenant, person, person, provider, p, binding, nil, &reply)
}

// Slack returns the human token inside authed_user. Never use the installation
// token, even when Slack returns both in the same response.
func (m *Manager) slackReplyToken(ctx context.Context, tx transaction, code string) (*oauth2.Token, error) {
	form := url.Values{"client_id": {tx.ClientID}, "client_secret": {tx.ClientSecret}, "redirect_uri": {m.cfg.RedirectURL}, "code": {code}, "code_verifier": {tx.Verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tx.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, ErrReconnect
	}
	defer resp.Body.Close()
	var out struct {
		OK   bool
		Team struct{ ID string }
		User struct {
			ID, Scope string
			Token     string `json:"access_token"`
			Kind      string `json:"token_type"`
		} `json:"authed_user"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, MaxIdentity)).Decode(&out) != nil || !out.OK || out.User.Token == "" {
		return nil, ErrReconnect
	}
	if out.User.Kind != "user" || out.Team.ID != tx.Reply.Team || out.User.ID != tx.Reply.User || !strings.Contains(","+out.User.Scope+",", ",chat:write,") {
		m.revoke(ctx, tx, out.User.Token)
		return nil, ErrReconnect
	}
	return &oauth2.Token{AccessToken: out.User.Token, TokenType: "Bearer"}, nil
}

// CompleteReply spends the state before handing a short-lived authenticated
// client to the platform. The token is never stored as a connected account.
func (m *Manager) CompleteReply(ctx context.Context, tenant, person, provider, nonce, code, binding string, post func(OriginReply, *http.Client) error) error {
	if binding == "" || post == nil {
		return ErrInvalid
	}
	tx, tok, _, err := m.exchange(ctx, tenant, person, person, provider, nonce, code, binding, true)
	if err != nil {
		return err
	}
	defer m.revoke(ctx, tx, tok.AccessToken)
	client := *m.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Transport = &oauth2.Transport{Base: m.client.Transport, Source: oauth2.StaticTokenSource(tok)}
	return post(*tx.Reply, &client)
}
