package platform

import (
	"encoding/json"
	"maps"
	"unicode/utf8"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/prompts"
	"github.com/urmzd/humagen/pkg/runs"
)

func (p *Platform) promptLayers(tenant, project string) (prompts.Snapshot, error) {
	settings, err := p.settings.get(tenant)
	if err != nil {
		return prompts.Snapshot{}, err
	}
	tree := p.Projects.Tree(tenant)
	var layers []prompts.Layer
	for _, l := range instructionLayers(tree.Chain(project), settings.WorkspaceName) {
		kind := "project"
		if l.From == "" {
			kind = "workspace"
		}
		layers = append(layers, prompts.NewLayer(kind, l.From, l.Text))
	}
	return prompts.Compose(settings.Prompts, layers)
}

// pinPromptLayers replaces caller-supplied pins at the admission boundary.
// It also pins when the run was asked (prompts.MetaRequestedAt), replacing
// whatever the caller said. A run another run calls (caller is that run's
// tag) copies the caller's value, so one tree agrees on one time and an eval
// tree, whose root has none, gives none. Otherwise the time is now, in the
// asking person's zone only where they alone read the answer
// (personalReaches, the briefing's gate), and in UTC elsewhere, so a shared
// room is not told where one person lives.
func (p *Platform) pinPromptLayers(tag event.Envelope, project, person, caller string) (event.Envelope, error) {
	snapshot, err := p.promptLayers(tag.Tenant, project)
	// A run its GitHub client raised on a repository is also given the
	// repository's instructions, last, so they are the nearest to the work.
	if l, ok := p.repositoryLayer(tag); ok && err == nil {
		snapshot.Layers = append(snapshot.Layers, l)
		err = snapshot.Validate()
	}
	eval := wire.Origin(tag) == OriginEval && wire.Meta(tag)[metaEvalPrefix] != ""
	if eval {
		err = json.Unmarshal([]byte(wire.Meta(tag)[metaEvalPrefix]), &snapshot)
		if err == nil {
			err = snapshot.Validate()
		}
	}
	if err != nil {
		return tag, err
	}
	asked := ""
	switch {
	case eval:
	case caller != "":
		if parent, err := p.runOfTag(tag.Tenant, caller); err == nil {
			asked = wire.Meta(parent.Tag())[prompts.MetaRequestedAt]
		}
	default:
		zone := "UTC"
		if p.personalReaches(tag.Tenant, project, wire.Meta(tag)[runs.MetaThread], person) {
			zone = p.personTimezone(tag.Tenant, person)
		}
		asked = prompts.RequestedAt(p.now(), zone)
	}
	wire.EditMeta(&tag, func(meta map[string]string) {
		err = snapshot.Pin(meta)
		delete(meta, metaEvalPrefix)
		delete(meta, prompts.MetaRequestedAt)
		if asked != "" {
			meta[prompts.MetaRequestedAt] = asked
		}
	})
	return tag, err
}

// personTimezone is the zone a person set in their preferences, or UTC.
func (p *Platform) personTimezone(tenant, person string) string {
	if person == "" || p.Prefs == nil {
		return "UTC"
	}
	pref, err := p.Prefs.Get(tenant, person)
	if err != nil {
		return "UTC"
	}
	return pref.Personal.Timezone
}

func withPromptLayers(req runtime.Request) (runtime.Request, error) {
	snapshot, ok, err := prompts.Read(req.Meta)
	if err != nil || !ok {
		return req, err
	}
	req.Definition.Spec.SystemPrompt = snapshot.System(req.Definition.Spec.SystemPrompt)
	// Private pins are provenance, not additional text for the model.
	req.Meta = maps.Clone(req.Meta)
	delete(req.Meta, prompts.MetaSnapshot)
	return req, nil
}

func promptPreview(l prompts.Layer) ContextLayer {
	return ContextLayer{Kind: l.Kind + "_instructions", From: l.From, Text: l.Text, Version: l.Version, Budget: prompts.MaxLayerChars, Used: utf8.RuneCountInString(l.Text), Sent: true, Unit: "characters"}
}

// chatRequestContext omits routing metadata from the model's request. The
// durable trigger and the operation's authorization context keep these fields.
func chatRequestContext(meta map[string]string) map[string]string {
	out := maps.Clone(meta)
	for _, key := range []string{
		prompts.MetaRequestedAt, runs.MetaThread, runs.MetaPrev, runs.MetaAsk,
		runs.MetaPicked, runs.MetaProject, runs.MetaChannel, runs.MetaMessage,
		runs.MetaWithin, runs.MetaClient, runs.MetaRequestedBy, metaKeepsNotes,
	} {
		delete(out, key)
	}
	return out
}
