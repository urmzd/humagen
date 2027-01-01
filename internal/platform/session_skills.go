package platform

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
)

// The skills a session goes on with.
//
// A session's history is what was said in it: neither the instructions a
// turn was told to use nor a tool's result is replayed. So a skill a person
// named, or an agent loaded (load_skill.go), would be followed for one turn
// and then be gone, whatever steps were left. A session therefore keeps
// which skills each of its agents was given, and every later turn of that
// agent there is admitted with them again (carrySkills): after a restart, on
// another process, and after its older messages were summarized.
//
// Only names are kept. Each turn resolves them as a new /name would be, in
// the place the session is in then: the latest published revision, by the
// project chain of the session's project, within what the agent's spec may
// load now. A skill that no longer resolves is left out of that turn. A
// person's own skill comes back only for that person, and only while they
// alone read the session. One the agent loaded comes back only while a load
// is allowed at all (mayLoadSkills); one a person named never needed a load.
//
// Carried skills are pinned like named ones, marked Carried, so the model is
// told which the person asked for now and which it already had.

const (
	// maxSessionSkills is how many skills a session keeps for one agent.
	// The newest stay: each costs every later turn its instructions.
	maxSessionSkills = 4
	// maxCarriedSkillText is the most characters of instructions a turn is
	// sent for skills it carries, the newest first.
	maxCarriedSkillText = 64_000
)

// sessionSkill is one skill a session keeps for one of its agents.
type sessionSkill struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`
	// Person is whose own skill it is, "" for a shared one.
	Person string `json:"person,omitempty"`
	// Named reports that a person asked for it by name, which no agent's
	// list limits, as a named skill never was.
	Named bool      `json:"named,omitempty"`
	At    time.Time `json:"at"`
}

// sessionSkills is what a session keeps, the newest last.
type sessionSkills struct {
	Skills []sessionSkill `json:"skills"`
}

// skillSession is the session a run's skills are kept with: the one it
// answers in, or for a called run, the specialist session it goes on in. A
// called run with none keeps none.
func skillSession(run runs.Run) string {
	if run.Parent == "" {
		return run.Thread
	}
	return wire.Meta(run.Tag())[wire.MetaSession]
}

// pinnedSkillsOf is the skills a run's meta says it was admitted with. One
// that does not read is an error: only the platform writes them.
func pinnedSkillsOf(meta map[string]string) ([]pinnedSkill, error) {
	raw := meta[runs.MetaSkills]
	if raw == "" {
		return nil, nil
	}
	var out []pinnedSkill
	if len(raw) > maxPinnedSkillsSize || json.Unmarshal([]byte(raw), &out) != nil || len(out) > maxPinnedSkills {
		return nil, errPinnedSkills
	}
	return out, nil
}

var errPinnedSkills = errors.New("platform: the skills this run was pinned with do not read")

// keepSkills adds skills to what a session keeps for agent, each once and
// the newest last. A session whose record cannot be written goes on without
// it, and the log says so: the turn itself has the skill.
func (p *Platform) keepSkills(tenant, session, agent string, skills []sessionSkill) {
	if session == "" || len(skills) == 0 {
		return
	}
	agent = wire.NormalizeName(agent)
	_, err := p.sessionSkills.Update(tenant, session, func(rec sessionSkills, _ bool) (sessionSkills, error) {
		kept := slices.Clone(rec.Skills)
		for _, s := range skills {
			s.Agent, s.At = agent, p.now()
			same := func(k sessionSkill) bool { return k.Agent == s.Agent && k.Name == s.Name && k.Person == s.Person }
			// Asked for once by name, it was asked for.
			s.Named = s.Named || slices.ContainsFunc(kept, func(k sessionSkill) bool { return same(k) && k.Named })
			kept = append(slices.DeleteFunc(kept, same), s)
		}
		mine := 0
		for i := len(kept) - 1; i >= 0; i-- {
			if kept[i].Agent != agent {
				continue
			}
			if mine++; mine > maxSessionSkills {
				kept = slices.Delete(kept, i, i+1)
			}
		}
		rec.Skills = kept
		return rec, nil
	})
	if err != nil {
		p.log.Warn("platform: a session's skills could not be kept; its later turns go on without them", "tenant", tenant, "session", session, "agent", agent, "error", err)
	}
}

// runSkills is the skills one unfinished run loaded itself. A called run may
// have no session to keep them, and a run goes on after an approval in a new
// attempt, on any process, so they are kept for the run in the shared store
// until it ends (forgetAnswerNotes).
type runSkills struct {
	Skills []sessionSkill `json:"skills"`
}

// sessionSkillOf is how a run's use of skill is kept.
func sessionSkillOf(run runs.Run, skill pinnedSkill) sessionSkill {
	s := sessionSkill{Name: skill.Name}
	if skill.Private {
		s.Person = personOf(run.Actor)
	}
	return s
}

// keepLoadedSkill keeps a skill a run loaded itself, for the run and for its
// session.
func (p *Platform) keepLoadedSkill(run runs.Run, skill pinnedSkill) {
	s := sessionSkillOf(run, skill)
	if _, err := p.runSkills.Update(run.Tenant, run.ID, func(rec runSkills, _ bool) (runSkills, error) {
		if !holdsSkill(rec.Skills, s) {
			kept := s
			kept.Agent, kept.At = wire.NormalizeName(run.Agent), p.now()
			rec.Skills = append(slices.Clone(rec.Skills), kept)
		}
		return rec, nil
	}); err != nil {
		p.log.Warn("platform: a skill a run loaded could not be kept; where loads wait for a person, its files may not be read", "tenant", run.Tenant, "run", run.ID, "skill", skill.Name, "error", err)
	}
	p.keepSkills(run.Tenant, skillSession(run), run.Agent, []sessionSkill{s})
}

// keepNamedSkills keeps the skills a person's message named, once the run it
// started was accepted. A skill's own test keeps none: it tries one draft.
func (p *Platform) keepNamedSkills(run runs.Run, named []pinnedSkill) {
	if run.Parent != "" || wire.Meta(run.Tag())[metaSkillTest] != "" {
		return
	}
	var out []sessionSkill
	for _, skill := range named {
		s := sessionSkillOf(run, skill)
		s.Named = true
		out = append(out, s)
	}
	p.keepSkills(run.Tenant, skillSession(run), run.Agent, out)
}

// keptSkills is what a session keeps for agent, the newest last.
func (p *Platform) keptSkills(tenant, session, agent string) []sessionSkill {
	if session == "" {
		return nil
	}
	rec, err := p.sessionSkills.Lookup(tenant, session)
	if err != nil {
		if !errors.Is(err, state.ErrNotFound) {
			p.log.Warn("platform: a session's skills could not be read; this turn goes on without them", "tenant", tenant, "session", session, "error", err)
		}
		return nil
	}
	agent = wire.NormalizeName(agent)
	return slices.DeleteFunc(slices.Clone(rec.Value.Skills), func(s sessionSkill) bool { return s.Agent != agent })
}

// holdsSkill reports whether kept has the skill want is: the same name, and
// the same person's or shared alike.
func holdsSkill(kept []sessionSkill, want sessionSkill) bool {
	return slices.ContainsFunc(kept, func(s sessionSkill) bool { return s.Name == want.Name && s.Person == want.Person })
}

// hasLoadedSkill reports whether a turn's run loaded skill itself, or its
// session keeps it for the run's agent. What cannot be read is not loaded.
func (p *Platform) hasLoadedSkill(req runtime.Request, skill pinnedSkill) bool {
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil {
		return false
	}
	want := sessionSkillOf(run, skill)
	rec, err := p.runSkills.Lookup(req.Tenant, req.RunID)
	if err == nil && holdsSkill(rec.Value.Skills, want) {
		return true
	}
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		p.log.Warn("platform: the skills a run loaded could not be read", "tenant", req.Tenant, "run", req.RunID, "error", err)
	}
	return holdsSkill(p.keptSkills(req.Tenant, skillSession(run), run.Agent), want)
}

// mayLoadSkills reports whether a run being admitted may load skills at all,
// as its turn will be held: its tool ceiling and its tool restriction leave
// load_skill in, and the action policy does not forbid reads. A policy that
// asks still allows them: what the session keeps was already loaded.
func (p *Platform) mayLoadSkills(tag event.Envelope, edge call.Edge, project string) (bool, error) {
	meta := wire.Meta(tag)
	req := runtime.Request{Tenant: tag.Tenant, RunID: runtime.RunID(tag.Tenant, tag.ID), Meta: meta}
	c, err := requestContext(req)
	if err != nil {
		return false, err
	}
	if tools := c.Settings.Ceilings.Tools; tools != nil && !slices.Contains(legacy.WithoutUseSkill(tools), ToolLoadSkill) {
		return false, nil
	}
	allowed, restricted, err := p.operationTools(req)
	if err != nil {
		return false, err
	}
	if restricted && !slices.Contains(allowed, ToolLoadSkill) {
		return false, nil
	}
	place := p.CurrentPlace(tag.Tenant, p.placeAdmitted(tag, edge, req.RunID, project))
	return p.actionDecision(tag.Tenant, place.Project, tag.Agent, p.operationTagPerson(tag, edge), operations.ReadContext) != operations.Never, nil
}

// carrySkills pins on a run being admitted the skills its session keeps for
// its agent, after those it was told to use now. It is the last thing that
// pins a skill, once the run is filed in its session. A run that is one
// thing on its own, a skill's test, an eval, one of the platform's jobs or
// an automatic review, carries none.
func (p *Platform) carrySkills(ctx context.Context, tag *event.Envelope, edge call.Edge, project string) error {
	meta := wire.Meta(*tag)
	switch wire.Origin(*tag) {
	case runs.OriginSystem, runs.OriginEval:
		return nil
	}
	if meta[metaSkillTest] != "" || meta[metaGitHubAdmitted] == admittedAutoReview {
		return nil
	}
	session := meta[runs.MetaThread]
	if !edge.IsRoot() {
		session = ""
		if child, ok := ctx.Value(sessionCallKey{}).(admittedSessionCall); ok {
			session = child.call.Session.ID
		}
	}
	kept := p.keptSkills(tag.Tenant, session, tag.Agent)
	if len(kept) == 0 {
		return nil
	}
	rev, err := p.Catalog().Get(ctx, tag.Tenant, tag.Agent, 0)
	if err != nil {
		return err
	}
	pinned, err := pinnedSkillsOf(meta)
	if err != nil {
		return err
	}
	person := ""
	if edge.IsRoot() {
		person = personOf(wire.ActorOf(*tag))
	}
	mayLoad, err := p.mayLoadSkills(*tag, edge, project)
	if err != nil {
		return err
	}
	var carried []pinnedSkill
	room := maxCarriedSkillText
	for _, s := range slices.Backward(kept) {
		if len(pinned)+len(carried) >= maxPinnedSkills {
			break
		}
		if slices.ContainsFunc(pinned, func(have pinnedSkill) bool { return have.Name == s.Name }) || !s.Named && (!mayLoad || !rev.Spec.Loads(s.Name)) {
			continue
		}
		skill, ok := p.carriedSkill(*tag, project, person, session, s)
		if !ok || len([]rune(skill.Instructions)) > room {
			continue
		}
		room -= len([]rune(skill.Instructions))
		skill.Carried = true
		carried = append(carried, skill)
	}
	if len(carried) == 0 {
		return nil
	}
	slices.Reverse(carried)
	wire.EditMeta(tag, func(m map[string]string) { pinSkills(m, append(pinned, carried...)) })
	return nil
}

// carriedSkill resolves a skill a session keeps as it is now, for a run of
// person ("" for one that acts for nobody).
func (p *Platform) carriedSkill(tag event.Envelope, project, person, session string, s sessionSkill) (pinnedSkill, bool) {
	if strings.HasPrefix(s.Name, wire.RepositorySkillPrefix) {
		return carriedRepositorySkill(tag, s)
	}
	if s.Person == "" {
		return p.librarySkill(tag.Tenant, project, "", s.Name)
	}
	if s.Person != person || p.aloneIn(tag.Tenant, session, person) != nil {
		return pinnedSkill{}, false
	}
	skill, err := p.ownSkill(tag.Tenant, person, s.Name, ErrNotAvailable)
	return skill, err == nil
}

// forgetSkills removes what a session keeps, when the session goes.
func (p *Platform) forgetSkills(tenant, session string) error {
	if err := p.sessionSkills.Delete(tenant, session); err != nil && !errors.Is(err, state.ErrNotFound) {
		return err
	}
	return nil
}

// copySkills starts a side thread with the skills its session keeps, since
// it goes on from what was said there.
func (p *Platform) copySkills(tenant, from, to string) error {
	held, err := p.sessionSkills.Lookup(tenant, from)
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return p.sessionSkills.Put(tenant, to, held.Value)
}
