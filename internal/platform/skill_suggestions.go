package platform

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/join"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// Skill suggestions. A message that names no skill may still fit one. A
// person who turned suggestions on (prefs.Personal.SuggestSkills, off by
// default) is offered the published skills that match what they are typing,
// at most MaxSkillSuggestions, found as join.Search finds agents: BM25 over
// each skill's name, description and instructions. A suggestion is only
// offered: the console writes the skill into the message when the person
// picks it, and nothing is pinned on a run unless the message names it.
// The project chain's skills come first; the person's own are offered too,
// only where they alone read the conversation, and never in place of a
// chain skill of the same name.
//
// An agent whose turn has load_skill answering such a person's message that
// names no skill is told the same shortlist, drawn from what its pinned
// revision may load where it runs (loadablePinned), as hints ahead of the
// message, at the executor seam (withSkillHints). It loads one only by
// calling load_skill, which checks the load as it checks any other.

// MaxSkillSuggestions bounds the skills suggested for one message.
const MaxSkillSuggestions = join.Shortlist

// MaxSuggestText bounds the draft skills are suggested for, in characters.
const MaxSuggestText = 4000

// SkillSuggestionsInput is a draft to suggest skills for: where it is
// posted, and its text. Thread is "" for a new conversation, which
// Visibility says how it starts: "private" or "shared".
type SkillSuggestionsInput struct {
	Project    string `json:"project,omitempty"`
	Thread     string `json:"thread,omitempty"`
	Visibility string `json:"visibility,omitempty"`
	Text       string `json:"text"`
}

// SkillSuggestions is what a person is offered for a draft: whether they
// turned suggestions on, and the skills that may fit it, best first.
type SkillSuggestions struct {
	Enabled bool                `json:"enabled"`
	Skills  []projects.SkillRef `json:"skills"`
}

// SuggestSkills is the skills who may name in a message posted where in
// says that match its text, when who turned suggestions on: none when the
// text already names a skill, and none for anyone but a person. A thread
// who may not read is not found.
func (p *Platform) SuggestSkills(who auth.Principal, in SkillSuggestionsInput) (SkillSuggestions, error) {
	out := SkillSuggestions{Skills: []projects.SkillRef{}}
	if utf8.RuneCountInString(in.Text) > MaxSuggestText {
		return out, fmt.Errorf("%w: a draft is searched for skills up to %d characters", threads.ErrInvalid, MaxSuggestText)
	}
	person := humanSubject(who)
	// Her own skills only where she alone reads: a new conversation that
	// starts private, or her own private one as her plugins and live
	// sources require (ownPrivateThread).
	alone := in.Visibility == string(threads.Private)
	if in.Thread != "" {
		if !p.SeesThread(who, in.Thread) {
			return out, threads.ErrNotFound
		}
		alone = person != "" && p.ownPrivateThread(who.Tenant, in.Thread, person) == nil
	}
	if person == "" || !p.suggestsSkills(who.Tenant, person) {
		return out, nil
	}
	out.Enabled = true
	cs := p.chainSkills(who.Tenant, in.Project)
	if alone {
		cs = append(cs, p.ownSkills(who.Tenant, person, cs, projects.MaxChainSkills)...)
	}
	for _, m := range p.skillMatches(who.Tenant, in.Project, person, in.Text, cs) {
		out.Skills = append(out.Skills, skillRef(m.pinnedSkill))
	}
	return out, nil
}

// suggestsSkills reports whether person turned skill suggestions on.
func (p *Platform) suggestsSkills(tenant, person string) bool {
	pref, err := p.Prefs.Get(tenant, person)
	return err == nil && pref.Personal.SuggestSkills
}

// skillMatch is a skill search found for a message, and the words of the
// message that matched it.
type skillMatch struct {
	pinnedSkill
	terms []string
}

// skillMatches is the skills among cs that match text, best first, at most
// MaxSkillSuggestions, each a strong match (join.Match.Strong): a word of
// its name or description, or two words. A text that names a skill
// already, or does not read, matches none.
func (p *Platform) skillMatches(tenant, project, person, text string, cs []pinnedSkill) []skillMatch {
	text = strings.TrimSpace(text)
	if text == "" || len(cs) == 0 {
		return nil
	}
	named, err := threads.ParseSkills(text, tagLookup{p: p, tenant: tenant, tree: p.Projects.Tree(tenant), project: project, person: person, console: true})
	if err != nil || slices.ContainsFunc(named, func(m threads.Mention) bool { return m.Kind == threads.Skill }) {
		return nil
	}
	candidates := make([]join.Candidate, len(cs))
	for i, s := range cs {
		candidates[i] = join.Candidate{Name: s.Name, Description: s.Description, Prompt: s.Instructions}
	}
	var out []skillMatch
	for _, m := range join.Search(candidates, text, MaxSkillSuggestions) {
		if i := slices.IndexFunc(cs, func(s pinnedSkill) bool { return s.Name == m.Name }); m.Strong && i >= 0 {
			out = append(out, skillMatch{pinnedSkill: cs[i], terms: m.Terms})
		}
	}
	return out
}

// withSkillHints puts ahead of a run's text the skills that may fit the
// message it answers, for a run a person who turned suggestions on asked,
// whose message names no skill, and whose turn is still offered load_skill
// once its limits are applied: the shortlist among what it may load where it
// runs (loadablePinned), less what the session already goes on with. Nothing
// is pinned or loaded by it.
func (p *Platform) withSkillHints(req runtime.Request) runtime.Request {
	if req.Meta[runs.MetaMessage] == "" || !slices.Contains(req.Definition.Spec.Tools, ToolLoadSkill) {
		return req
	}
	pinned, err := pinnedSkillsOf(req.Meta)
	if err != nil || slices.ContainsFunc(pinned, func(s pinnedSkill) bool { return !s.Carried }) {
		return req
	}
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil || run.Parent != "" {
		return req
	}
	person := personOf(run.Actor)
	if person == "" || !p.suggestsSkills(req.Tenant, person) {
		return req
	}
	project, _ := p.operationPlace(req)
	// Drawn from what the turn may load once its models are named as they
	// will run (withNativeTools): a native turn loads no person's own skill.
	loadable := slices.DeleteFunc(p.loadablePinned(p.withNativeTools(req)), func(s pinnedSkill) bool {
		return slices.ContainsFunc(pinned, func(have pinnedSkill) bool { return have.Name == s.Name })
	})
	found := p.skillMatches(req.Tenant, project, person, req.Meta[runs.MetaAsk], loadable)
	if len(found) == 0 {
		return req
	}
	req.Text = skillHints(found) + "\n\n" + req.Text
	return req
}

// skillHints is the skills block an agent is given with a message.
func skillHints(found []skillMatch) string {
	var b strings.Builder
	b.WriteString("<skills>\nSkills that may fit this message, best first. Load one with " + ToolLoadSkill + " only when it helps; none is loaded unless you call it:\n")
	for _, s := range found {
		line := "- " + s.Name
		if d := strings.Join(strings.Fields(s.Description), " "); d != "" {
			line += ": " + clip(d, maxSkillLine)
		}
		fmt.Fprintf(&b, "%s (matched %s)\n", line, strings.Join(s.terms, ", "))
	}
	b.WriteString("</skills>")
	return b.String()
}
