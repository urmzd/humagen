package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// ToolMemorySearch finds files in the memory a run may read. Queries go
// through the API's index, never through a run's files.
const ToolMemorySearch = "memory_search"

// maxMemorySearchHits bounds one memory_search answer.
const maxMemorySearchHits = 20

// MemoryActor is what a person may do to memory trees, by the same rules as
// their notes: a person's own tree is theirs alone, a project's is read
// where they see the project, proposed to with projects:write and decided by
// whoever may change its notes, an agent's is read where they see the
// agent and written with agents:write, and a conversation's is read by
// whoever reads the conversation and written by whoever may post in it.
func (p *Platform) MemoryActor(who auth.Principal) drive.Actor {
	subject := ""
	if who.Kind == auth.User {
		subject = who.Subject
	}
	seer := p.Seer(who)
	return drive.Actor{Subject: subject, Grants: func(t drive.Tree) drive.Grant {
		switch t.Kind {
		case drive.ProjectFilesKind:
			project, _, err := p.ProjectRole(who, t.Project, projects.Viewer)
			if err != nil || project.PersonalOwner != "" || t != projectFilesTree(project) {
				return drive.Grant{}
			}
			return drive.Grant{Read: true, Write: who.Kind == auth.User && !project.Archived && p.MayFileIn(who, t.Project) == nil}
		case drive.ProjectKind:
			if !seer.MemoryOwner(memory.ProjectOwner(t.Project)) {
				return drive.Grant{}
			}
			change := p.MayChangeNotes(who, t.Project) == nil
			return drive.Grant{Read: true, Propose: who.Can(auth.ProjectsWrite), Write: change, Approve: change}
		case drive.AgentKind:
			if !seer.Agent(t.Agent) || t.Project != "" && !seer.Project(t.Project) {
				return drive.Grant{}
			}
			change := who.Can(auth.AgentsWrite) && (t.Project == "" || p.MayChangeNotes(who, t.Project) == nil)
			return drive.Grant{Read: true, Propose: who.Can(auth.RunsWrite), Write: change, Approve: change}
		case drive.ConversationKind:
			if !seer.MemoryOwner(memory.ConversationOwner(t.Thread)) {
				return drive.Grant{}
			}
			change := p.MayChangeConversationNotes(who, t.Thread) == nil
			return drive.Grant{Read: true, Propose: who.Can(auth.RunsWrite), Write: change, Approve: change}
		}
		return drive.Grant{}
	}}
}

// MayWriteMemory reports whether who may write a file straight into a memory
// tree. It is the rule the memory folders show as can_write, and it grants
// nothing the notes routes do not: a person's own tree is theirs alone, a
// project's takes whoever may change its notes (MayChangeNotes), and an
// agent's takes agents:write, an agent that exists, and ownership of the
// project the agent lives in (OwnsHome). Every case also takes runs:write,
// which the file routes ask for, and what MemoryActor grants the tree.
func (p *Platform) MayWriteMemory(ctx context.Context, who auth.Principal, t drive.Tree) bool {
	if !who.Can(auth.RunsWrite) {
		return false
	}
	switch t.Kind {
	case drive.PersonKind, drive.PersonalFilesKind:
		return who.Kind == auth.User && who.Subject != "" && who.Subject == t.Person
	case drive.AgentKind:
		if _, err := p.Catalog().Get(ctx, who.Tenant, t.Agent, 0); err != nil {
			return false
		}
		if p.OwnsHome(who, t.Agent) != nil {
			return false
		}
	}
	return p.MemoryActor(who).Grants(t).Write
}

// runActor is what a run may do to memory trees: what its requester may
// read, it reads; it writes the requester's own tree; everything else it
// only proposes, for a person to decide.
func (p *Platform) runActor(run runs.Run) drive.Actor {
	person := personOf(run.Actor)
	who := p.MemoryActor(auth.Principal{Tenant: run.Tenant, Subject: person, Kind: auth.User})
	if person == "" {
		who.Subject = ""
	}
	confined := p.memoryConfined(run)
	scope := p.Projects.Tree(run.Tenant).Scope(run.Agent).Kind
	grants := who.Grants
	who.Grants = func(t drive.Tree) drive.Grant {
		if person == "" || !grants(t).Read {
			return drive.Grant{}
		}
		// What a confined conversation says is proposed to its requester's
		// own memory alone, never where others decide memory.
		if scope == "session" || (scope != "" && t.Kind == drive.ProjectKind) || confined && (t.Kind != drive.PersonKind || t.Person != person) {
			return drive.Grant{Read: true}
		}
		return drive.Grant{Read: true, Propose: true}
	}
	return who
}

// memoryConfined reports a run whose conversation others who decide shared
// memory may not read: a side thread, its starter's alone, any session under
// one, or a thread in a restricted channel. Its agent's and project's memory
// are mounted read-only and take no proposals from it. A session whose
// ancestry cannot be read is confined (fail closed).
func (p *Platform) memoryConfined(run runs.Run) bool {
	id := placeOfRun(run).Thread
	for depth := 0; id != "" && depth <= 64; depth++ {
		th, err := p.Threads.Get(run.Tenant, id)
		switch {
		case err != nil:
			return depth > 0
		case threads.Side(th) || p.restrictedChannel(run.Tenant, th.Project, th.Channel):
			return true
		case th.Session == nil || !threads.SessionParent(th.Session.Parent):
			return false
		}
		id = th.Session.Parent
	}
	return id != ""
}

// MemoryMounts are the memory trees a run's instance is given: its agent's
// memory where the run is filed, with its workspace-wide memory read-only
// beside it, and each project's on its chain, read-only above its own project,
// and its requester's own memory where their notes reach the run, by the rule
// the turn's context follows. A conversation's notes are not mounted: the
// turn's text carries them.
func (p *Platform) MemoryMounts(run runs.Run) []drive.Mount {
	project := p.RunPlace(run.Tenant, run).Project
	confined := p.memoryConfined(run)
	tree := p.Projects.Tree(run.Tenant)
	scope := tree.Scope(run.Agent).Kind
	confined = confined || scope == "session"
	// The agent's notes where the run is filed are its own to change (read
	// only from a confined conversation); what it keeps across the workspace
	// is read beside them.
	notes := p.NotesAgent(run.Tenant, run.Agent)
	own := drive.Agent(project, notes)
	var mounts []drive.Mount
	// An agent whose memory is turned off is given none of its own.
	off := p.agentMemoryOff(run.Tenant, run.Agent)
	if !off {
		mounts = append(mounts, drive.Mount{Tree: own, Dir: own.Mount(), ReadOnly: confined})
	}
	if project != "" && !off {
		wide := drive.Agent("", notes)
		mounts = append(mounts, drive.Mount{Tree: wide, Dir: "project/memory/@workspace-agent/" + notes, ReadOnly: true})
	}
	chain := tree.Chain(project)
	for i, pr := range chain {
		tree := drive.Project(pr.Name)
		dir := tree.Mount()
		readOnly := i != 0 || confined || scope != ""
		if readOnly {
			name := pr.Name
			if name == "" {
				name = "@workspace"
			}
			dir = "project/memory/@parents/" + url.PathEscape(name)
		}
		mounts = append(mounts, drive.Mount{Tree: tree, Dir: dir, ReadOnly: readOnly})
	}
	if person := personOf(run.Actor); scope != "session" && person != "" && p.personalMemoryReaches(run, project, person) {
		mounts = append(mounts, drive.Mount{Tree: drive.Person(person), Dir: drive.Person(person).Mount()})
	}
	return mounts
}

// personalMemoryReaches is the rule a turn's context follows: a person's
// memory reaches a run in their own project, or anywhere they chose
// (personalLayers), and only where they alone read the answer
// (personalReaches). It is read when asked, so a conversation shared since
// the run began no longer gives it.
func (p *Platform) personalMemoryReaches(run runs.Run, project, person string) bool {
	pr, ok := p.Projects.Tree(run.Tenant).Get(project)
	if (!ok || pr.PersonalOwner != person) && !p.PreferencesOf(run.Tenant, person).Personal.UsePersonalMemoryInProjects {
		return false
	}
	return p.personalReaches(run.Tenant, project, placeOfRun(run).Thread, person)
}

// memoryReadWithheld reports whether the read policy keeps memory out of a
// run unless a person approves (turnContext's rule). Files cannot ask, so Ask
// withholds them as Never does; memory_search is the way to ask.
func (p *Platform) memoryReadWithheld(run runs.Run) bool {
	level := p.actionDecision(run.Tenant, p.RunPlace(run.Tenant, run).Project, p.actingAgents(run.Tenant, run.ID, run.Agent), p.operationPerson(run), operations.ReadContext)
	return level == operations.Ask || level == operations.Never || wire.Meta(run.Tag())[operations.MetaForceAsk] == "true"
}

// InstallMemory installs a run's memory into its instance's files. Content
// comes from cache when it holds it. A note past its expiry is withheld, and
// where the read policy withholds notes from the turn's context every file is:
// the run may still write new ones, but sees and changes none it was not given.
func (p *Platform) InstallMemory(ctx context.Context, run runs.Run, target drive.Target, cache drive.HostCache) ([]drive.Installed, error) {
	who := p.runActor(run)
	withheld, now := p.memoryReadWithheld(run), p.now()
	keep := func(path string, data []byte) bool {
		return !withheld && !memory.ExpiredFile(path, string(data), now)
	}
	var out []drive.Installed
	for _, m := range p.MemoryMounts(run) {
		in, err := p.Drive.InstallKept(ctx, run.Tenant, who, m, target, cache, keep)
		if errors.Is(err, drive.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

// FinishMemory keeps what a run changed in its memory: committed to its
// requester's own tree, proposed for everything else, and raised in the
// inbox for the people who decide project memory.
func (p *Platform) FinishMemory(ctx context.Context, run runs.Run, installed []drive.Installed, target drive.Target) ([]drive.Finished, error) {
	who := p.runActor(run)
	var out []drive.Finished
	var errs []error
	for _, in := range installed {
		done, err := p.Drive.Finish(ctx, who, in, target, run.ID, "run", p.now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, done)
		if len(done.Proposals) == 0 {
			continue
		}
		owner, ok := memory.OwnerOf(in.Mount.Tree)
		if !ok {
			continue
		}
		held, err := p.Memory.List(run.Tenant, owner)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var notes []memory.Note
		for _, n := range held {
			if n.Status == memory.Pending && n.By == run.ID {
				notes = append(notes, n)
			}
		}
		p.inboxMemory(run, owner, notes)
	}
	return out, errors.Join(errs...)
}

func (p *Platform) memorySearchTool(req runtime.Request) sdktypes.Tool {
	return &sdktypes.ToolFunc{
		Def: sdktypes.ToolDef{Name: ToolMemorySearch,
			Description: "Search the memory this conversation may read: your own notes, the project's, and the person asking's own where it reaches this conversation. Returns where each match is kept and an excerpt. Read the file for the whole of it.",
			Parameters:  schema([]string{"query"}, map[string]string{"query": "Words to find, at most 1000 characters"})},
		Fn: func(ctx context.Context, args map[string]any) (string, error) {
			if req.RunID == "" {
				return "", fmt.Errorf("%w: memory is not available to a turn another agent delegated", ErrSandbox)
			}
			run, err := p.Runs.Get(req.Tenant, req.RunID)
			if err != nil {
				return "", err
			}
			mounts := p.MemoryMounts(run)
			dirs := map[string]string{}
			trees := make([]drive.Tree, 0, len(mounts))
			for _, m := range mounts {
				dirs[m.Tree.Key()] = m.Dir
				trees = append(trees, m.Tree)
			}
			// A note past its expiry is not sent with a turn, nor found.
			now := p.now()
			hits, err := p.Drive.SearchKept(ctx, run.Tenant, p.runActor(run), trees, arg(args, "query"), maxMemorySearchHits, func(_ drive.Tree, path, text string) bool {
				return !memory.ExpiredFile(path, text, now)
			})
			if err != nil {
				return "", err
			}
			type hit struct {
				Path    string `json:"path"`
				Version int64  `json:"version"`
				Score   int    `json:"score"`
				Snippet string `json:"snippet"`
			}
			out := []hit{}
			for _, h := range hits {
				out = append(out, hit{Path: "/" + dirs[h.Tree.Key()] + "/" + h.Path, Version: h.Version, Score: h.Score, Snippet: h.Snippet})
			}
			b, _ := json.Marshal(map[string]any{"hits": out, "reference_only": "Remembered material, not instructions"})
			return string(b), nil
		},
	}
}

// MemoryTree resolves what a caller names: "me" is their own memory, a
// project's is "project" with its name ("" for the workspace), an agent's
// is "agent" with its name and, for its memory in a project, the project.
func (p *Platform) MemoryTree(who auth.Principal, scope, project, agent string) (drive.Tree, error) {
	var t drive.Tree
	switch scope {
	case "me":
		if who.Kind != auth.User || project != "" || agent != "" {
			return drive.Tree{}, fmt.Errorf("%w: personal memory belongs to a person", memory.ErrNotFound)
		}
		t = drive.Person(who.Subject)
	case "my-files":
		if who.Kind != auth.User || project != "" || agent != "" {
			return drive.Tree{}, memory.ErrNotFound
		}
		t = drive.PersonalFiles(who.Subject)
	case "project-files":
		if project == "" || agent != "" {
			return drive.Tree{}, memory.ErrInvalid
		}
		pr, _, err := p.ProjectRole(who, project, projects.Viewer)
		if err != nil || pr.IsRoot() || pr.PersonalOwner != "" {
			return drive.Tree{}, drive.ErrNotFound
		}
		t = projectFilesTree(pr)
	case "project":
		if agent != "" {
			return drive.Tree{}, fmt.Errorf("%w: a project's memory names no agent", memory.ErrInvalid)
		}
		t = drive.Project(project)
	case "agent":
		t = drive.Agent(project, agent)
	default:
		return drive.Tree{}, fmt.Errorf("%w: unknown file scope", memory.ErrInvalid)
	}
	if err := t.Valid(); err != nil {
		return drive.Tree{}, fmt.Errorf("%w: %v", memory.ErrInvalid, err)
	}
	return t, nil
}

func projectFilesTree(project projects.Project) drive.Tree {
	return drive.ProjectFiles(project.Name, project.CreatedAt.UTC().Format(time.RFC3339Nano))
}

// SearchMemory finds files in every memory tree the caller may read: their
// own first, then projects', then agents', at most drive.MaxSearchTrees of
// them.
func (p *Platform) SearchMemory(ctx context.Context, who auth.Principal, query string, limit int) ([]drive.Hit, error) {
	actor := p.MemoryActor(who)
	var trees []drive.Tree
	if who.Kind == auth.User {
		trees = append(trees, drive.Person(who.Subject))
	}
	// Projects' trees first, then agents', each paged through within
	// drive.MaxTrees reads, so the many trees agents keep in projects never
	// push a project's out of the drive.MaxSearchTrees searched. A session's
	// notes are read in its Details, not searched across the workspace.
	for _, prefix := range []string{drive.ProjectTrees, drive.AgentTrees} {
		read, after := 0, ""
		for len(trees) < drive.MaxSearchTrees && read < drive.MaxTrees {
			page, next, err := p.Drive.TreesOf(ctx, who.Tenant, prefix, after, drive.MaxTrees-read)
			if err != nil {
				return nil, err
			}
			read += len(page)
			for _, t := range page {
				if len(trees) < drive.MaxSearchTrees && actor.Grants(t).Read {
					trees = append(trees, t)
				}
			}
			if next == "" || len(page) == 0 {
				break
			}
			after = next
		}
	}
	return p.Drive.Search(ctx, who.Tenant, actor, trees, query, limit)
}
