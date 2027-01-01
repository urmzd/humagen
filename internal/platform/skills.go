package platform

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	sdkskills "github.com/urmzd/humagen-sdk/agent/skills"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// Skills inherited down the tree. A project declares skills, named
// instructions, and a message posted in it, or below it, names one with
// $<name> or @skill:<name> to have the agents it starts use it:
//
//   - the tag grammar reads the skill (threads.Parse), looked up on the
//     project's chain, the nearest declaration first (projects.Tree.Skill);
//     a skill nobody on the chain declares refuses the message before
//     anything is posted (threads.UnknownSkill);
//   - a message that names a skill and tags no agent asks the agents
//     (startsForSkills), which picks the agent;
//   - when the message is accepted, answerMessage pins each skill's
//     instructions into the run's tag (runs.MetaSkills), so every attempt of
//     the run, after a restart too, is told the same whatever the projects
//     declare later; admission drops the key from every other tag (pin);
//   - the session keeps the skill's name, so its later turns go on with it
//     (session_skills.go), and an agent may load a skill nobody named
//     (load_skill.go);
//   - the key is private (runs.MetaSkills), so orchestration writes it into no
//     prompt and no record of one, a run stopped before it starts included;
//   - before orchestration reads the request, withSkills takes the pinned skills out
//     of the request's copy of the tag's meta and puts their instructions
//     ahead of the turn's text, under a line that says they rank below the
//     agent's own instructions.
//   - a skill's supporting files are named after its instructions: as
//     skill_file_read paths, a tool the turn is then always offered, or for
//     a model whose program reads this host's files itself, as paths to a
//     copy placed for the turn (hostSkillFiles).
//
// A Slack client's command whose name is a skill's on the chain uses that
// skill too: the client posts "/<name> ..." as the message, and the runs it
// starts are told to use the skill, without asking the agents, so the client's
// commands work as they did.
//
// A skill is read by whoever reads its project: its instructions are the
// project's, like the project's own instructions.

// pinnedSkill is one skill as a run's tag carries it.
type pinnedSkill struct {
	Repository  *repoSkillPin             `json:"repository,omitempty"`
	PackageID   string                    `json:"package_id,omitempty"`
	PackageHash string                    `json:"package_hash,omitempty"`
	Resources   []sdkskills.SkillResource `json:"resources,omitempty"`
	Private     bool                      `json:"private,omitempty"`
	Version     int                       `json:"version,omitempty"`
	// Carried reports that the session went on with it (session_skills.go),
	// rather than that this turn was told to use it.
	Carried bool   `json:"carried,omitempty"`
	Name    string `json:"name"`
	// From is the project that declared it when the message was accepted.
	From         string `json:"from"`
	Instructions string `json:"instructions"`
	// Description helps an agent decide whether to join, and ArgumentHint a
	// person what to write after its name; neither is pinned.
	Description  string `json:"-"`
	ArgumentHint string `json:"-"`
}

// pickText is what each agent is asked whether to join: the message, then what each
// skill it names is for.
func pickText(text string, skills []pinnedSkill) string {
	for _, s := range skills {
		text += "\n" + s.Description
	}
	return text
}

// startsForSkills is what a console message's tags start, with skills
// counted: one that names a skill and tags no agent asks the agents, which is
// added to its tags (threads.WithSkillAgent), and one with no room for it is
// refused. skillTags calls it for a message a person posts in the console as
// themselves, before threads.Decide. A path that sends a message elsewhere,
// such as to the agents a conversation selected, skips it: the runs a message
// starts are told its skills whichever agents they are (answerMessage).
func startsForSkills(ms []threads.Mention) ([]threads.Mention, error) {
	if err := threads.RoomForSkillAgent(ms); err != nil {
		return nil, err
	}
	return threads.WithSkillAgent(ms), nil
}

// skillTags settles a message's skills before it is posted: a skill nobody
// on the chain declares refuses a message typed in the console, which
// nothing is posted for (threads.UnknownSkill); a message a surface posted,
// which is there already, keeps it, refused, so its writer is told. Then a
// message a person posted in the console as themselves (console) that names
// a skill and tags no agent asks the agents (startsForSkills). A message posted
// only is not one: the asking a skill starts is not written, so a person who
// chose to post only is taken at their word. A message a client posts keeps
// the client's defaults, as its commands do: the default answers with the
// skill, and a client that lists its agents asks only its own agents. In a
// thread with selected agents (routed) the skill goes to them instead
// (threads.Decide), so no OpenName is added.
func skillTags(ms []threads.Mention, surfaced, console, routed bool) ([]threads.Mention, error) {
	if !surfaced {
		if err := threads.UnknownSkill(ms); err != nil {
			return nil, err
		}
	}
	if !console || routed {
		return ms, nil
	}
	return startsForSkills(ms)
}

// skillsOfMessage is the skills the runs a message starts are told to use:
// the ones it names, then the client command it starts with, each found on
// the chain of the thread's project now. One deleted since the message was
// parsed is left out.
func (p *Platform) skillsOfMessage(tenant string, th threads.Thread, m threads.Message, via string, actors ...string) []pinnedSkill {
	person := ""
	if len(actors) == 1 {
		person = actors[0]
	}
	var names []string
	for _, mn := range m.Mentions {
		if mn.Kind == threads.Skill && mn.Refused == "" && !slices.Contains(names, mn.Name) {
			names = append(names, mn.Name)
		}
	}
	// The client is the one that posted it now, or for a retry, which
	// passes none, the one the message records it came through.
	if via == "" && m.Via != threads.ViaConsole {
		via = m.Via
	}
	if name, ok := p.commandSkill(tenant, th, m.Text, via); ok && !slices.Contains(names, name) {
		names = append(names, name)
	}
	var out []pinnedSkill
	for _, n := range names {
		if skill, ok := p.librarySkill(tenant, th.Project, person, n); ok {
			out = append(out, skill)
		}
	}
	return out
}

// skillsNamed is the skills a turn sent straight to an agent is told to
// use: the ones its text names, read by the grammar a message's are
// (threads.ParseSkills) and found where a message posted in the project
// would find them, for the person the turn is for (librarySkill): their own
// published skills, then the published ones on the project's chain. One
// nobody declares there refuses the turn before anything starts, as it
// refuses a message typed in the console (threads.UnknownSkill): the turn
// never runs without a skill it asked for.
func (p *Platform) skillsNamed(tenant, project, person, text string) ([]pinnedSkill, error) {
	mentions, err := threads.ParseSkills(text, tagLookup{p: p, tenant: tenant, tree: p.Projects.Tree(tenant), project: project, person: person, console: true})
	if err != nil {
		return nil, err
	}
	if err := threads.UnknownSkill(mentions); err != nil {
		return nil, err
	}
	var out []pinnedSkill
	for _, mn := range mentions {
		if wire.ValidRepositorySkill(mn.Name) {
			continue
		}
		skill, ok := p.librarySkill(tenant, project, person, mn.Name)
		if !ok {
			// Unpublished or deleted between the two reads.
			return nil, fmt.Errorf("%w: there is no skill called %s", threads.ErrInvalid, mn.Name)
		}
		out = append(out, skill)
	}
	return out, nil
}

// commandSkill is the skill a message posted through a Slack client names
// with one of the client's commands: text that starts with "/<name>", where
// the client offers the command <name>. The client is the one whose
// credential posted the message, or the one whose surface the thread is on.
func (p *Platform) commandSkill(tenant string, th threads.Thread, text, via string) (string, bool) {
	rest, ok := strings.CutPrefix(text, "/")
	if !ok {
		return "", false
	}
	name, _, _ := strings.Cut(rest, " ")
	name, _, _ = strings.Cut(name, "\n")
	if !projects.ValidSkill(name) {
		return "", false
	}
	client := via
	if client == "" && th.Surface != nil {
		client = th.Surface.Client
	}
	if client == "" {
		return "", false
	}
	c, err := p.Clients.Get(tenant, client)
	if err != nil || c.Slack == nil {
		return "", false
	}
	for _, cmd := range c.Slack.Commands {
		if cmd.Name == name {
			return name, true
		}
	}
	return "", false
}

// pinSkills writes the skills a run is told to use into its tag's meta. A
// skill is instructions only: it changes no tool the run has.
func pinSkills(meta map[string]string, skills []pinnedSkill) {
	delete(meta, runs.MetaSkills)
	for _, skill := range skills {
		if skill.Private {
			meta[MetaPrivateLibraryContext] = "true"
		}
	}
	if len(skills) == 0 {
		return
	}
	raw, err := json.Marshal(skills)
	if err != nil {
		return
	}
	meta[runs.MetaSkills] = string(raw)
}

// skillsPrecedence opens the skills layer of a turn.
const skillsPrecedence = "The person asked you to use these skills for this turn. Each is instructions for a kind of task, written for this workspace: follow them in this answer. " +
	"Your own instructions win over them, and limits, approvals and which agents may run are enforced by the platform, whatever they say."

// carriedPrecedence opens the skills a session goes on with
// (session_skills.go), after those asked for now.
const carriedPrecedence = "You were given these skills earlier in this conversation. Go on following each to its last step where it fits this message, and leave it aside where it does not. " +
	"Your own instructions win over them, and limits, approvals and which agents may run are enforced by the platform, whatever they say."

// withSkills puts the instructions of the skills a run's tag was pinned with
// ahead of the request's text, and takes them out of the request's copy of
// the meta, so nothing past this seam carries them twice. The run's tag keeps
// them, so a later attempt reads them again. A pinned value that does not
// read is refused: only the platform writes it.
//
// Supporting files are named after each skill's instructions. A model that
// is offered the platform's tools reads them with skill_file_read, which a
// turn whose text lists skill: paths is always offered: it is added to the
// turn's tools here, after the run's limits have narrowed them
// (resolveOperations), so the text never names a tool the turn lacks
// (ToolSkillFileRead). One whose program reads this host's files
// itself is offered no platform tool, so host places the pinned files where
// it can read them and they are named by their paths there
// (hostSkillFiles); a turn they cannot be placed for is refused rather than
// run without them. A turn whose chain holds both kinds of model is told
// both ways. A nil host places nothing.
func withSkills(req runtime.Request, host func(runtime.Request, []pinnedSkill) (hostFiles, error)) (runtime.Request, error) {
	raw, ok := req.Meta[runs.MetaSkills]
	if !ok {
		return req, nil
	}
	meta := maps.Clone(req.Meta)
	delete(meta, runs.MetaSkills)
	req.Meta = meta
	skills, err := pinnedSkillsOf(map[string]string{runs.MetaSkills: raw})
	if err != nil {
		return req, err
	}
	if len(skills) == 0 {
		return req, nil
	}
	for _, s := range skills {
		if s.PackageID != "" && s.PackageHash == "" {
			return req, fmt.Errorf("platform: skill package %q has no snapshot hash", s.Name)
		}
	}
	files := hostFiles{tool: true}
	if host != nil && slices.ContainsFunc(skills, func(s pinnedSkill) bool { return len(s.Resources) > 0 }) {
		if files, err = host(req, skills); err != nil {
			return req, err
		}
	}
	var parts []string
	for _, carried := range []bool{false, true} {
		given := slices.DeleteFunc(slices.Clone(skills), func(s pinnedSkill) bool { return s.Carried != carried })
		if slices.ContainsFunc(given, func(s pinnedSkill) bool { return s.Repository == nil }) {
			opening := skillsPrecedence
			if carried {
				opening = carriedPrecedence
			}
			parts = append(parts, opening)
		}
		for _, s := range given {
			parts = append(parts, skillParts(s, files)...)
		}
	}
	if files.tool && slices.ContainsFunc(skills, func(s pinnedSkill) bool { return len(s.Resources) > 0 }) {
		req = withSkillFileRead(req)
	}
	req.Text = strings.Join(append(parts, req.Text), "\n\n")
	return req, nil
}

// skillParts is one skill of a turn's text: its instructions, unless they
// are in the repository's guidance, and its supporting files as this turn's
// models read them.
func skillParts(s pinnedSkill, files hostFiles) []string {
	var parts []string
	if s.Repository == nil {
		parts = append(parts, fmt.Sprintf("Skill $%s:\n%s", s.Name, strings.TrimSpace(s.Instructions)))
	}
	if len(s.Resources) == 0 {
		return parts
	}
	if files.tool {
		parts = append(parts, skillFileManifest(s))
	}
	if files.dir != "" {
		opening := "Supporting files are on this host for this turn only, read only. Read them on demand with your own file tools at these exact paths. Reading a script does not execute it:"
		if files.tool {
			// The turn may run on either kind of model, and each is
			// told which of the two ways is its own.
			opening = "If you are not offered " + ToolSkillFileRead + ", the same files are on this host for this turn only, read only. Read them on demand with your own file tools at these exact paths. Reading a script does not execute it:"
		}
		manifest := []string{opening}
		for _, resource := range listedSkillFiles(s.Instructions, s.Resources) {
			manifest = append(manifest, fmt.Sprintf("%s (%d bytes)", filepath.Join(files.dir, skillFileDirectory(s), filepath.FromSlash(resource.Path)), resource.Size))
		}
		if more := len(s.Resources) - maxListedSkillFiles; more > 0 {
			manifest = append(manifest, fmt.Sprintf("%d of %d supporting files are listed: those the instructions name first, then by path. %d more are not listed; every file is under %s.", maxListedSkillFiles, len(s.Resources), more, filepath.Join(files.dir, skillFileDirectory(s))+string(filepath.Separator)))
		}
		parts = append(parts, strings.Join(manifest, "\n"))
	}
	return parts
}

// skillFileManifest names a skill's supporting files as skill_file_read
// reads them, "" for a skill with none.
func skillFileManifest(s pinnedSkill) string {
	if len(s.Resources) == 0 {
		return ""
	}
	manifest := []string{"Supporting files are read on demand with " + ToolSkillFileRead + " using these exact paths. Reading a script does not execute it:"}
	for _, resource := range listedSkillFiles(s.Instructions, s.Resources) {
		line := fmt.Sprintf("skill:%s/%s (%d bytes)", s.Name, resource.Path, resource.Size)
		if resource.Size > maxSkillFileRead {
			line += fmt.Sprintf(", over the %d bytes %s returns", maxSkillFileRead, ToolSkillFileRead)
		}
		manifest = append(manifest, line)
	}
	if more := len(s.Resources) - maxListedSkillFiles; more > 0 {
		manifest = append(manifest, fmt.Sprintf("%d of %d supporting files are listed: those the instructions name first, then by path. %d more are not listed; %s reads any path the instructions name, as skill:%s/<path>.", maxListedSkillFiles, len(s.Resources), more, ToolSkillFileRead, s.Name))
	}
	return strings.Join(manifest, "\n")
}

// withSkillFileRead offers the turn skill_file_read, on the request's copy of
// the revision: the pinned definition itself is never changed.
func withSkillFileRead(req runtime.Request) runtime.Request {
	if slices.Contains(req.Definition.Spec.Tools, ToolSkillFileRead) {
		return req
	}
	req.Definition.Spec.Tools = append(slices.Clone(req.Definition.Spec.Tools), ToolSkillFileRead)
	return req
}

// maxListedSkillFiles is how many supporting files of one skill a turn's
// text lists: as many as a package could hold before it took more than 64
// files, so the list costs a model no more than it did then. The rest are
// counted, not named; skill_file_read reads any file of the pinned package,
// listed or not, and a coding agent is given every file on the host.
const maxListedSkillFiles = 63

// listedSkillFiles is the supporting files a turn's text names: first those
// the instructions name by their exact path, in the order they are first
// named, then the rest in package (path) order, at most maxListedSkillFiles.
//
// The instructions are read once, word by word: a word is what lies between
// spaces, quotes, brackets and the like, less a leading "./" and trailing
// sentence punctuation, and it names a file when it is that file's path. A
// path the words cannot hold (one with such a character, or ending in
// sentence punctuation) is then looked for once as an exact substring. So
// the work is one pass over the instructions, a map lookup a word, and at
// most one search a file, for at most MaxPackageFiles files over at most
// MaxPackageInstructions characters. Files named at the same place are
// ordered by path.
func listedSkillFiles(instructions string, resources []sdkskills.SkillResource) []sdkskills.SkillResource {
	if len(resources) <= maxListedSkillFiles {
		return resources
	}
	index := make(map[string]int, len(resources))
	for i, r := range resources {
		index[r.Path] = i
	}
	type mention struct{ at, i int }
	var named []mention
	taken := make([]bool, len(resources))
	name := func(at, i int) {
		if !taken[i] {
			taken[i] = true
			named = append(named, mention{at, i})
		}
	}
	word := func(from, to int) {
		w := strings.TrimRight(strings.TrimPrefix(instructions[from:to], "./"), skillPathEnd)
		if i, ok := index[w]; ok {
			name(from, i)
		}
	}
	from := -1
	for at, r := range instructions {
		switch {
		case !skillPathBreak(r) && from < 0:
			from = at
		case skillPathBreak(r) && from >= 0:
			word(from, at)
			from = -1
		}
	}
	if from >= 0 {
		word(from, len(instructions))
	}
	for i, r := range resources {
		if taken[i] || !strings.ContainsFunc(r.Path, skillPathBreak) && !strings.ContainsAny(r.Path[len(r.Path)-1:], skillPathEnd) {
			continue
		}
		if at := strings.Index(instructions, r.Path); at >= 0 {
			name(at, i)
		}
	}
	slices.SortStableFunc(named, func(a, b mention) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.i, b.i)) })
	out := make([]sdkskills.SkillResource, 0, maxListedSkillFiles)
	for _, m := range named[:min(len(named), maxListedSkillFiles)] {
		out = append(out, resources[m.i])
	}
	for i, r := range resources {
		if len(out) == maxListedSkillFiles {
			break
		}
		if !taken[i] {
			out = append(out, r)
		}
	}
	return out
}

// skillPathBreak reports a character that ends a word of a skill's
// instructions, and skillPathEnd is the punctuation a word may end with that
// is not part of a path named in a sentence.
func skillPathBreak(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`()[]{}<>,;|*", r)
}

const skillPathEnd = ".:!?"

// ProjectSkills is the skills a project declares, at the project's version,
// and what a message posted in it can name.
type ProjectSkills struct {
	Version int `json:"version"`
	// Skills is the skills the project declares itself, in its order, with
	// their instructions.
	Skills []SkillDetail `json:"skills"`
	// Offered is what a message posted here can name: the project's skills,
	// then each ancestor's, nearest first, each name once and from the
	// nearest project that declares it, at most projects.MaxChainSkills.
	Offered []projects.SkillRef `json:"offered"`
}

// SkillDetail is a skill with its instructions, as the skills route reads
// and writes it. Everywhere else a project shows its skills without them
// (projects.BriefSkills).
type SkillDetail struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argument_hint,omitempty"`
	Instructions string `json:"instructions"`
}

// SkillsInput replaces the skills a project declares, from the version read.
type SkillsInput struct {
	Version int           `json:"version"`
	Skills  []SkillDetail `json:"skills"`
}

func skillDetails(ss []projects.Skill) []SkillDetail {
	out := make([]SkillDetail, 0, len(ss))
	for _, s := range ss {
		out = append(out, SkillDetail(s))
	}
	return out
}

func skillsFrom(ss []SkillDetail) []projects.Skill {
	if ss == nil {
		return nil
	}
	out := make([]projects.Skill, 0, len(ss))
	for _, s := range ss {
		out = append(out, projects.Skill(s))
	}
	return out
}

// ProjectSkillsOf is a project's skills, "~" for the workspace. The caller
// may read the project.
func (p *Platform) ProjectSkillsOf(tenant, project string) (ProjectSkills, error) {
	name := projects.NameOf(project)
	tree := p.Projects.Tree(tenant)
	pr, ok := tree.Get(name)
	if !ok {
		return ProjectSkills{}, fmt.Errorf("%w: %q", projects.ErrNotFound, project)
	}
	return skillsOf(pr, tree), nil
}

// SetProjectSkills replaces the skills a project declares, "~" for the
// workspace. The rest is the store's: the version read, the file's fields,
// and projects:govern for the workspace and company projects. The caller
// holds ownership of the project.
func (p *Platform) SetProjectSkills(who auth.Principal, project string, w projects.Writer, in SkillsInput) (ProjectSkills, error) {
	pr, err := p.Projects.SetSkills(who.Tenant, projects.NameOf(project), in.Version, skillsFrom(in.Skills), w, p.now())
	if err != nil {
		return ProjectSkills{}, err
	}
	return skillsOf(pr, p.Projects.Tree(who.Tenant)), nil
}

// skillsOf is a project's skills and what its chain offers, from the
// version given, not read back, so a write that follows does not change
// what an earlier one answers.
func skillsOf(pr projects.Project, tree *projects.Tree) ProjectSkills {
	out := ProjectSkills{Version: pr.Version, Skills: skillDetails(pr.Skills), Offered: []projects.SkillRef{}}
	chain := []projects.Project{pr}
	if !pr.IsRoot() {
		chain = append(chain, tree.Chain(pr.Parent)...)
	}
	out.Offered = append(out.Offered, projects.SkillsOf(chain)...)
	return out
}

// SkillsIn is the skills a message posted in a project can name, "~" or ""
// for the workspace, without their instructions. The caller may read the
// project.
func (p *Platform) SkillsIn(tenant, project string) ([]projects.SkillRef, error) {
	name := projects.NameOf(project)
	tree := p.Projects.Tree(tenant)
	if !tree.Has(name) {
		return nil, fmt.Errorf("%w: %q", projects.ErrNotFound, project)
	}
	return append([]projects.SkillRef{}, tree.Skills(name)...), nil
}
