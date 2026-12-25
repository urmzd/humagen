package platform

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/prompts"
)

// ContextLayer describes the text actually composed, and its content budget.
// Omitted content uses the same unit as Used.
// Knowledge and skills count names. A zero budget means no extra composer cap.
type ContextLayer struct {
	Version        string `json:"version,omitempty"`
	Kind           string `json:"kind"`
	From           string `json:"from"`
	Text           string `json:"text"`
	Budget         int    `json:"budget"`
	Used           int    `json:"used"`
	Omitted        int    `json:"omitted"`
	PreviewOmitted int    `json:"preview_omitted"`
	Sent           bool   `json:"sent"`
	Unit           string `json:"unit"`
	// notes and heading are what a notes layer was rendered from, so the
	// turn's budget for notes (fitNotes) can render it again shorter.
	notes   []memory.Note
	heading string
}

// ProjectContext is a bounded view of the live composition before a message.
type ProjectContext struct {
	Layers []ContextLayer `json:"layers"`
}

// turnLayers is the one composition used by both turnContext and its preview.
// Conversation text and the separately supplied system prompt belong to runtime.
// thread is the conversation the turn is in, "" for none: its own notes come
// last, nearest the conversation they are about.
func (p *Platform) turnLayers(tenant string, tree *projects.Tree, chain []projects.Project, project, channel, agent, thread string) []ContextLayer {
	workspace := p.Settings(tenant).WorkspaceName
	out := []ContextLayer{}
	if channel != "" {
		if c, err := p.Projects.Channel(tenant, project, channel); err == nil && strings.TrimSpace(c.Purpose) != "" {
			text := fmt.Sprintf("This conversation is in #%s. Its purpose: %s", c.Name, strings.TrimSpace(c.Purpose))
			out = append(out, ContextLayer{Kind: "channel", From: project, Text: text, Budget: projects.MaxPurpose, Sent: true, Unit: "characters", Used: utf8.RuneCountInString(c.Purpose)})
		}
	}

	out = append(out, p.noteLayers(tenant, chain, workspace)...)
	// The agent's own notes, nearest first: what it keeps in the project the
	// turn is filed in, then what it keeps across the workspace, the two
	// within one memory.MaxPrompt.
	left, notes := memory.MaxPrompt, p.NotesAgent(tenant, agent)
	// An agent whose memory is turned off is sent none of its own notes.
	off := p.agentMemoryOff(tenant, agent)
	if own := chain[0]; !own.IsRoot() && !off {
		heading := fmt.Sprintf("What you remember from earlier conversations in %s:", titleOf(own, workspace))
		if l, ok := p.noteLayerWithin(tenant, "agent_project_notes", own.Name, memory.AgentOwnerIn(own.Name, notes), heading, left); ok {
			out = append(out, l)
			left -= l.Used
		}
	}
	if l, ok := p.noteLayerWithin(tenant, "agent_notes", agent, notes, "What you remember from earlier conversations:", left); ok && !off {
		out = append(out, l)
	}
	if thread != "" {
		if l, ok := p.noteLayer(tenant, "conversation_notes", thread, memory.ConversationOwner(thread), "What is kept for this conversation:"); ok {
			out = append(out, l)
		}
	}
	return out
}

// noteLayer is one owner's notes as a turn is sent them, within
// memory.MaxPrompt, under a heading, or false when none is in use.
func (p *Platform) noteLayer(tenant, kind, from, owner, heading string) (ContextLayer, bool) {
	return p.noteLayerWithin(tenant, kind, from, owner, heading, memory.MaxPrompt)
}

// noteLayerWithin is noteLayer within budget characters.
func (p *Platform) noteLayerWithin(tenant, kind, from, owner, heading string, budget int) (ContextLayer, bool) {
	notes := p.notesOf(tenant, owner)
	text, used, omitted := memory.Render(notes, heading, p.now(), budget)
	if text == "" {
		return ContextLayer{}, false
	}
	return ContextLayer{Kind: kind, From: from, Text: text, Budget: budget, Used: used, Omitted: omitted, Sent: used > 0, Unit: "characters", notes: notes, heading: heading}, true
}

// notesFirst is the order the turn's budget for notes is spent in: the
// notes nearest the conversation first, a person's own last.
var notesFirst = []string{"conversation_notes", "agent_project_notes", "agent_notes", "project_notes", "ancestor_notes", "personal_notes"}

// fitNotes holds the notes of one turn, in every layer, to
// memory.MaxTurnNotes characters together, spent nearest first: a layer
// that would pass what is left is rendered again in it, the newest of its
// notes kept and the rest counted.
func (p *Platform) fitNotes(layers []ContextLayer) {
	left := memory.MaxTurnNotes
	for _, kind := range notesFirst {
		for i := range layers {
			l := &layers[i]
			if l.Kind != kind || !l.Sent {
				continue
			}
			if l.Used <= left {
				left -= l.Used
				continue
			}
			text, used, _ := memory.Render(l.notes, l.heading, p.now(), left)
			l.Omitted += l.Used - used
			l.Text, l.Used, l.Sent = text, used, used > 0
			left -= used
		}
	}
}

// ProjectContextAs previews the same layers a real turn composes, then removes
// everything the reader cannot see. Source names are never prompt text.
func (p *Platform) ProjectContextAs(ctx context.Context, who auth.Principal, project, channel, agent string) (ProjectContext, error) {
	out := ProjectContext{Layers: []ContextLayer{}}
	project = projects.NameOf(project)
	seer := p.Seer(who)
	tree := seer.tree
	chain := tree.Chain(project)
	missing := func() (ProjectContext, error) { return out, projects.ErrNotFound }
	if len(chain) == 0 || !seer.Project(project) || !seer.Agent(agent) {
		return missing()
	}
	if len(agent) == 0 || len(agent) > 63 || len(channel) > 63 {
		return out, fmt.Errorf("%w: choose an agent", projects.ErrInvalid)
	}
	rev, err := p.Catalog().Get(ctx, who.Tenant, agent, 0)
	if err != nil {
		return missing()
	}
	if !p.answersIn(who.Tenant, tree, project, agent) {
		return missing()
	}
	if channel != "" {
		if _, err := p.Projects.Channel(who.Tenant, project, channel); err != nil {
			return missing()
		}
	}
	system := ContextLayer{Kind: "agent_instructions", From: agent, Text: rev.Spec.SystemPrompt, Sent: true, Unit: "characters", Used: utf8.RuneCountInString(rev.Spec.SystemPrompt)}
	// The runtime owns the model's token window. There is no platform
	// character cap on the system prompt; only this preview is shortened.
	if system.Used > 32000 {
		system.Text = string([]rune(system.Text)[:32000])
		system.PreviewOmitted = system.Used - 32000
	}
	prefix, err := p.promptLayers(who.Tenant, project)
	if err != nil {
		return out, err
	}
	for _, layer := range prefix.Layers {
		out.Layers = append(out.Layers, promptPreview(layer))
	}
	system.Version = prompts.NewLayer("agent", agent, rev.Spec.SystemPrompt).Version
	out.Layers = append(out.Layers, system)
	for _, l := range p.turnLayers(who.Tenant, tree, chain, project, channel, agent, "") {
		if l.Kind == "agent_notes" {
			if !seer.Agent(l.From) {
				continue
			}
		} else if !seer.Project(l.From) {
			continue
		}
		out.Layers = append(out.Layers, l)
	}
	// A person's own layers are shown as a turn of the project with no
	// conversation is sent them: only in their own project (personalReaches).
	reaches := p.personalReaches(who.Tenant, project, "", who.Subject)
	for _, l := range p.personalLayers(who.Tenant, project, who.Subject) {
		if !reaches {
			l.Sent = false
			l.Omitted += l.Used
			l.Used = 0
			l.Text = ""
		}
		out.Layers = append(out.Layers, l)
	}
	// The preview shows the notes as a turn is sent them: within the turn's
	// budget.
	p.fitNotes(out.Layers)
	decision := p.ActionDecision(who.Tenant, project, agent, humanSubject(who), operations.ReadContext)
	if decision == operations.Ask || decision == operations.Never {
		for i := range out.Layers {
			l := &out.Layers[i]
			if noteKinds[l.Kind] {
				l.Sent = false
				l.Omitted += l.Used
				l.Used = 0
				l.Text = ""
			}
		}
	}

	if seer.Knowledge() {
		agentNames := []string{}
		for _, src := range rev.Spec.Sources {
			if p.SourceVisible(who, src.Name) {
				agentNames = append(agentNames, src.Name)
			}
		}
		out.Layers = append(out.Layers, nameLayer("agent_knowledge", agent, agentNames, 0))
		names := []string{}
		// Tree.Knowledge is the same bounded selection sourcesFor pins.
		for _, src := range p.knowledgeAtPlace(who.Tenant, project, channel) {
			if seer.Project(src.From) && p.SourceVisible(who, src.Name) && !slices.Contains(agentNames, src.Name) {
				names = append(names, src.Name)
			}
		}
		layer := nameLayer("knowledge", project, names, projects.MaxRunKnowledge)
		// Count only visible declarations left out by the real selection.
		seen := append(slices.Clone(agentNames), names...)
		for _, pr := range chain {
			if !seer.Project(pr.Name) {
				continue
			}
			for _, name := range pr.Knowledge {
				if p.SourceVisible(who, name) && !slices.Contains(seen, name) {
					layer.Omitted++
					seen = append(seen, name)
				}
			}
		}
		out.Layers = append(out.Layers, layer)
	}
	if defaults := p.defaultSkillPreview(ctx, who, project, agent); defaults != nil {
		out.Layers = append(out.Layers, *defaults)
	}
	names := []string{}
	for _, s := range p.AvailableSkills(who.Tenant, project, humanSubject(who)) {
		if seer.Project(s.From) {
			names = append(names, s.Name)
		}
	}
	layer := nameLayer("skills", project, names, projects.MaxChainSkills)
	seenSkills := slices.Clone(names)
	for _, pr := range chain {
		if !seer.Project(pr.Name) {
			continue
		}
		for _, skill := range pr.Skills {
			if !slices.Contains(seenSkills, skill.Name) {
				layer.Omitted++
				seenSkills = append(seenSkills, skill.Name)
			}
		}
	}
	layer.Sent = false
	out.Layers = append(out.Layers, layer)
	return out, nil
}

// notesOf reads an owner's notes for what is composed without an error to
// return: a turn's context and the views built beside it. A read that fails
// is logged and reads as no notes, so the turn goes on without them.
func (p *Platform) notesOf(tenant, owner string) []memory.Note {
	notes, err := p.Memory.List(tenant, owner)
	if err != nil {
		p.log.Error("platform: memory could not be read", "tenant", tenant, "owner", owner, "error", err)
		return nil
	}
	return notes
}

// nameLayer bounds a preview's output independently of agent spec sizes.
func nameLayer(kind, from string, names []string, budget int) ContextLayer {
	l := ContextLayer{Kind: kind, From: from, Budget: budget, Unit: "items", Sent: true}
	var kept []string
	chars := 0
	for _, name := range names {
		n := utf8.RuneCountInString(name)
		if len(kept) == 128 || chars+n > 16000 {
			l.PreviewOmitted++
			continue
		}
		kept = append(kept, name)
		chars += n
	}
	l.Text = strings.Join(kept, "\n")
	l.Used = len(names)
	return l
}
