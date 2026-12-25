package platform

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/memory"
)

// noteKinds are the layers of remembered notes, which a read policy of Ask or
// Never withholds.
var noteKinds = map[string]bool{"agent_notes": true, "agent_project_notes": true, "notes": true, "project_notes": true, "ancestor_notes": true, "personal_notes": true, "conversation_notes": true}

// The headings a person's own layers open with. They are how a turn's stored
// text is known to carry them (carriesPersonal).
const (
	briefingHeading = "How the person asking prefers to be briefed:"
	notesHeading    = "What the person asking has chosen to remember:"
)

// Personal layers belong to the effective human actor, never the machine or
// another participant. A private memory crosses into shared work only by the
// person's explicit preference. Preview uses these exact same layers.
func (p *Platform) personalLayers(tenant, project, subject string) []ContextLayer {
	out := []ContextLayer{}
	if subject == "" {
		return out
	}
	prefs := p.PreferencesOf(tenant, subject).Personal
	if prefs.Briefing != "" {
		out = append(out, ContextLayer{Kind: "personal_briefing", From: subject, Text: briefingHeading + "\n" + prefs.Briefing, Budget: 500, Used: utf8.RuneCountInString(prefs.Briefing), Sent: true, Unit: "characters"})
	}
	pr, ok := p.Projects.Tree(tenant).Get(project)
	own := ok && pr.PersonalOwner == subject
	if !own && !prefs.UsePersonalMemoryInProjects {
		return out
	}
	if l, ok := p.noteLayer(tenant, "personal_notes", subject, memory.PersonalOwner(subject), notesHeading); ok {
		out = append(out, l)
	}
	return out
}

// recordContextUse runs only after durable admission. Replayed IDs join before
// composition, so they never count the same accepted turn twice.
func (p *Platform) recordContextUse(tag event.Envelope, project string) {
	if wire.Origin(tag) != runs.OriginAPI && wire.Origin(tag) != runs.OriginManual && wire.Origin(tag) != "cron" {
		return
	}
	notes := p.NotesAgent(tag.Tenant, tag.Agent)
	owners := []string{notes}
	if project != "" {
		owners = append(owners, memory.AgentOwnerIn(project, notes))
	}
	for _, pr := range p.Projects.Tree(tag.Tenant).Chain(project) {
		owners = append(owners, memory.ProjectOwner(pr.Name))
	}
	if thread := wire.Meta(tag)[runs.MetaThread]; thread != "" {
		owners = append(owners, memory.ConversationOwner(thread))
	}
	if subject := personOf(wire.ActorOf(tag)); subject != "" && wire.Meta(tag)["_humagen.context.personal_memory"] == "true" {
		owners = append(owners, memory.PersonalOwner(subject))
	}
	// A person's own notes are sent apart from the text (turnContext).
	sent := wire.TextOf(tag)
	if personal := wire.EphemeralOf(tag); personal != "" {
		sent = personal + "\n\n" + sent
	}
	if shared := wire.SharedOf(tag); shared != "" {
		sent = shared + "\n\n" + sent
	}
	for _, owner := range owners {
		if err := p.Memory.UsedRendered(tag.Tenant, owner, sent, p.now()); err != nil {
			p.log.Warn("platform: memory use could not be recorded", "error", err)
		}
	}
}

// personalReaches reports whether a person's own layers (personalLayers) may
// go with a turn they ask: only where that person alone reads the answer.
// In a conversation, that is aloneIn, the test a person's own tools pass. A
// turn with no conversation record yet is read by its project's readers, so
// it is the person's alone only in their own project. Anywhere else the
// answer reaches other people, who would read what the briefing and notes
// shaped, and the session agent's transcript would carry them to the next
// person's turn.
func (p *Platform) personalReaches(tenant, project, thread, subject string) bool {
	if subject == "" {
		return false
	}
	if thread != "" {
		if _, err := p.Threads.Get(tenant, thread); !errors.Is(err, threads.ErrNotFound) {
			return p.aloneIn(tenant, thread, subject) == nil
		}
	}
	pr, ok := p.Projects.Tree(tenant).Get(project)
	return ok && pr.PersonalOwner == subject
}

// turnContext applies the effective read policy before any remembered content
// reaches a model. Ask is an explicit tool approval path, never an automatic read.
// The conversation whose notes the turn is sent is the one meta files it in.
//
// The shared block holds the channel purpose and authorized shared notes.
// A person's own layers go only where they alone read the answer
// (personalReaches). A shared notes budget (fitNotes) applies to both.
// The runtime sends those blocks before the request and leaves them out of
// the session transcript, so later turns read only the layers they can use.
func (p *Platform) turnContext(tenant, project, channel, agent, subject, body string, meta map[string]string) (text, shared, ephemeral string) {
	decision := p.ActionDecision(tenant, project, agent, subject, operations.ReadContext)
	withheld := decision == operations.Ask || decision == operations.Never || meta[operations.MetaForceAsk] == "true"
	thread := meta[runs.MetaThread]
	person := subject
	if !p.personalReaches(tenant, project, thread, subject) {
		person = ""
	}
	tree := p.Projects.Tree(tenant)
	chain := tree.Chain(project)
	if chain == nil {
		chain = []projects.Project{{Name: project}, tree.Root()}
	}
	layers := append(p.personalLayers(tenant, project, person), p.turnLayers(tenant, tree, chain, project, channel, agent, thread)...)
	if withheld {
		layers = slices.DeleteFunc(layers, func(l ContextLayer) bool { return noteKinds[l.Kind] })
	}
	p.fitNotes(layers)
	var personal, common []ContextLayer
	for _, l := range layers {
		if l.Kind == "personal_notes" && l.Sent {
			meta["_humagen.context.personal_memory"] = "true"
		}
		if personalKinds[l.Kind] {
			personal = append(personal, l)
		} else {
			common = append(common, l)
		}
	}
	shared, ephemeral = renderLayers(common), renderLayers(personal)
	// Configured runtimes receive the request text in its established form.
	// The native runtime supports the separate cacheable block.
	if p.cfg.Runtime != nil && shared != "" {
		return shared + "\n\n" + body, "", ephemeral
	}
	return body, shared, ephemeral
}

// personalKinds are the layers that belong to the person asking
// (personalLayers).
var personalKinds = map[string]bool{"personal_briefing": true, "personal_notes": true}

// carriesPersonal reports whether a turn's stored text holds a person's own
// layers: a heading one opens with at the start of a line. A person who
// wrote one into their message is counted too, which only ever keeps a
// transcript from other people.
func carriesPersonal(text string) bool {
	for _, heading := range []string{briefingHeading, notesHeading} {
		if strings.HasPrefix(text, heading) || strings.Contains(text, "\n"+heading) {
			return true
		}
	}
	return false
}

// markPersonalTranscript records, before the turn is accepted, that a
// turn of thread is sent a person's own layers in the text a session
// agent's transcript keeps (carriesPersonal). It must succeed before the
// turn reaches a model: a transcript holding them unmarked would be sent
// to the next person's turn. A turn with no conversation record has no
// transcript to keep them.
func (p *Platform) markPersonalTranscript(tenant, thread, text string) error {
	if thread == "" || !carriesPersonal(text) {
		return nil
	}
	if err := p.Threads.MarkPersonalTranscript(tenant, thread, true, false); err != nil && !errors.Is(err, threads.ErrNotFound) {
		return err
	}
	return nil
}

// personalTranscript reports whether the session agent's transcript of
// thread holds a turn sent a person's own layers. A turn admitted since this
// was kept marks the thread before it is accepted (markPersonalTranscript);
// a thread made since holds no older turns; the turns of an older thread are
// read once for one. What cannot be read counts as holding one.
func (p *Platform) personalTranscript(tenant, thread string) bool {
	if thread == "" {
		return false
	}
	held, scanned, err := p.Threads.PersonalTranscript(tenant, thread)
	switch {
	case errors.Is(err, threads.ErrNotFound):
		return false
	case err != nil:
		return true
	case held:
		return true
	case scanned:
		return false
	}
	turns, err := p.Runs.Conversation(tenant, thread)
	if err != nil && !errors.Is(err, runs.ErrNotFound) {
		return true
	}
	held = false
	for _, turn := range turns {
		if wire.Meta(turn.Tag())[wire.MetaSession] != "" && carriesPersonal(wire.TextOf(turn.Tag())) {
			held = true
			break
		}
	}
	if err := p.Threads.MarkPersonalTranscript(tenant, thread, held, true); err != nil {
		if held {
			return true
		}
		p.log.Warn("platform: a session's turns were read for personal context and will be read again", "thread", thread, "error", err)
	}
	return held
}

// personalTranscriptShared reports whether a session's agent transcript
// holds a person's own layers while the conversation is no longer one
// person's alone: person, who asks now, does not read it alone. Such a
// session is answered as one handed off is, by a run of its own sent the
// room (threads.go, handedOffAt), so nobody's turn is sent the transcript
// and the layers it holds again.
func (p *Platform) personalTranscriptShared(tenant string, th threads.Thread, person string) bool {
	if th.Session == nil || !p.personalTranscript(tenant, th.ID) {
		return false
	}
	return person == "" || p.aloneIn(tenant, th.ID, person) != nil
}
