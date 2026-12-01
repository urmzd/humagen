package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/threads"
)

// WhoAnswers is who answers a conversation's messages that tag no agent, as
// its readers are shown it: the mode (threads.WhoAnswersOf), whether a person
// chose it, and whether a router asks the agents when they decide. Without
// one, search picks for them.
type WhoAnswers struct {
	Mode   string `json:"mode"`
	Chosen bool   `json:"chosen"`
	Router bool   `json:"router"`
}

// WhoAnswersIn is who answers th's untagged messages.
func (p *Platform) WhoAnswersIn(tenant string, th threads.Thread) WhoAnswers {
	mode, chosen := threads.WhoAnswersOf(th)
	return WhoAnswers{Mode: mode, Chosen: chosen, Router: p.asker(tenant) != nil}
}

// whoAnswersFor is who answers a message that tags no agent, posted in th
// through via (a client's id, or "" for the console), for threads.Decide. A
// thread that is no session, with nothing chosen, keeps its own rules (""). On
// a surface a message reaches the platform by mentioning the app, which names
// the conversation's agent, so only where nobody is named does only-when-named
// leave it unanswered: a reply heard in a listened thread (heard).
func whoAnswersFor(th threads.Thread, via string, heard bool) string {
	if th.Session == nil && th.WhoAnswers == "" {
		return ""
	}
	mode, _ := threads.WhoAnswersOf(th)
	if mode == threads.AnswersNamed && via != "" && th.Surface != nil && !heard {
		return threads.AnswersAgent
	}
	return mode
}

// SetWhoAnswers sets who answers a conversation's messages that tag no
// agent: threads.AnswersAgent, AnswersDecide or AnswersNamed, or "" for the
// default the conversation derives. Whoever may post in it may change it, as
// whoever may post selects a thread's agents.
func (p *Platform) SetWhoAnswers(who auth.Principal, id, mode string) (threads.Thread, error) {
	th, err := p.ThreadRecord(who.Tenant, id)
	if err != nil {
		return threads.Thread{}, err
	}
	if mode != "" && !slices.Contains(threads.WhoAnswersModes, mode) {
		return threads.Thread{}, fmt.Errorf("%w: who answers is %s", threads.ErrInvalid, strings.Join(threads.WhoAnswersModes, ", "))
	}
	if err := p.changesThread(who, th); err != nil {
		return threads.Thread{}, err
	}
	if err := p.MayPost(who, Place{Project: th.Project, Thread: th.ID}); err != nil {
		return threads.Thread{}, err
	}
	if _, err := p.Threads.Get(who.Tenant, id); errors.Is(err, threads.ErrNotFound) {
		// A conversation from before threads has no record to keep it in.
		if _, err := p.Threads.Create(who.Tenant, th, p.now()); err != nil && !errors.Is(err, threads.ErrExists) {
			return threads.Thread{}, err
		}
	}
	before, _ := threads.WhoAnswersOf(th)
	after := mode
	if after == "" {
		cleared := th
		cleared.WhoAnswers = ""
		after, _ = threads.WhoAnswersOf(cleared)
	}
	attempt, err := p.BeginAudit(who, audit.Change{
		Action: "conversation.who_answers", Resource: "conversation", ID: id, Project: th.Project, Thread: id,
		Before: map[string]string{"mode": before}, After: map[string]string{"mode": after, "chosen": fmt.Sprint(mode != "")},
	})
	if err != nil {
		return threads.Thread{}, err
	}
	got, err := p.Threads.SetWhoAnswers(who.Tenant, id, mode, p.now())
	if ferr := attempt.Finish(err); ferr != nil {
		p.LogAuditCompletionFailure(ferr)
	}
	return got, err
}

// HandOff hands a session to another agent from now on: its untagged
// messages go to that agent, which is sent the conversation as an agent
// joining it is, and the conversation records the handoff where everyone
// reading it sees it. The turns already taken keep the agent that took them.
// It takes what changing the session's default takes (mayChangeThread), and
// the agent must be one the caller reads, available where the session is
// filed, readable by everyone who reads the session, and one the session's
// surface may route to.
func (p *Platform) HandOff(ctx context.Context, who auth.Principal, id, agent string) (SessionView, error) {
	th, err := p.SessionRecord(ctx, who, id)
	if err != nil {
		return SessionView{}, err
	}
	agent = strings.TrimPrefix(strings.TrimSpace(agent), "@")
	from := th.Answering()
	switch {
	case agent == "" || agent == threads.OpenName || agent == threads.AutoName:
		return SessionView{}, fmt.Errorf("%w: a session is handed to one agent, by its name", threads.ErrInvalid)
	case agent == from:
		return SessionView{}, fmt.Errorf("%w: @%s already answers this session", threads.ErrInvalid, agent)
	case th.ReadOnly:
		return SessionView{}, fmt.Errorf("%w: this conversation is a read-only archive", ErrForbidden)
	}
	if err := p.mayChangeThread(who, th); err != nil {
		return SessionView{}, err
	}
	by, name, via, _, err := p.author(who, nil)
	if err != nil {
		return SessionView{}, err
	}
	if err := p.checkDefault(ctx, who.Tenant, th.Project, agent, p.Seer(who).Agent); err != nil {
		return SessionView{}, err
	}
	if why := p.mentionRefusal(who.Tenant, p.Projects.Tree(who.Tenant), th.Project, agent); why != "" {
		return SessionView{}, fmt.Errorf("%w: @%s %s", threads.ErrInvalid, agent, why)
	}
	if err := p.mayRoute(who.Tenant, th, "", agent); err != nil {
		return SessionView{}, err
	}
	attempt, err := p.BeginAudit(who, audit.Change{
		Action: "session.handoff", Resource: "session", ID: id, Project: th.Project, Thread: id,
		Before: map[string]string{"agent": from}, After: map[string]string{"agent": agent},
	})
	if err != nil {
		return SessionView{}, err
	}
	m := threads.Message{By: by, Name: name, Via: via, Text: threads.HandoffText(from, agent), Handoff: &threads.Handoff{From: from, To: agent}}
	_, _, err = p.Threads.HandOff(who.Tenant, id, th.Version, m, p.now())
	if ferr := attempt.Finish(err); ferr != nil {
		p.LogAuditCompletionFailure(ferr)
	}
	if err != nil {
		return SessionView{}, err
	}
	return p.ReadSession(ctx, who, id, "", "", false)
}

type decidingKey struct{}

// withDeciding has an open answer (Open) decided by the agents (decideAmong)
// rather than landed, falling back to the conversation's agent.
func withDeciding(ctx context.Context, fallback string) context.Context {
	return context.WithValue(ctx, decidingKey{}, fallback)
}

func decidingOf(ctx context.Context) (string, bool) {
	s, ok := ctx.Value(decidingKey{}).(string)
	return s, ok
}

// Why an agent answers where the agents decide.
const (
	pickedNoRouter = "No router asks the agents here, so search picked it: matched "
	pickedNoTaker  = "No agent took it, so the conversation's agent answered."
)

// decideAmong is who answers a message where the agents decide
// (threads.AnswersDecide): each agent the router asks that takes it, at most
// maxJoined, among the best matches search finds. Where no router asks them,
// the best match answers, and the pick says so. With no match, or none
// taking it, the conversation's agent (fallback) answers, so a message never
// waits on a person because no agent took it. keep is who may answer.
func (p *Platform) decideAmong(ctx context.Context, tenant, project, message string, keep func(string) bool, fallback string) ([]Answerer, error) {
	project = projects.NameOf(project)
	cs, err := p.candidates(ctx, tenant, p.Projects.Tree(tenant), project, keep)
	if err != nil {
		return nil, err
	}
	found := join.Search(cs, message, join.Shortlist)
	if asker := p.asker(tenant); asker != nil {
		if joined := join.Joined(join.Route(ctx, asker, join.Candidates(found), message)); len(joined) > 0 {
			out := make([]Answerer, 0, min(len(joined), maxJoined))
			for _, d := range joined[:min(len(joined), maxJoined)] {
				out = append(out, Answerer{Agent: d.Agent, Picked: joinedReason(d)})
			}
			return out, nil
		}
	} else if len(found) > 0 {
		return []Answerer{{Agent: found[0].Name, Picked: pickedNoRouter + strings.Join(found[0].Terms, ", ") + "."}}, nil
	}
	if fallback != "" && (keep == nil || keep(fallback)) {
		return []Answerer{{Agent: fallback, Picked: pickedNoTaker}}, nil
	}
	return nil, fmt.Errorf("%w: no agent took it in %s", ErrNoDefault, p.whereOf(tenant, p.Projects.Tree(tenant), project))
}
