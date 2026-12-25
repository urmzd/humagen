package platform

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// Asking a memory.
//
// A person may ask a memory a question, or ask it to change, in their own
// words: "what do we deploy with?", "forget the old deploy steps". The
// workspace's memory agent answers, as a housekeeping run of the memory job
// (hooks.go, housekeeping.go): it is sent the notes and the request, it has
// no tools, so it can only read the notes it is given and answer, and the
// changes it names are filed as proposals (memory.Store.Propose) for a
// person to keep or discard. Nothing is changed on its word.
//
// The run is filed where the memory is read: an agent's in the project the
// agent lives in, or the one its notes are for; a person's own in their
// personal project, which only they read.

// ErrMemoryAsk reports why a memory cannot be asked now: no memory agent,
// one that may not answer there, housekeeping held, or a run that failed.
var ErrMemoryAsk = errors.New("memory cannot be asked")

// hookMemoryAsk is a person's request to a memory, answered by the memory
// agent. It is the memory job's.
const hookMemoryAsk = "memory-ask"

// Bounds of a request to a memory.
const (
	// MaxMemoryQuestion is the longest request, in characters.
	MaxMemoryQuestion = 2000
	// maxMemoryAnswer is the longest answer kept, in bytes.
	maxMemoryAnswer = 4000
	// maxMemoryUsed bounds the notes an answer says it used.
	maxMemoryUsed = 20
	// memoryAskNotes bounds the notes a request is sent, in characters: the
	// newest that fit.
	memoryAskNotes = 24000
	// memoryAskWait bounds how long a request waits for its answer.
	memoryAskWait = 2 * time.Minute
)

const memoryAskPrompt = `You keep %s. Below are the notes it holds, each with its id and kind, then a request from a person. The request asks about the notes, asks to change them, or both.

Reply with one JSON object and nothing else:
{"answer": "...", "used": ["<id>"], "changes": [{"op": "add", "text": "...", "kind": "fact"}, {"op": "edit", "id": "<id>", "text": "..."}, {"op": "forget", "id": "<id>"}]}

- answer: one to four short sentences, from the notes alone, in plain words: never a note's id. If the notes do not say, say so plainly. When you propose changes, say what you propose: nothing changes until a person keeps it.
- used: the ids of the notes the answer relies on, or [].
- changes: only what the person asked to change, at most %d, or []. "add" is something new to remember, "edit" is new text for one note, "forget" removes one note. A note's text is one full sentence. kind is one of fact, decision, preference, person, risk.
- Never put a password, a key, an email address or a phone number in a note.

Notes:
%s

Request: %s`

// MemoryAnswer is what a request to a memory gives back: the answer, the
// notes it says it used, the proposals filed for what it asked to change,
// and the housekeeping run that answered.
type MemoryAnswer struct {
	Answer    string        `json:"answer"`
	Used      []memory.Note `json:"used"`
	Proposals []memory.Note `json:"proposals"`
	Run       string        `json:"run"`
}

// AskMemory asks an owner's notes a question, or asks them to change, for
// who, and waits for the answer. project is where the run is filed: the
// project the notes are read in. The caller has checked that who may change
// the owner's notes: what the answer asks to change is proposed in their
// name.
func (p *Platform) AskMemory(ctx context.Context, who auth.Principal, owner, project, question string) (MemoryAnswer, error) {
	question = strings.TrimSpace(question)
	if question == "" || utf8.RuneCountInString(question) > MaxMemoryQuestion {
		return MemoryAnswer{}, fmt.Errorf("%w: a request is 1 to %d characters", memory.ErrInvalid, MaxMemoryQuestion)
	}
	if who.Subject == "" {
		return MemoryAnswer{}, fmt.Errorf("%w: a request needs a person", memory.ErrInvalid)
	}
	cfg, err := p.settings.get(who.Tenant)
	if err != nil {
		return MemoryAnswer{}, err
	}
	if cfg.MemoryAgent == "" {
		return MemoryAnswer{}, fmt.Errorf("%w: choose a memory agent in the workspace's settings", ErrMemoryAsk)
	}
	rev, err := p.Catalog().Get(ctx, who.Tenant, cfg.MemoryAgent, 0)
	if err != nil {
		if errors.Is(err, wire.ErrNotFound) {
			return MemoryAnswer{}, fmt.Errorf("%w: the memory agent is missing", ErrMemoryAsk)
		}
		return MemoryAnswer{}, err
	}
	if !cfg.AutomationRules.forHook(hookMemoryAsk).allows(rev.Spec) {
		return MemoryAnswer{}, fmt.Errorf("%w: the memory agent does not meet the workspace's automation requirements", ErrMemoryAsk)
	}
	if rev.Spec.Provider == "offline" && !p.cfg.OfflineHooks {
		return MemoryAnswer{}, fmt.Errorf("%w: the memory agent has no model", ErrMemoryAsk)
	}
	agent := rev.Spec.Name
	tree, err := p.Projects.Read(who.Tenant)
	if err != nil {
		return MemoryAnswer{}, err
	}
	if !tree.Has(project) {
		return MemoryAnswer{}, fmt.Errorf("%w: %q", projects.ErrNotFound, project)
	}
	if home, homed := tree.Home(agent); homed && home != projects.Root && !onChain(tree, project, home) {
		return MemoryAnswer{}, fmt.Errorf("%w: the memory agent lives in another project", ErrMemoryAsk)
	}
	notes, err := p.Memory.List(who.Tenant, owner)
	if err != nil {
		return MemoryAnswer{}, err
	}
	whose := fmt.Sprintf("the memory of the agent %q", ownerAgentName(owner))
	_, personal := memory.OwnerPerson(owner)
	if personal {
		whose = "one person's private memory"
	}
	prompt := fmt.Sprintf(memoryAskPrompt, whose, memory.MaxChanges, askNotes(notes, p.now()), question)

	why, day, release := p.startHousekeeping(who.Tenant, project, agent, HousekeepingMemory)
	if why != "" {
		return MemoryAnswer{}, fmt.Errorf("%w: %s", ErrMemoryAsk, why)
	}
	id := "sys-" + hookMemoryAsk + "-" + strings.ToLower(rand.Text())
	// A housekeeping run is filed at the root; it is read where the notes
	// are, as a conversation of its own there with no record.
	meta := hookMeta(hookMemoryAsk, owner, map[string]string{
		metaPlaceProject: project,
		metaPlaceThread:  id,
		// It only answers: no tool of its agent's is offered.
		operations.MetaTools: "[]",
		metaHookDay:          day,
	})
	if personal {
		meta[MetaPersonalMemoryContext] = "true"
	}
	run, started, err := p.invoke(ctx, wire.NewEvent(wire.Raise{
		ID:      id,
		Tenant:  who.Tenant,
		Agent:   agent,
		Origin:  runs.OriginSystem,
		Actor:   event.Actor{ID: "system:" + hookMemoryAsk, Display: "platform " + hookMemoryAsk, Bot: true},
		Context: meta,
		Text:    prompt,
	}))
	if err != nil || !started {
		release()
		if err == nil {
			err = fmt.Errorf("%w: the request did not start", ErrMemoryAsk)
		}
		return MemoryAnswer{}, err
	}
	done, err := p.awaitMemoryAsk(ctx, who, run)
	if err != nil {
		return MemoryAnswer{}, err
	}
	reply := readMemoryReply(done.Answer)
	out := MemoryAnswer{Answer: reply.Answer, Used: []memory.Note{}, Proposals: []memory.Note{}, Run: done.ID}
	for _, n := range notes {
		if n.Status == memory.Approved && slices.Contains(reply.Used, n.ID) && len(out.Used) < maxMemoryUsed {
			out.Used = append(out.Used, n)
		}
	}
	if len(reply.Changes) > 0 {
		filed, err := p.Memory.Propose(who.Tenant, owner, reply.Changes, who.Subject, p.now())
		if err != nil {
			return MemoryAnswer{}, err
		}
		out.Proposals = append(out.Proposals, filed...)
	}
	return out, nil
}

// awaitMemoryAsk waits for a request's run to end, within memoryAskWait. A
// person who stops waiting stops the run: nobody is left to read its answer.
func (p *Platform) awaitMemoryAsk(ctx context.Context, who auth.Principal, run runs.Run) (runs.Run, error) {
	ctx, cancel := context.WithTimeout(ctx, memoryAskWait)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		now, err := p.Runs.Get(who.Tenant, run.ID)
		if err != nil && !errors.Is(err, runs.ErrNotFound) {
			return runs.Run{}, err
		}
		switch now.Status {
		case runs.Completed:
			return now, nil
		case runs.Failed:
			return runs.Run{}, fmt.Errorf("%w: the memory agent could not answer: %s", ErrMemoryAsk, oneLine(now.Error, 300))
		case runs.Stopped:
			return runs.Run{}, fmt.Errorf("%w: the request was stopped", ErrMemoryAsk)
		}
		select {
		case <-ctx.Done():
			if err := p.requestStop(context.WithoutCancel(ctx), who.Tenant, run.ID, "the person who asked stopped waiting", who.Subject); err != nil {
				p.log.Warn("platform: a memory request could not be stopped", "tenant", who.Tenant, "run", run.ID, "error", err)
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return runs.Run{}, fmt.Errorf("%w: the memory agent took too long to answer", ErrMemoryAsk)
			}
			return runs.Run{}, ctx.Err()
		case <-tick.C:
		}
	}
}

// askNotes keeps open proposals at the end so the agent sees changes already
// proposed. Older approved notes are the first to give way when space runs out.
func askNotes(notes []memory.Note, at time.Time) string {
	var kept, open []string
	for _, n := range notes {
		switch {
		case n.Status == memory.Pending:
			open = append(open, "- (proposed, not kept yet) "+n.Text)
		case n.Status == memory.Approved && (n.ExpiresAt.IsZero() || n.ExpiresAt.After(at)):
			kept = append(kept, fmt.Sprintf("- [%s] (%s) %s", n.ID, n.Kind, n.Text))
		}
	}
	lines := append(kept, open...)
	if len(lines) == 0 {
		return "(none yet)"
	}
	size := len(lines) - 1 // one newline between each pair of notes
	for _, line := range lines {
		size += utf8.RuneCountInString(line)
	}
	if size <= memoryAskNotes {
		return strings.Join(lines, "\n")
	}
	for omitted := 1; ; omitted++ {
		size -= utf8.RuneCountInString(lines[0]) + 1
		lines = lines[1:]
		notice := fmt.Sprintf("(%d older notes not shown)", omitted)
		if len(lines) == 0 {
			return notice
		}
		if len(notice)+1+size <= memoryAskNotes {
			return notice + "\n" + strings.Join(lines, "\n")
		}
	}
}

// memoryReply is what the memory agent answers a request with.
type memoryReply struct {
	Answer  string          `json:"answer"`
	Used    []string        `json:"used"`
	Changes []memory.Change `json:"changes"`
}

// readMemoryReply reads the memory agent's answer. It is a model's words, so
// it is bounded and trusted for nothing: an answer that is not the object
// asked for is shown as it is, with nothing used and nothing proposed.
func readMemoryReply(text string) memoryReply {
	s := strings.TrimSpace(text)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimSuffix(strings.TrimPrefix(s, "```"), "```")
	var r memoryReply
	if obj, ok := firstObject(s); !ok || json.Unmarshal(obj, &r) != nil || strings.TrimSpace(r.Answer) == "" {
		return memoryReply{Answer: clip(strings.TrimSpace(text), maxMemoryAnswer)}
	}
	r.Answer = clip(strings.TrimSpace(r.Answer), maxMemoryAnswer)
	if len(r.Used) > maxMemoryUsed {
		r.Used = r.Used[:maxMemoryUsed]
	}
	if len(r.Changes) > memory.MaxChanges {
		r.Changes = r.Changes[:memory.MaxChanges]
	}
	return r
}

// firstObject is the JSON object a text holds: the whole of it, or the
// widest object within it.
func firstObject(s string) ([]byte, bool) {
	s = strings.TrimSpace(s)
	if json.Valid([]byte(s)) && strings.HasPrefix(s, "{") {
		return []byte(s), true
	}
	i, j := strings.IndexByte(s, '{'), strings.LastIndexByte(s, '}')
	if i < 0 || j <= i || !json.Valid([]byte(s[i:j+1])) {
		return structured(s)
	}
	return []byte(s[i : j+1]), true
}

// ownerAgentName is the agent an owner's notes are, for the request's words.
func ownerAgentName(owner string) string {
	if _, agent, ok := memory.OwnerAgent(owner); ok {
		return agent
	}
	return owner
}

// agentMemoryOff reports whether an agent's memory is turned off: its notes
// are kept but not sent, and nothing is proposed for it after a turn. One
// that cannot be read is taken as off, so nothing is sent that should not be.
func (p *Platform) agentMemoryOff(tenant, agent string) bool {
	name, err := p.currentAgent(tenant, agent)
	if err != nil {
		p.log.Warn("platform: whether an agent's memory is on could not be read", "tenant", tenant, "agent", agent, "error", err)
		return true
	}
	off, err := p.Memory.Off(tenant, name)
	if err != nil {
		p.log.Warn("platform: whether an agent's memory is on could not be read", "tenant", tenant, "agent", agent, "error", err)
		return true
	}
	return off
}

// usedOutsideTools reports whether a turn reached outside the workspace: its
// agent revision was granted a tool server's tools, a person's own tools or
// source search, or it read private context with a tool. A revision that
// cannot be read counts.
func (p *Platform) usedOutsideTools(ctx context.Context, run runs.Run) bool {
	if run.UsesPrivateContext() {
		return true
	}
	rev, err := p.Catalog().Get(ctx, run.Tenant, run.Agent, run.Rev)
	if err != nil {
		return true
	}
	for _, grant := range rev.Spec.Tools {
		if grant == ToolSourceSearch || grant == "person_tools" {
			return true
		}
		if _, ok, err := wire.ParseMCPGrant(grant); ok || err != nil {
			return true
		}
	}
	return false
}

// ForgetAllMemory deletes every note and proposal an owner holds, history
// included, and brings the inbox into step. Whether its memory is on is
// left as it is.
func (p *Platform) ForgetAllMemory(tenant, owner string) error {
	err := p.Memory.Drop(tenant, owner)
	p.syncMemory(tenant, owner)
	return err
}
