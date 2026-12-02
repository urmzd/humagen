package platform

import (
	"slices"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/flow/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/memory"
)

// noteKinds are the layers of remembered notes, which a read policy of Ask or
// Never withholds.
var noteKinds = map[string]bool{"agent_notes": true, "notes": true, "project_notes": true, "ancestor_notes": true, "personal_notes": true, "conversation_notes": true}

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
		out = append(out, ContextLayer{Kind: "personal_briefing", From: subject, Text: "How the person asking prefers to be briefed:\n" + prefs.Briefing, Budget: 500, Used: utf8.RuneCountInString(prefs.Briefing), Sent: true, Unit: "characters"})
	}
	pr, ok := p.Projects.Tree(tenant).Get(project)
	own := ok && pr.PersonalOwner == subject
	if !own && !prefs.UsePersonalMemoryInProjects {
		return out
	}
	if l, ok := p.noteLayer(tenant, "personal_notes", subject, memory.PersonalOwner(subject), "What the person asking has chosen to remember:"); ok {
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
	owners := []string{tag.Agent}
	for _, pr := range p.Projects.Tree(tag.Tenant).Chain(project) {
		owners = append(owners, memory.ProjectOwner(pr.Name))
	}
	if thread := wire.Meta(tag)[runs.MetaThread]; thread != "" {
		owners = append(owners, memory.ConversationOwner(thread))
	}
	if subject := personOf(wire.ActorOf(tag)); subject != "" && wire.Meta(tag)["_humagen.context.personal_memory"] == "true" {
		owners = append(owners, memory.PersonalOwner(subject))
	}
	for _, owner := range owners {
		if err := p.Memory.UsedRendered(tag.Tenant, owner, wire.TextOf(tag), p.now()); err != nil {
			p.log.Warn("platform: memory use could not be recorded", "error", err)
		}
	}
}

// turnContext applies the effective read policy before any remembered content
// reaches a model. Ask is an explicit tool approval path, never an automatic read.
// The conversation whose notes the turn is sent is the one meta files it in.
//
// It is, in this order: how the person prefers to be briefed and the
// channel's purpose; then every layer of notes, held together to
// memory.MaxTurnNotes (fitNotes) and fenced off as remembered data that
// ranks below instructions; then body.
func (p *Platform) turnContext(tenant, project, channel, agent, subject, body string, meta map[string]string) string {
	decision := p.ActionDecision(tenant, project, agent, subject, operations.ReadContext)
	withheld := decision == operations.Ask || decision == operations.Never || meta[operations.MetaForceAsk] == "true"
	thread := meta[runs.MetaThread]
	tree := p.Projects.Tree(tenant)
	chain := tree.Chain(project)
	if chain == nil {
		chain = []projects.Project{{Name: project}, tree.Root()}
	}
	layers := append(p.personalLayers(tenant, project, subject), p.turnLayers(tenant, tree, chain, project, channel, agent, thread)...)
	if withheld {
		layers = slices.DeleteFunc(layers, func(l ContextLayer) bool { return noteKinds[l.Kind] })
	}
	p.fitNotes(layers)
	for _, l := range layers {
		if l.Kind == "personal_notes" && l.Sent {
			meta["_humagen.context.personal_memory"] = "true"
		}
	}
	return renderTurnLayers(layers, body)
}
