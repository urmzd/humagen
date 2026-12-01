package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/state"
	ghtransport "github.com/urmzd/saige/flow/connectors/github"
)

// Telling an asker how to link.
//
// Someone who asks on GitHub or Slack without a linked account is told,
// once in each conversation, how to link one: on GitHub a short reply on
// the issue or pull request, which names no address, since the console may
// be private and the reply is public; in Slack a message only they see,
// with the console's address, since a Slack workspace is private. Whether
// they are told depends on the link alone, never on a client's people map,
// so the note says nothing about whom anyone maps to. It is sent only while
// the surface's account linking is configured. A note is remembered by the
// conversation and the surface's user id, in the store every process shares,
// so a second process does not send it again.

// linkPrompt records that a surface user was told how to link in one
// conversation.
type linkPrompt struct {
	At time.Time `json:"at"`
}

// linkPromptTimeout bounds posting one note on GitHub.
const linkPromptTimeout = 30 * time.Second

// promptKey is a conversation's and a user's key: hashed, so neither a
// repository's name nor a Slack channel is a key's length limit.
func promptKey(surface string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return surface + "/" + hex.EncodeToString(sum[:])
}

// claimPrompt reports whether a user is to be told in a conversation: true
// once, for the first caller in any process. A store that cannot be written
// tells nobody.
func (p *Platform) claimPrompt(tenant, key string) bool {
	if p.linkPrompts == nil {
		return false
	}
	b := p.linkPrompts.Batch()
	b.Create(tenant, key, linkPrompt{At: p.now()})
	err := b.Commit()
	if err != nil && !errors.Is(err, state.ErrConflict) {
		p.log.Warn("platform: a link note could not be recorded, so it is not sent", "tenant", tenant, "error", err)
	}
	return err == nil
}

// githubLinkNote is the reply that tells a GitHub user how to link. It
// names no address.
func (p *Platform) githubLinkNote(tenant, login string) string {
	product := p.Names(tenant).Product()
	return fmt.Sprintf("@%s To have %s act as you, link your GitHub account in %s under Settings, Connected accounts. You are told this once in each conversation.", login, product, product)
}

// slackLinkNote is the message that tells a Slack user how to link, with
// the console's address when it is known.
func (p *Platform) slackLinkNote(tenant string) string {
	product := p.Names(tenant).Product()
	where := "under Settings, Connected accounts"
	if at := p.consoleURL("/settings/connections"); at != "" {
		where = "under <" + at + "|Connected accounts>"
	}
	return fmt.Sprintf("Your Slack account is not linked to %s, so nothing was started. Link it in %s %s, then ask again.", product, product, where)
}

// consoleURL is an address in the console, or "" without a canonical one.
func (p *Platform) consoleURL(path string) string {
	if p.cfg.PublicURL == "" {
		return ""
	}
	base, err := url.Parse(p.cfg.PublicURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return ""
	}
	base.Path = strings.TrimRight(base.Path, "/") + path
	return base.String()
}

// slackNotLinked decides whether a Slack user a client refused is told how
// to link, in a channel and the thread in it: only someone writing from the
// client's own team, nobody linked, while Slack account linking is
// configured, once per conversation.
func (p *Platform) slackNotLinked(c clients.Client, team, user, channel, thread string) (string, bool) {
	current, enabled := p.currentInstallation(c)
	if !enabled || !p.ConnectionAuth.Available(SlackAccount) || current.Identity.Team == "" || team != current.Identity.Team || user == "" || channel == "" {
		return "", false
	}
	if _, err := p.Accounts.Get(current.Tenant, accounts.Slack, team, user); !errors.Is(err, accounts.ErrNotFound) {
		return "", false
	}
	if !p.claimPrompt(current.Tenant, promptKey(accounts.Slack, current.ID, team, channel, thread, user)) {
		return "", false
	}
	return p.slackLinkNote(current.Tenant), true
}

// slackNotConnected is the reply a refused slash command gets: how to link,
// while Slack account linking is configured, else "" for the connector's
// own.
func (p *Platform) slackNotConnected(c clients.Client) string {
	if !p.ConnectionAuth.Available(SlackAccount) {
		return ""
	}
	return p.slackLinkNote(c.Tenant)
}

// commenter posts a comment on an issue or pull request.
type commenter interface {
	CreateComment(ctx context.Context, ref ghtransport.Ref, body string) (int64, error)
}

// promptGitHubLink tells a GitHub user who asked on an issue or pull
// request, and linked no account in the workspace, how to link one, once in
// that conversation. It posts beside the delivery, which never waits on it.
func (s *surface) promptGitHubLink(st *seat, c clients.Client, login string, id int64, repo string, number int) {
	if st.commenter == nil || id <= 0 || login == "" || number <= 0 || !c.AllowsOutcomes() || !s.p.ConnectionAuth.Available(GitHubAccount) || s.p.githubLinked(c.Tenant, id) {
		return
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !s.p.claimPrompt(c.Tenant, promptKey(accounts.GitHub, c.ID, strings.ToLower(repo), strconv.Itoa(number), strconv.FormatInt(id, 10))) {
		return
	}
	body := s.p.githubLinkNote(c.Tenant, login)
	s.p.notes.Add(1)
	go func() {
		defer s.p.notes.Done()
		ctx, cancel := context.WithTimeout(context.Background(), linkPromptTimeout)
		defer cancel()
		if _, err := st.commenter.CreateComment(ctx, ghtransport.Ref{Owner: owner, Repo: name, Number: number}, body); err != nil {
			s.p.log.Warn("platform: a GitHub user could not be told how to link their account", "tenant", c.Tenant, "client", c.ID, "repository", repo, "number", number, "error", err)
		}
	}()
}

// WaitLinkNotes waits for the link notes being posted on GitHub. Tests use
// it.
func (p *Platform) WaitLinkNotes() { p.notes.Wait() }
