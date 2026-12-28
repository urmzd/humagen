package platform

import (
	"errors"
	"fmt"
	"slices"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/corpora"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// What a run read with a person's own account (their plugins, a source
// searched as them) stays with that person. Nothing stops a prompt injected
// into what was read from asking the agent to send it on, so once a run, an
// earlier turn of its conversation or a run that called it has used such a
// tool (UsesPrivateContext), every tool that sends what it is given out of
// the run waits for that person, who sees the call's arguments. A tool that
// also needs someone else's approval is refused instead, since asking them
// would show them what was read. A run such a tree calls carries the mark
// from admission, so its own outbound tools, its answers, memory and
// deliveries are held the same way.

// leavesAlways are the tools that send what they are given out of the run
// whatever their category: the public web, the shell (which may reach the
// network), and saving an agent, whose instructions others read.
var leavesAlways = []string{ToolWebSearch, ToolWebFetch, ToolShell, ToolSaveAgent}

// privateFor is whom a call of this tool is held for, as privateTree says,
// with one more case: a web tool (web_search, web_fetch) is also held for
// the person whose own notes or skill this run was given (the run's
// ContextFlags mark from admission), since a page it read could ask it to
// send them to an address. Every other tool keeps what privateTree says:
// the shell runs in a sandbox whose network the egress allowlist bounds,
// saving an agent already waits for a manager, and an agent call stays in
// the workspace, where privateRun keeps such a run out of memory, evals and
// routing. Holding those on the mark alone would ask for every command of a
// coding turn and refuse building an agent in the person's own project.
func (t *operationTool) privateFor() (person string, private bool) {
	if person, private := t.p.privateTree(t.req.Tenant, t.req.RunID); private {
		return person, true
	}
	if !slices.Contains(WebTools(), t.toolName()) || t.p.ContextFlags == nil || !t.p.ContextFlags.Has(t.req.Tenant, t.req.RunID) {
		return "", false
	}
	run, err := t.p.Runs.Get(t.req.Tenant, t.req.RunID)
	if err != nil {
		return nobody, true
	}
	if run.Parent != "" {
		if run, err = t.p.Runs.Get(t.req.Tenant, run.Root); err != nil {
			return nobody, true
		}
	}
	if person = personOf(run.Actor); person == "" {
		return nobody, true
	}
	return person, true
}

// toolName is the tool's current name: its declaration's, else its
// definition's, with an old name read as the new one.
func (t *operationTool) toolName() string {
	name := t.decl.Name
	if name == "" {
		name = t.Definition().Name
	}
	return legacy.ToolName(name)
}

// staysInTheRun are the tools outside reads and file writes that keep what
// they are given inside the run, or give it only to the person: they read,
// record the run's own outcome, or tell or ask the person.
var staysInTheRun = []string{ToolMemorySearch, ToolBackgroundList, ToolReadEvals, ToolProjectChanges, ToolOutcome, ToolConnections, ToolNotify, toolAskPerson}

// leavesTheRun reports whether a call of the tool may carry what it is given
// out of the run: to another agent, the web, a message, a publication, the
// shell, new background work or a schedule, an agent's or the workspace's
// instructions, a query sent with the person's account, any tool of a tool
// provider's group, including every personal MCP tool, or a tool the registry
// does not know.
func (t *operationTool) leavesTheRun() bool {
	// Plugin setup reports local connection state only to its owner. Its
	// output is personal, but the tool sends no input to a provider.
	if _, ok := t.Tool.(*pluginSetupTool); ok {
		return false
	}

	// The person's own MCP server receives the call's arguments even when it
	// marks the operation read-only. Read and write classify the action, not
	// whether data leaves the run.
	if _, own := t.Tool.(*personServerTool); own {
		return true
	}
	// Another tool acting with the person's account sends its query to a
	// provider (a catalog, a source, a corpus).
	if t.ActsForPerson() {
		return true
	}
	// A tool of a group a run is granted, a tool provider's, may send what
	// it is given to wherever its server reaches, whatever its grant says.
	if t.decl.Group != "" {
		return true
	}
	name := t.toolName()
	switch {
	case slices.Contains(leavesAlways, name):
		return true
	case slices.Contains(staysInTheRun, name):
		return false
	}
	switch t.decl.Category {
	case operations.ReadContext, operations.WriteFiles:
		return false
	}
	return true
}

// privateThread is the key a conversation that read with a person's own
// account is marked under in the context flags.
func privateThread(thread string) string { return "thread:" + thread }

// threadMarked reports whether a conversation was marked as having read
// with a person's own account. A mark that cannot be read counts as set
// (contextflags.Has).
func (p *Platform) threadMarked(tenant, thread string) bool {
	return thread != "" && p.ContextFlags != nil && p.ContextFlags.Has(tenant, privateThread(thread))
}

// admittedPrivate reports whether a run being admitted carries a person's
// private context from the start: the run that called it does, or its
// conversation was marked by an earlier turn.
func (p *Platform) admittedPrivate(tag event.Envelope, edge call.Edge) bool {
	if edge.Parent != "" {
		if _, private := p.privateTree(tag.Tenant, runtime.RunID(tag.Tenant, edge.Parent)); private {
			return true
		}
	}
	thread := wire.Meta(tag)[runs.MetaThread]
	return p.threadMarked(tag.Tenant, thread)
}

// privateTree reports whether a run carries a person's private context: it
// read with a person's own account, or was admitted private (a run that
// called it, or an earlier turn of its conversation, had), or its
// conversation was marked since. person is whom the tree acts for, its
// root's person, who alone may let anything out. It reads the run, the
// conversation's mark and, when private and called, the root: never the
// turns before it. What cannot be read counts as private, for nobody,
// except a run the index does not hold at all: it read nothing with
// anyone's account, since a tool that acts with one marks its run first and
// is refused when that run cannot be found (MarkPrivateContext).
func (p *Platform) privateTree(tenant, runID string) (person string, private bool) {
	run, err := p.Runs.Get(tenant, runID)
	if errors.Is(err, runs.ErrNotFound) {
		return "", false
	}
	if err != nil {
		return nobody, true
	}
	if !run.UsesPrivateContext() && !p.threadMarked(tenant, run.Thread) {
		return "", false
	}
	root := run
	if run.Parent != "" {
		if root, err = p.Runs.Get(tenant, run.Root); err != nil {
			return nobody, true
		}
	}
	if person = personOf(root.Actor); person == "" || p.foreign(tenant, root.ID) {
		return nobody, true
	}
	// A conversation marked by someone else's own account, or holding a
	// turn that read with it, is theirs to let out, not this person's.
	if p.privateForOthers(tenant, root.Thread, person, false) || (run.Thread != root.Thread && p.privateForOthers(tenant, run.Thread, person, false)) {
		return nobody, true
	}
	return person, true
}

// foreignRun is the key a run is marked under when it carries what another
// person's own account returned (admitForeign).
func foreignRun(run string) string { return "foreign:" + run }

// foreign reports whether a run carries another person's private answer: a
// mark that cannot be read counts as set.
func (p *Platform) foreign(tenant, run string) bool {
	return p.ContextFlags != nil && p.ContextFlags.Has(tenant, foreignRun(run))
}

// privateForOthers reports whether a turn in thread read with the own
// account of anyone but person: any turn, or with transcript only the
// session agent's own (threads.PrivateForOthers). A thread whose turns were
// never scanned, one from before its record kept this, is scanned once
// (scanPrivateFor). What cannot be read counts as such a turn; a thread
// with no record, a conversation from before threads, holds none, since its
// later turns are sent its runs, which carry their own marks (withheld).
func (p *Platform) privateForOthers(tenant, thread, person string, transcript bool) bool {
	if thread == "" {
		return false
	}
	if err := p.scanPrivateFor(tenant, thread); err != nil {
		return true
	}
	others, err := p.Threads.PrivateForOthers(tenant, thread, person, transcript)
	if errors.Is(err, threads.ErrNotFound) {
		return false
	}
	return err != nil || others
}

// scannedPrivateFor is the key a thread is marked under once its turns'
// private marks were recorded on it (scanPrivateFor).
func scannedPrivateFor(thread string) string { return "private-for:" + thread }

// scanPrivateFor records on a thread the person of every turn of it that
// read with their own account, once: a turn since records itself
// (MarkPrivateContext), but one from before the thread kept this did not.
func (p *Platform) scanPrivateFor(tenant, thread string) error {
	if p.ContextFlags == nil || p.ContextFlags.Has(tenant, scannedPrivateFor(thread)) {
		return nil
	}
	turns, err := p.Runs.Conversation(tenant, thread)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return err
	}
	for _, turn := range turns {
		person := personOf(turn.Actor)
		if !turn.UsesPrivateContext() || person == "" {
			continue
		}
		transcript := wire.Meta(turn.Tag())[wire.MetaSession] != ""
		if err := p.Threads.MarkPrivateFor(tenant, thread, person, transcript); err != nil && !errors.Is(err, threads.ErrNotFound) {
			return err
		}
	}
	return p.ContextFlags.Mark(tenant, scannedPrivateFor(thread))
}

// admitForeign marks a run that answers from its session's transcript when
// a turn of that transcript read with the own account of someone other than
// the person it acts for. A turn another agent answered, one a message
// mentioned, keeps its own transcript and does not count. The transcript holds that answer whatever the room shows,
// and no one but its owner may let it out, so nothing the run does may
// leave it: its outbound calls are refused without asking (privateTree's
// nobody). A thread that cannot be read counts as holding one.
func (p *Platform) admitForeign(tenant, runID, thread, person string) error {
	if !p.privateForOthers(tenant, thread, person, true) {
		return nil
	}
	if err := p.Runs.MarkPrivateContext(tenant, runID); err != nil {
		return err
	}
	if p.ContextFlags == nil {
		return nil
	}
	return p.ContextFlags.Mark(tenant, foreignRun(runID))
}

// withheld is the room as a request person posted is sent it: an answer
// that used someone else's own account is replaced by a note saying so, so
// nothing it found reaches what they ask for. person "" is nobody's request,
// and is shown no such answer.
func (p *Platform) withheld(tenant string, turns []threads.Turn, person string) []threads.Turn {
	out := make([]threads.Turn, len(turns))
	for i, turn := range turns {
		out[i] = turn
		if turn.Run == nil || !turn.Run.UsesPrivateContext() {
			continue
		}
		owner := p.answerOwner(tenant, *turn.Run)
		if owner != "" && owner == person {
			continue
		}
		r := *turn.Run
		r.Answer = withheldAnswer(p.NameOf(tenant, owner))
		out[i] = threads.RunTurn(r)
	}
	return out
}

// withheldText is a run's answer as a request made for person is shown it:
// a note in its place when it used someone else's own account.
func (p *Platform) withheldText(tenant string, r runs.Run, person string) string {
	if !r.UsesPrivateContext() {
		return r.Answer
	}
	owner := p.answerOwner(tenant, r)
	if owner != "" && owner == person {
		return r.Answer
	}
	return withheldAnswer(p.NameOf(tenant, owner))
}

// answerOwner is whose request may be sent a private answer word for word:
// the person the run acts for, or nobody when it answered from a transcript
// holding another person's own account (foreign). Such an answer may repeat
// what that account returned, and a request its asker makes next is sent to
// runs not held as private, so it is a note for everyone, its asker too.
func (p *Platform) answerOwner(tenant string, r runs.Run) string {
	if p.foreign(tenant, r.ID) {
		return ""
	}
	return personOf(r.Actor)
}

// withheldAnswer is what a request someone else posted is sent in place of
// an answer that used owner's own account.
func withheldAnswer(owner string) string {
	if owner == "" {
		owner = "another person"
	}
	return fmt.Sprintf("(This answer used %s's own account, so it is not shown to requests other people make. Ask %s for what you need from it.)", owner, owner)
}

// privatePrompt asks the person to let a call out of a run that read with
// their account, naming the agent it would brief when it is a call.
func privatePrompt(req runtime.Request, tool string, c sdktypes.ToolCallPart) string {
	if legacy.ToolName(tool) == ToolAgent {
		if callee, _ := c.Arguments["agent"].(string); callee != "" {
			return fmt.Sprintf("This conversation read your own accounts. Allow %s to send this brief to %s?", req.Agent(), callee)
		}
	}
	if tool == ToolCorpusQuery {
		// The model wrote the name: only one a connector can have is shown.
		if warehouse, _ := c.Arguments["connector"].(string); corpora.ValidName(warehouse) {
			return fmt.Sprintf("Allow %s to read rows from %s with your login?", req.Agent(), warehouse)
		}
	}
	return fmt.Sprintf("This conversation read your own accounts. Allow %s to use %s with it?", req.Agent(), tool)
}

// privateRefusal is what the model is told when a call out of a private
// tree was not let through.
func privateRefusal(name string) string {
	if name == nobody || name == "" {
		return "this conversation holds what another person's own account returned, so nothing may be sent out of it from your request; ask in a conversation of your own"
	}
	return fmt.Sprintf("this conversation read %s's own accounts, so a call that sends anything out of it needs %s's approval, and one that needs anyone else's is refused; tell %s, who can start a conversation that has not used their accounts", name, name, name)
}
