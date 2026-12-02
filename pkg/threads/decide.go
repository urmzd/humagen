package threads

import (
	"fmt"
	"slices"
)

// MaxAll is how many of a thread's selected agents answer one untagged
// message side by side (ModeAll). A message's tags have no such cap: each
// agent it tags answers, however many it tags, and budgets and admission
// bound what they spend.
const MaxAll = 3

// Rule names which rule decided what a message starts.
type Rule string

// The rules, in the order they apply: the first that applies decides.
const (
	// RuleTagged: the message tags agents, and each answers.
	RuleTagged Rule = "tagged"
	// RulePeople: it tags only people or experts, so no agent answers.
	RulePeople Rule = "people"
	// RuleReply: it answers a question or replies to a mention.
	RuleReply Rule = "reply"
	// RulePostOnly: the person chose to post only.
	RulePostOnly Rule = "post_only"
	// RuleRouted: it tags no agent, and the thread's selected agents answer
	// it: the one that fits best, or each of them.
	RuleRouted Rule = "routed"
	// RuleUntagged: it was posted in the console and tags no agent, so
	// nothing runs. In the console an agent answers only when it is tagged.
	RuleUntagged Rule = "untagged"
	// RuleDefault: the default the thread inherits answers, if there is one.
	RuleDefault Rule = "default"
	// RuleFollowup: it was posted while agents worked in the thread, so its
	// follow-up decides (Message.Followup): what it calls for starts once
	// that work has ended, or, for a stop, never. The platform applies it
	// before Decide.
	RuleFollowup Rule = "followup"
	// RuleNamed: it tags no agent where only a named agent answers
	// (AnswersNamed), so none does.
	RuleNamed Rule = "named"
	// RuleOpen: it tags no agent where the agents decide (AnswersDecide):
	// each agent that takes it answers (OpenName), which the platform
	// resolves.
	RuleOpen Rule = "open"
)

// Where a default is set.
const (
	FromThread = "thread"
	FromClient = "client"
	// FromChannel is where a default was set before channels stopped
	// choosing agents; old answers may still say it.
	FromChannel = "channel"
)

// Default is the agent that answers an untagged message, or "auto", and
// where it is set: FromThread, FromClient, FromChannel, or "project:<name>"
// ("project:~" for the root). The zero Default is none.
type Default struct {
	Agent string `json:"agent"`
	From  string `json:"from"`
}

// Nearer returns the defaults set nearer a message than the workspace's,
// nearest first: the thread's, and the client's default agent (for a thread
// a client files outside a bound channel; "" otherwise). Each is returned,
// set or not, so the first that is set wins and the workspace default
// decides only when none is. A channel's default is no longer read: agents
// are independent of projects and their channels.
func Nearer(t Thread, clientDefault string) []Default {
	return []Default{{Agent: t.Default, From: FromThread}, {Agent: clientDefault, From: FromClient}}
}

// Input is what decides what a message starts.
type Input struct {
	// Mentions are the message's tags, as Parse found them, with Refused set
	// on each agent the platform found is not available where the message
	// is posted.
	Mentions []Mention
	// Reply is set when the message answers a question or replies to a
	// mention.
	Reply bool
	// PostOnly is set when the person chose to post only.
	PostOnly bool
	// Routed are the thread's selected agents and Mode how they answer an
	// untagged message (Thread.Agents, Thread.Mode).
	Routed []string
	Mode   string
	// TagsOnly is set for a message a person posted in the console, as
	// themselves and not through a client's surface: only the agents it
	// tags answer it, and no default ever does.
	TagsOnly bool
	// Default is what the thread inherits: the first set of Nearer, then
	// the project's chain.
	Default Default
	// Unavailable says why the default cannot answer, when it has stopped
	// being available where the thread is. The next default along is never
	// tried in its place.
	Unavailable string
	// WhoAnswers is who answers an untagged message where it is posted
	// (WhoAnswersOf, as the platform reads it for the message's surface): ""
	// and AnswersAgent leave the rules after it to decide.
	WhoAnswers string
}

// Decision is what a message starts.
type Decision struct {
	Rule Rule `json:"rule"`
	// Agents answer, in order. OpenName asks every agent, which the
	// platform resolves.
	Agents []string `json:"agents"`
	// Among is set when the thread's selected agents answer with ModeJoin:
	// Agents is then OpenName, asking these alone.
	Among []string `json:"among,omitempty"`
	// Default is set when the agent answering is the inherited default.
	Default bool `json:"default,omitempty"`
	// Reason says why no agent answers, when none does.
	Reason string `json:"reason,omitempty"`
	// Mentions are the input's.
	Mentions []Mention `json:"mentions"`
}

// Decide applies the rules in order, and the first that applies decides:
//
//  1. a message that tags agents is answered by each tagged agent
//     that can answer, however many it tags, and by no default, even when none
//     can;
//  2. one that tags only people, experts or a role starts no run, unless it
//     names a skill in a thread with selected agents;
//  3. so does one that answers a question or replies to a mention;
//  4. and one posted only;
//  5. one posted where only a named agent answers (AnswersNamed) starts no
//     run, and one where the agents decide (AnswersDecide) is answered by
//     each agent that takes it (OpenName);
//  6. one posted in the console (TagsOnly) in a thread with selected agents
//     is answered by them: the one that fits it best (Among, through
//     OpenName), or each of them (ModeAll);
//  7. one posted in the console (TagsOnly) starts no run, whatever the
//     default;
//  8. otherwise the inherited default answers. With none, or with one that
//     has stopped being available, no agent answers, and the reason says so.
//
// A refused tag still counts as a tag of its kind, so a tag that names
// nobody never sends the message to the default instead. A skill is no tag of
// anyone: a message that names one and tags no agent asks the agents (OpenName), which the
// platform adds to its tags before deciding (WithSkillAgent). Decide is a
// pure function of its input.
func Decide(in Input) Decision {
	ms := cloneMentions(in.Mentions)
	agents, tagged, people, skill := []string{}, false, false, false
	for _, m := range ms {
		switch m.Kind {
		case Agent:
			tagged = true
			if m.Refused != "" {
				continue
			}
			agents = append(agents, m.Name)
		case Person, SME, Role:
			people = true
		case Skill:
			skill = skill || m.Refused == ""
		}
	}
	// A thread's selected agents answer its untagged messages, in the
	// console and on a client's surface alike, ahead of any default. On a
	// surface the one agent a message tags becomes the thread's selection
	// (the platform's keepTagged), so a Slack thread started for one agent
	// stays that agent's (RFC 0012).
	routed := len(in.Routed) > 0
	d := Decision{Agents: []string{}, Mentions: ms}
	switch {
	case tagged:
		d.Rule, d.Agents = RuleTagged, agents
		if len(agents) == 0 {
			d.Reason = "No agent it tags can answer here."
		}
	case people && (!skill || !routed):
		d.Rule, d.Reason = RulePeople, "It tags only people, so no agent answers."
	case in.Reply:
		d.Rule, d.Reason = RuleReply, "A reply to a person starts no run."
	case in.PostOnly:
		d.Rule, d.Reason = RulePostOnly, "Posted only, so no agent answers."
	case in.WhoAnswers == AnswersNamed:
		d.Rule, d.Reason = RuleNamed, "Only a named agent answers here, so none does; tag one with @."
	case in.WhoAnswers == AnswersDecide:
		d.Rule, d.Agents = RuleOpen, []string{OpenName}
	case routed && (len(in.Routed) == 1 || in.Mode == ModeAll):
		d.Rule, d.Agents = RuleRouted, slices.Clone(in.Routed[:min(len(in.Routed), MaxAll)])
	case routed:
		d.Rule, d.Agents, d.Among = RuleRouted, []string{OpenName}, slices.Clone(in.Routed)
	case in.TagsOnly:
		d.Rule, d.Reason = RuleUntagged, "Nothing runs until you tag an agent."
	case in.Default.Agent == "":
		d.Rule, d.Reason = RuleDefault, "Nobody answers untagged messages here; tag an agent."
	case in.Unavailable != "":
		d.Rule, d.Reason = RuleDefault, fmt.Sprintf("@%s answers untagged messages here, but %s. Tag an agent.", in.Default.Agent, in.Unavailable)
	default:
		d.Rule, d.Agents, d.Default = RuleDefault, []string{in.Default.Agent}, true
	}
	return d
}
