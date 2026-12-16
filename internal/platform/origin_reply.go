package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/connectionauth"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/threads"
)

// OriginReplyInput carries the destination the person reviewed. Only a
// matching server-owned root surface can supply an outbound destination.
type OriginReplyInput struct {
	Session string `json:"session"`
	Client  string `json:"client"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	Text    string `json:"text"`
}

var originRepo = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+$")
var originIssue = regexp.MustCompile("^(pull|issues)/[1-9][0-9]*$")
var originChannel = regexp.MustCompile("^[CDG][A-Z0-9]+$")
var originTS = regexp.MustCompile("^[0-9]+[.][0-9]+$")

func (p *Platform) replyIntent(ctx context.Context, who auth.Principal, name string, in OriginReplyInput) (connectionauth.OriginReply, error) {
	var zero connectionauth.OriginReply
	if who.Kind != auth.User || who.Subject == "" || !who.Can(auth.RunsWrite) || !who.Can(auth.RunsRead) || strings.TrimSpace(in.Text) == "" || utf8.RuneCountInString(in.Text) > 4000 || strings.ContainsRune(in.Text, 0) {
		return zero, ErrForbidden
	}
	th, err := p.SessionRecord(ctx, who, in.Session)
	sf := threads.Surface{Client: in.Client, Channel: in.Channel, TS: in.Thread}
	if err != nil || th.Surface == nil || *th.Surface != sf || th.Session == nil || threads.SessionParent(th.Session.Parent) || th.ReadOnly || th.Fork != nil || th.Archive != nil {
		return zero, ErrForbidden
	}
	if _, err = p.mayPost(who, Place{Project: th.Project, Thread: th.ID}, projects.Member); err != nil {
		return zero, err
	}
	c, err := p.Clients.Get(who.Tenant, sf.Client)
	if err != nil || !c.Enabled || !c.AllowsOutcomes() {
		return zero, ErrForbidden
	}
	team := ""
	switch name {
	case SlackAccount:
		if c.Surface != clients.Slack || c.Identity.Team == "" || c.Slack == nil ||
			!slices.Contains(c.Slack.ActionChannels, sf.Channel) || !c.AllowsAction("slack_post_message") ||
			!originChannel.MatchString(sf.Channel) || !originTS.MatchString(sf.TS) {
			return zero, ErrForbidden
		}
		if d, bound := p.bridgeDirection(c, sf.Channel); bound && (!d.AllowsInbound() || !d.AllowsOutcomes()) {
			return zero, ErrForbidden
		}
		team = c.Identity.Team
	case GitHubAccount:
		if c.Surface != clients.GitHub || c.GitHub == nil || !c.AllowsAction("github_comment") ||
			!slices.ContainsFunc(c.GitHub.ActionRepositories, func(r string) bool { return strings.EqualFold(r, sf.Channel) }) ||
			!originRepo.MatchString(sf.Channel) || !originIssue.MatchString(sf.TS) ||
			th.Session.Parent != "github://"+sf.Channel+"/"+sf.TS {
			return zero, ErrForbidden
		}
		_, repo, _ := strings.Cut(sf.Channel, "/")
		if repo == "." || repo == ".." {
			return zero, ErrForbidden
		}
	default:
		return zero, ErrForbidden
	}
	surface, _ := accountSurface(name)
	linked, err := p.Accounts.Mine(who.Tenant, surface, who.Subject)
	if err != nil {
		return zero, err
	}
	for _, a := range linked {
		if a.Team == team && a.ID != "" {
			return connectionauth.OriginReply{Session: th.ID, Client: c.ID, Channel: sf.Channel, Thread: sf.TS, Team: team, User: a.ID, Text: in.Text}, nil
		}
	}
	return zero, fmt.Errorf("%w: link your account for this destination first", ErrAccountRefused)
}

// CompleteOriginReply redeems one bound browser consent and audits its delivery.
func (p *Platform) CompleteOriginReply(ctx context.Context, who auth.Principal, name, nonce, code, binding string) error {
	if !IsAccountLink(name) || who.Kind != auth.User || who.Subject == "" || binding == "" || !who.Can(auth.RunsWrite) {
		p.EndAccountLink(who, nonce, "POST /api/connections/{provider}/callback")
		return ErrForbidden
	}
	return p.ConnectionAuth.CompleteReply(ctx, who.Tenant, who.Subject, name, nonce, code, binding, func(reply connectionauth.OriginReply, client *http.Client) error {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		attempt, err := p.BeginAudit(who, audit.Change{Action: "session.origin_reply", Resource: "session", ID: reply.Session, Subject: who.Subject, Route: "POST /api/connections/{provider}/callback", Rule: string(auth.RunsWrite)})
		if err != nil {
			return err
		}
		err = p.sendOriginReply(ctx, who, name, reply, client)
		if completion := attempt.Finish(err); completion != nil {
			p.LogAuditCompletionFailure(completion)
		}
		return err
	})
}

func (p *Platform) sendOriginReply(ctx context.Context, who auth.Principal, name string, r connectionauth.OriginReply, client *http.Client) error {
	if name == GitHubAccount {
		raw, err := replyRequest(ctx, client, "https://api.github.com/user", nil, 200)
		if err != nil {
			return err
		}
		a, err := githubIdentity(raw)
		if err != nil || a.ID != r.User {
			return ErrForbidden
		}
	}
	// Consent can outlive membership, account links or a client's write grants.
	current, err := p.replyIntent(ctx, who, name, OriginReplyInput{r.Session, r.Client, r.Channel, r.Thread, r.Text})
	if err != nil || current != r {
		return ErrForbidden
	}
	if name == SlackAccount {
		raw, err := replyRequest(ctx, client, "https://slack.com/api/chat.postMessage", map[string]any{"channel": r.Channel, "thread_ts": r.Thread, "text": r.Text, "unfurl_links": false, "unfurl_media": false}, 200)
		if err != nil {
			return err
		}
		var result struct {
			OK          bool
			Channel, TS string
		}
		if json.Unmarshal(raw, &result) != nil || !result.OK || result.Channel != r.Channel || result.TS == "" {
			return connectionauth.ErrReconnect
		}
		return nil
	}
	_, number, _ := strings.Cut(r.Thread, "/")
	_, err = replyRequest(ctx, client, "https://api.github.com/repos/"+r.Channel+"/issues/"+number+"/comments", map[string]any{"body": r.Text}, 201)
	return err
}

// No retries on an ambiguous write. The original provider event is the only
// ingress for an agent turn. Do not also start a console run.
func replyRequest(ctx context.Context, client *http.Client, endpoint string, body map[string]any, status int) ([]byte, error) {
	method := http.MethodGet
	var data io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		data = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, data)
	if err != nil {
		return nil, connectionauth.ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, connectionauth.ErrReconnect
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, connectionauth.MaxIdentity+1))
	if resp.StatusCode != status || err != nil || len(raw) > connectionauth.MaxIdentity {
		return nil, connectionauth.ErrReconnect
	}
	return raw, nil
}
