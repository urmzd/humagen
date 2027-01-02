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
	"sync"
	"time"

	ghtransport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/state"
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

// linkPromptKeep is how long a note is remembered. Past it the record is
// swept, and the user may be told again in that conversation.
const linkPromptKeep = 30 * 24 * time.Hour

// linkPromptSweepEvery is how often a tenant's notes are swept, one page at
// a time, as notes are claimed.
const linkPromptSweepEvery = time.Minute

// promptSweeper walks each tenant's notes a page at a time, past where the
// last sweep stopped, so the table holds about what is kept, however many
// notes a tenant sends.
type promptSweeper struct {
	mu   sync.Mutex
	last map[string]time.Time
	at   map[string]string
}

// claimPrompt reports whether a user is to be told in a conversation: true
// once, for the first caller in any process, until linkPromptKeep passes. A
// store that cannot be written tells nobody.
func (p *Platform) claimPrompt(tenant, key string) bool {
	if p.linkPrompts == nil {
		return false
	}
	p.sweepPrompts(tenant)
	err := state.Retry(func() error {
		b := p.linkPrompts.Batch()
		held, err := p.linkPrompts.Lookup(tenant, key)
		switch {
		case errors.Is(err, state.ErrNotFound):
			b.Create(tenant, key, linkPrompt{At: p.now()})
		case err != nil:
			return err
		case p.now().Sub(held.Value.At) < linkPromptKeep:
			return errTold
		default:
			b.PutAt(tenant, key, linkPrompt{At: p.now()}, held.Version)
		}
		return b.Commit()
	})
	if err != nil && !errors.Is(err, errTold) && !errors.Is(err, state.ErrConflict) {
		p.log.Warn("platform: a link note could not be recorded, so it is not sent", "tenant", tenant, "error", err)
	}
	return err == nil
}

// errTold reports a note already sent in the conversation.
var errTold = errors.New("told already")

// sweepPrompts deletes one page of a tenant's notes past linkPromptKeep, at
// most once in linkPromptSweepEvery, starting where the last sweep stopped
// and starting over at the end.
func (p *Platform) sweepPrompts(tenant string) {
	sw := &p.promptSweep
	sw.mu.Lock()
	if sw.last == nil {
		sw.last, sw.at = map[string]time.Time{}, map[string]string{}
	}
	if p.now().Sub(sw.last[tenant]) < linkPromptSweepEvery {
		sw.mu.Unlock()
		return
	}
	sw.last[tenant] = p.now()
	after := sw.at[tenant]
	sw.mu.Unlock()
	page, next, err := p.linkPrompts.List(tenant, state.Query{After: after, Limit: state.MaxList})
	if err != nil {
		p.log.Warn("platform: link notes could not be swept", "tenant", tenant, "error", err)
		return
	}
	b := p.linkPrompts.Batch()
	for _, it := range page {
		if p.now().Sub(it.Value.At) >= linkPromptKeep {
			b.DeleteAt(tenant, it.Key, it.Version)
		}
	}
	if b.Len() > 0 {
		if err := b.Commit(); err != nil && !errors.Is(err, state.ErrConflict) {
			p.log.Warn("platform: link notes could not be swept", "tenant", tenant, "error", err)
		}
	}
	if len(page) < state.MaxList {
		next = ""
	}
	sw.mu.Lock()
	sw.at[tenant] = next
	sw.mu.Unlock()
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
	if p.cfg.RequirePrimaryPerson || !enabled || !p.ConnectionAuth.Available(SlackAccount) || current.Identity.Team == "" || team != current.Identity.Team || user == "" || channel == "" {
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
// with the console's address, for a sender of the client's own team while
// Slack account linking is configured; else "" for the connector's own. A
// Slack Connect user from another team cannot link here, and is not sent
// the console's address.
func (p *Platform) slackNotConnected(c clients.Client, team string) string {
	current, enabled := p.currentInstallation(c)
	if p.cfg.RequirePrimaryPerson || !enabled || !p.ConnectionAuth.Available(SlackAccount) || current.Identity.Team == "" || team != current.Identity.Team {
		return ""
	}
	return p.slackLinkNote(current.Tenant)
}

// AccountLinking reports whether people may link their own account on a
// client's surface now: the surface's OAuth client is configured.
func (p *Platform) AccountLinking(c clients.Client) bool {
	switch c.Surface {
	case clients.GitHub:
		return p.ConnectionAuth.Available(GitHubAccount)
	case clients.Slack:
		return p.ConnectionAuth.Available(SlackAccount)
	}
	return false
}

// commenter posts a comment on an issue or pull request.
type commenter interface {
	CreateComment(ctx context.Context, ref ghtransport.Ref, body string) (int64, error)
}

// promptGitHubLink tells a GitHub user who asked on an issue or pull
// request, and linked no account in the workspace, how to link one, once in
// that conversation. It posts beside the delivery, which never waits on it.
func (s *surface) promptGitHubLink(st *seat, c clients.Client, login string, id int64, repo string, number int) {
	if s.p.cfg.RequirePrimaryPerson || st.commenter == nil || id <= 0 || login == "" || number <= 0 || !c.AllowsOutcomes() || !s.p.ConnectionAuth.Available(GitHubAccount) || s.p.githubLinked(c.Tenant, id) {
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

// WaitLinkNotes waits for the link notes and the ready reports being posted
// on GitHub. Tests use it.
func (p *Platform) WaitLinkNotes() {
	p.notes.Wait()
	p.ready.wait()
}
