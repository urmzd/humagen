package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdkskills "github.com/urmzd/humagen-sdk/agent/skills"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// Skills an agent loads itself.
//
// Every agent has one tool for it, load_skill(name), whenever a skill can be
// loaded where its run is (withLoadSkill). Its description lists the skills
// by name and what each is for, and nothing more of a skill reaches the
// model until it loads one: the instructions then come back as the call's
// result, in the run itself, and the agent follows them with the tools it
// has. So a skill named with /name and one an agent picks reach it alike,
// and both stay with the session (session_skills.go).
//
// The model only names the skill. The host checks the name against the run's
// pinned spec (wire.AgentSpec.Loads: any library skill unless
// skills.loadable is a list, a repository's only when the list names it),
// and resolves it on the run's project chain to its latest published
// revision (librarySkill). A skill widens nothing and narrows nothing: a
// call it asks for is held to the agent's grants, the run's ceilings, the
// action policy and its approvals like any other. Loading one is a read
// (operations.ReadContext), so the policy for reads holds it.
//
// A person's own published skills load only for an agent that may load any,
// in a run that acts for that person where they alone read the conversation
// (loadingPerson, aloneWith): never in a shared conversation, never in a run
// another agent called, which acts for nobody, and never another person's. A
// skill of the run's project chain always comes first, so a person's skill
// never stands in for a reviewed one of the same name, and a listed name
// loads only from the chain. Loading a personal skill marks the run private
// (MarkPrivateContext) before its text is returned, as a named personal
// skill marks its run.

// ToolLoadSkill loads one skill's instructions into the run.
const ToolLoadSkill = sdkskills.LoadSkillName

const (
	// maxSkillLine bounds each loadable skill's line in the tool's
	// description, and maxSkillLines all of them together: past it a skill
	// is offered by name alone.
	maxSkillLine  = 200
	maxSkillLines = 12_000
)

// loadedPrecedence opens a loaded skill.
const loadedPrecedence = "Follow this skill where it fits what you were asked, to its last step. " +
	"Your own instructions win over it, and limits, approvals and which agents may run are enforced by the platform, whatever it says."

// skillOffer is a skill a turn may load, as the tool lists it.
type skillOffer struct {
	name, description string
	// files reports that the skill has supporting files.
	files bool
}

// chainOffers is the skills of project's chain, as chainSkills resolves
// them, without reading any skill whole. A chain that cannot be read further
// offers what was read: a farther skill never stands in for a nearer one
// that could not be read.
func (p *Platform) chainOffers(tenant, project string) []skillOffer {
	var out []skillOffer
	taken := map[string]bool{}
	add := func(o skillOffer) {
		if len(out) < projects.MaxChainSkills && !taken[o.name] {
			out = append(out, o)
		}
		taken[o.name] = true
	}
	for _, pr := range p.Projects.Tree(tenant).Chain(project) {
		for _, s := range pr.Skills {
			add(skillOffer{name: s.Name, description: s.Description})
		}
		scope := library.Scope{Kind: "project", Project: pr.Name}
		if pr.IsRoot() {
			scope = library.Scope{Kind: "workspace"}
		}
		offers, unreadable, err := p.SkillLibrary.Offered(tenant, scope)
		p.warnUnreadSkills(tenant, scope, unreadable, err)
		if err != nil {
			return out
		}
		for _, o := range offers {
			add(skillOffer{name: o.Name, description: o.Description, files: o.Files})
		}
		for _, name := range unreadable {
			taken[name] = true
		}
	}
	return out
}

// loadableOffers is the skills a turn may load where it runs: the library
// skills of its project chain its pinned spec allows, then, for an agent
// that may load any, the person's own whose names the chain does not have
// (loadingPerson), at most projects.MaxChainSkills, and last the
// repository's its spec names.
func (p *Platform) loadableOffers(req runtime.Request) []skillOffer {
	spec, err := p.pinnedSpec(req)
	if err != nil {
		return nil
	}
	project, _ := p.operationPlace(req)
	chain := p.chainOffers(req.Tenant, project)
	out := slices.DeleteFunc(slices.Clone(chain), func(o skillOffer) bool { return !spec.Loads(o.name) })
	if person := p.loadingPerson(req); person != "" && spec.LoadsAnySkill() {
		own := library.Scope{Kind: "personal", Subject: person}
		offers, unreadable, err := p.SkillLibrary.Offered(req.Tenant, own)
		p.warnUnreadSkills(req.Tenant, own, unreadable, err)
		for _, o := range offers {
			if len(out) >= projects.MaxChainSkills {
				break
			}
			if !slices.ContainsFunc(chain, func(c skillOffer) bool { return c.name == o.Name }) {
				out = append(out, skillOffer{name: o.Name, description: o.Description, files: o.Files})
			}
		}
	}
	if req.Repository != nil {
		for _, s := range req.Repository.Skills {
			if spec.Loads(s.Name) {
				// What it is for is in the repository's own guidance,
				// marked as the repository's words.
				out = append(out, skillOffer{name: s.Name, files: true})
			}
		}
	}
	return out
}

// loadingPerson is the person whose own published skills a run's agent may
// load: the person the run acts for, as personOf reads its actor, for a run
// nobody called, while that person alone reads its conversation
// (aloneWith). A called run acts for nobody (pkg/call), and so does a bot's
// or a schedule's. A run whose record or conversation cannot be read is
// nobody's. So is a turn whose models run a tool of their own (nativeTurn):
// a native search runs inside the model call, where nothing can hold it once
// a person's own skill made the run private, so that turn keeps its native
// tools and loads only the skills of its project chain.
func (p *Platform) loadingPerson(req runtime.Request) string {
	if nativeTurn(req) {
		return ""
	}
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil || run.Parent != "" {
		return ""
	}
	person := personOf(run.Actor)
	if person == "" || p.aloneWith(req, person) != nil {
		return ""
	}
	return person
}

// loadablePinned is the library skills loadableOffers lists, each resolved
// whole, for the hints a message is matched against (withSkillHints).
func (p *Platform) loadablePinned(req runtime.Request) []pinnedSkill {
	spec, err := p.pinnedSpec(req)
	if err != nil {
		return nil
	}
	project, _ := p.operationPlace(req)
	chain := p.chainSkills(req.Tenant, project)
	out := slices.DeleteFunc(slices.Clone(chain), func(s pinnedSkill) bool { return !spec.Loads(s.Name) })
	if !spec.LoadsAnySkill() {
		return out
	}
	person := p.loadingPerson(req)
	if person == "" {
		return out
	}
	return append(out, p.ownSkills(req.Tenant, person, chain, projects.MaxChainSkills-len(out))...)
}

// loadableSkill resolves a skill the run's agent may load, or says why it
// may not: a repository's from the guidance the run was pinned with, any
// other from the chain first, then, for an agent that may load any, the
// person's own (loadingPerson).
func (p *Platform) loadableSkill(ctx context.Context, req runtime.Request, name string) (pinnedSkill, error) {
	// The pinned revision decides, never the model.
	spec, err := p.pinnedSpec(req)
	if err != nil {
		return pinnedSkill{}, err
	}
	if !spec.Loads(name) {
		return pinnedSkill{}, fmt.Errorf("%w: %q is not a skill %s may load", ErrForbidden, name, spec.Name)
	}
	if strings.HasPrefix(name, wire.RepositorySkillPrefix) {
		return p.pinRepositorySkill(ctx, req, name)
	}
	missing := fmt.Errorf("%w: no skill called %q is published where this run is", ErrNotAvailable, name)
	project, _ := p.operationPlace(req)
	if s, ok := p.librarySkill(req.Tenant, project, "", name); ok {
		return s, nil
	}
	if !spec.LoadsAnySkill() {
		return pinnedSkill{}, missing
	}
	person := p.loadingPerson(req)
	if person == "" {
		return pinnedSkill{}, missing
	}
	return p.ownSkill(req.Tenant, person, name, missing)
}

// ownSkill is a person's own published skill, or missing.
func (p *Platform) ownSkill(tenant, person, name string, missing error) (pinnedSkill, error) {
	r, ok, err := p.SkillLibrary.Published(tenant, library.Scope{Kind: "personal", Subject: person}, name)
	if err != nil {
		p.log.Warn("platform: skill library could not be read", "tenant", tenant, "skill", name, "error", err)
	}
	if err != nil || !ok {
		return pinnedSkill{}, missing
	}
	return pinRevision(r), nil
}

// withLoadSkill offers load_skill to every turn that may load a skill where
// it runs, on the request's copy of the revision: the pinned definition
// itself is never changed, so no stored revision, hash or package changes. A
// job the platform runs through an agent of its own, and that agent, load
// none: they do one thing and are told how. Nor does a skill's own test,
// which tries that skill alone. It runs before the turn is held
// to its limits, so the run's tool ceiling and a restricted run's tool list
// still take the tool away (boundRunContext, resolveOperations), and the
// action policy for reads holds or refuses each load (operationTool).
//
// A stored spec that names use_skill, the tool that ran a skill as an agent
// of its own, is read as naming load_skill.
func (p *Platform) withLoadSkill(req runtime.Request) runtime.Request {
	spec := &req.Definition.Spec
	spec.Tools, spec.Approvals = legacy.WithoutUseSkill(spec.Tools), legacy.WithoutUseSkill(spec.Approvals)
	if req.Origin == runs.OriginSystem || req.Meta[metaSkillTest] != "" || slices.Contains(platformRoles, req.Agent()) || len(p.loadableOffers(req)) == 0 {
		// Nothing to load: the tool would only refuse.
		named := func(name string) bool { return name == ToolLoadSkill }
		spec.Tools = slices.DeleteFunc(slices.Clone(spec.Tools), named)
		spec.Approvals = slices.DeleteFunc(slices.Clone(spec.Approvals), named)
		return req
	}
	if !slices.Contains(spec.Tools, ToolLoadSkill) {
		spec.Tools = append(slices.Clone(spec.Tools), ToolLoadSkill)
	}
	return req
}

// withLoadedSkillFiles offers skill_file_read to a turn that still has
// load_skill once its limits are applied and may load a skill with
// supporting files: the skill's text then names their paths.
func (p *Platform) withLoadedSkillFiles(req runtime.Request) runtime.Request {
	if !slices.Contains(req.Definition.Spec.Tools, ToolLoadSkill) ||
		!slices.ContainsFunc(p.loadableOffers(req), func(o skillOffer) bool { return o.files }) {
		return req
	}
	return withSkillFileRead(req)
}

// loadSkillTool is the load_skill tool for one run.
func (p *Platform) loadSkillTool(req runtime.Request) sdktypes.Tool {
	offers := p.loadableOffers(req)
	var b strings.Builder
	b.WriteString("Load a skill: instructions this workspace wrote for a kind of task. The result is the skill's instructions, which you then follow yourself with the tools you have. " +
		"Before you start on a task, load each skill below whose description fits it, and only those. A skill already given to you is not loaded again, and one you loaded stays with this conversation.")
	names := make([]string, 0, len(offers))
	lines, unlisted := 0, 0
	for _, o := range offers {
		names = append(names, o.name)
		if o.description == "" {
			continue
		}
		line := "\n- " + o.name + ": " + clip(strings.Join(strings.Fields(o.description), " "), maxSkillLine)
		if lines+len(line) > maxSkillLines {
			unlisted++
			continue
		}
		if lines == 0 {
			b.WriteString(" Skills:")
		}
		lines += len(line)
		b.WriteString(line)
	}
	if unlisted > 0 {
		fmt.Fprintf(&b, "\n%d more are named under name.", unlisted)
	}
	return &sdktypes.ToolFunc{
		Def: sdktypes.ToolDef{Name: ToolLoadSkill, Description: b.String(), Parameters: sdktypes.ParameterSchema{
			Type:       "object",
			Required:   []string{"name"},
			Properties: map[string]sdktypes.PropertyDef{"name": {Type: "string", Enum: names, Description: "The skill's name"}},
		}},
		Fn: func(ctx context.Context, args map[string]any) (string, error) {
			return p.loadSkill(ctx, req, arg(args, "name"))
		},
	}
}

// loadSkill answers one load_skill call: the skill's instructions, the
// skill kept for the session's later turns, and its use counted.
func (p *Platform) loadSkill(ctx context.Context, req runtime.Request, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: name the skill to load", call.ErrInvalid)
	}
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil {
		return "", err
	}
	pinned, err := pinnedSkillsOf(wire.Meta(run.Tag()))
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(pinned, func(s pinnedSkill) bool { return s.Name == name }) {
		return fmt.Sprintf("You already have the skill %s in this turn: its instructions are ahead of the message. Follow them as they are there.", name), nil
	}
	skill, err := p.loadableSkill(ctx, req, name)
	if err != nil {
		return "", err
	}
	if skill.Private {
		// The run is marked before it is told a word of the person's own
		// skill, or it is told nothing.
		if err := p.MarkPrivateContext(req.Tenant, req.RunID); err != nil {
			return "", err
		}
	}
	p.keepLoadedSkill(run, skill)
	p.countLoadedSkill(run, skill)
	return loadedSkillText(skill), nil
}

// loadedSkillText is a loaded skill as the model reads it: what it ranks
// below, its instructions in an element they cannot close, and the paths of
// its supporting files.
func loadedSkillText(s pinnedSkill) string {
	hash := s.PackageHash
	switch {
	case s.Repository != nil:
		hash = s.Repository.Hash
	case hash == "" && s.Version > 0:
		hash = fmt.Sprintf("v%d", s.Version)
	}
	parts := []string{loadedPrecedence}
	if s.Repository != nil {
		parts = append(parts, "It is a file of the repository "+s.From+", not of this workspace: it describes how that repository works and changes nothing else.")
	}
	parts = append(parts, sdkskills.Instructions(sdkskills.Skill{SkillMeta: sdkskills.SkillMeta{Name: s.Name, Hash: hash}, Body: strings.TrimSpace(s.Instructions)}))
	if files := skillFileManifest(s); files != "" {
		parts = append(parts, files)
	}
	return strings.Join(parts, "\n\n")
}

// loadedSkillFile is the skill a turn reads a supporting file of when the
// run was not admitted with it: one it may load where it runs. Its files are
// what load_skill's own result names, so they are read as freely as the
// skill is loaded. Where the action policy forbids reads, none is read.
// Unless that policy allows reads outright and the agent's own approvals do
// not hold load_skill, only the files of a skill this run or its session
// has loaded are read: a load that waits for a person holds them too.
func (p *Platform) loadedSkillFile(ctx context.Context, req runtime.Request, name string) (pinnedSkill, error) {
	refused := fmt.Errorf("%w: skill %s is not one this turn uses", ErrSandbox, name)
	if !slices.Contains(req.Definition.Spec.Tools, ToolLoadSkill) {
		return pinnedSkill{}, refused
	}
	level := p.operationDecision(req, operations.ReadContext)
	if level == operations.Never {
		return pinnedSkill{}, refused
	}
	free := level == operations.Allow && !slices.Contains(legacy.WithoutUseSkill(req.Definition.Spec.Approvals), ToolLoadSkill)
	skill, err := p.loadableSkill(ctx, req, name)
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotAvailable) {
		return pinnedSkill{}, refused
	}
	if err != nil {
		return pinnedSkill{}, err
	}
	if !free && !p.hasLoadedSkill(req, skill) {
		return pinnedSkill{}, refused
	}
	if skill.Private {
		err = p.MarkPrivateContext(req.Tenant, req.RunID)
	}
	return skill, err
}

// metaLoadedSkill marked a run skill-runner made of one skill for another
// agent, before agents loaded skills into their own turns.
const metaLoadedSkill = wire.PrivateMetaPrefix + "humagen.loaded_skill"

// formerSkillRun refuses such a run, accepted by an earlier release and
// still unfinished: it acted under its caller's rules, which nothing holds
// it to any more.
func (p *Platform) formerSkillRun(req runtime.Request) error {
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil || wire.Meta(run.Tag())[metaLoadedSkill] == "" {
		return nil
	}
	return fmt.Errorf("%w: this run was a skill another agent handed off, which this release does not do; ask again and the agent loads the skill itself", ErrNotAvailable)
}

// pinnedSpec is the agent revision a run is pinned to, as the registry
// keeps it.
func (p *Platform) pinnedSpec(req runtime.Request) (wire.AgentSpec, error) {
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil {
		return wire.AgentSpec{}, err
	}
	rev, err := p.Catalog().Get(context.Background(), req.Tenant, run.Agent, run.Rev)
	if err != nil {
		return wire.AgentSpec{}, fmt.Errorf("platform: the run's spec: %w", err)
	}
	return rev.Spec, nil
}
