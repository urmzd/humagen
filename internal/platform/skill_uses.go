package platform

import (
	"errors"
	"slices"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// Skill uses (RFC 0020). A run admitted with a library skill pinned, which
// is how a person's /name and an agent's default skills reach a run
// (pinSkills), adds to that skill's use record (library.Store.Used) once it
// is admitted, and one that loads a skill (loadSkill) adds to it then. A
// skill the session carries into a later turn (session_skills.go) was
// counted when it was named or loaded, and is not counted again. A run a
// tree already counted counts once: a use is kept by the tree's root run, so
// two agents of one tree that load a skill are one use. A failed write is
// logged and never fails the run.
//
// Only shared work is counted. A run is private, and not counted, when it
// is a skill's or an agent's test, an eval, one of the platform's own runs,
// a run in a private conversation or a restricted channel, or one that
// carries a person's own notes, skills or credential.

// recordSkillUses counts an admitted run in the use record of each
// workspace and project library skill it was admitted with.
func (p *Platform) recordSkillUses(tag event.Envelope, edge call.Edge, project, runID string) {
	pinned, err := pinnedSkillsOf(wire.Meta(tag))
	if err != nil {
		return
	}
	pinned = slices.DeleteFunc(pinned, func(s pinnedSkill) bool { return s.Carried })
	p.countSkillUses(tag, edge, project, runID, pinned, false)
}

// countLoadedSkill counts a skill a run loaded itself. A run that has read
// with a person's own account since it was admitted is private by now.
func (p *Platform) countLoadedSkill(run runs.Run, skill pinnedSkill) {
	edge, err := call.EdgeOf(run.Tag())
	if err != nil {
		return
	}
	_, private := p.privateTree(run.Tenant, run.ID)
	p.countSkillUses(run.Tag(), edge, p.RunPlace(run.Tenant, run).Project, run.ID, []pinnedSkill{skill}, private)
}

// countSkillUses adds a run of tag to the use record of each shared library
// skill among used. private keeps it out of what the record tells of.
func (p *Platform) countSkillUses(tag event.Envelope, edge call.Edge, project, runID string, used []pinnedSkill, private bool) {
	var ids []string
	for _, s := range used {
		// A legacy project skill (no version), a repository's command and a
		// person's own skill are not library skills anyone shares.
		if s.Version < 1 || s.Private || s.Repository != nil {
			continue
		}
		scope := library.Scope{Kind: "workspace"}
		if s.From != "" {
			scope = library.Scope{Kind: "project", Project: s.From}
		}
		ids = append(ids, library.ID(scope, s.Name))
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	root, person, thread := runID, personOf(wire.ActorOf(tag)), wire.Meta(tag)[runs.MetaThread]
	if edge.Parent != "" {
		root = runtime.RunID(tag.Tenant, edge.Root)
		if r, err := p.Runs.Get(tag.Tenant, root); err == nil {
			person, thread = personOf(r.Actor), r.Thread
		} else {
			// What the tree is for cannot be read: it is not counted.
			return
		}
	}
	use := library.Use{Run: root, Project: project, Person: person, At: p.now(), Private: private || p.privateUse(tag, edge, thread)}
	for _, id := range slices.Compact(ids) {
		if err := p.SkillLibrary.Used(tag.Tenant, id, use); err != nil {
			p.log.Warn("platform: a skill's use could not be counted", "tenant", tag.Tenant, "skill", id, "run", runID, "error", err)
		}
	}
}

// privateUse reports whether an admitted run's use of a skill is kept out
// of its use record. What cannot be read counts as private.
func (p *Platform) privateUse(tag event.Envelope, edge call.Edge, thread string) bool {
	switch wire.Origin(tag) {
	case runs.OriginSystem, runs.OriginEval:
		return true
	}
	meta := wire.Meta(tag)
	if meta[metaSkillTest] != "" || meta[MetaPersonalMemoryContext] == "true" || meta[MetaPrivateLibraryContext] == "true" {
		return true
	}
	if setup, ok, err := p.setups.get(tag.Tenant, tag.Agent); err != nil || ok && setup.TestTag != "" && setup.TestTag == tag.ID {
		return true
	}
	if p.admittedPrivate(tag, edge) {
		return true
	}
	if thread != "" {
		th, err := p.Threads.Get(tag.Tenant, thread)
		switch {
		case errors.Is(err, threads.ErrNotFound):
		case err != nil:
			return true
		case p.confined(tag.Tenant, th):
			return true
		}
	}
	return false
}

// SkillProjectUse is one project's uses of a skill, named for a reader who
// may read the project.
type SkillProjectUse struct {
	Project string `json:"project"`
	Title   string `json:"title"`
	Runs    int    `json:"runs"`
}

// SkillUses is a skill's uses in the last 13 weeks, as one reader is shown
// them: every count, and the names of the projects they may read.
type SkillUses struct {
	// Runs is how many runs used it.
	Runs int `json:"runs"`
	// People is how many people those runs acted for; MorePeople says it
	// is at least that many (the record keeps 200).
	People     int  `json:"people"`
	MorePeople bool `json:"more_people"`
	// Projects is how many projects used it; MoreProjects says more than
	// the record names did (it names 20).
	Projects     int  `json:"projects"`
	MoreProjects bool `json:"more_projects"`
	// Named are the projects the reader may read, the most uses first.
	Named []SkillProjectUse `json:"named"`
	// LastUsedAt is the last use.
	LastUsedAt time.Time `json:"last_used_at,omitzero"`
}

// skillUsesFor is a skill's uses as who is shown them.
func (p *Platform) skillUsesFor(who auth.Principal, u library.Usage) SkillUses {
	out := SkillUses{Runs: u.Runs, People: u.People, MorePeople: u.MorePeople, Projects: len(u.Projects), MoreProjects: u.MoreProjects, Named: []SkillProjectUse{}, LastUsedAt: u.Last}
	// Names are read in the reader's own right, never with projects:govern.
	seer, tree, workspace := p.Seer(who).Ordinary(), p.Projects.Tree(who.Tenant), p.Settings(who.Tenant).WorkspaceName
	for _, pu := range u.Projects {
		pr, ok := tree.Get(pu.Project)
		if !ok || !seer.Project(pu.Project) {
			continue
		}
		out.Named = append(out.Named, SkillProjectUse{Project: display(pr), Title: titleOf(pr, workspace), Runs: pu.Runs})
	}
	return out
}

// SkillUsage is a skill's uses as who is shown them. A skill they may not
// read is not found.
func (p *Platform) SkillUsage(who auth.Principal, id string) (SkillUses, error) {
	r, err := p.LibrarySkill(who, id)
	if err != nil {
		return SkillUses{}, err
	}
	u, err := p.SkillLibrary.Usage(who.Tenant, r.ID, p.now())
	if err != nil {
		return SkillUses{}, err
	}
	return p.skillUsesFor(who, u), nil
}
