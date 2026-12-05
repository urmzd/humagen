package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
	"github.com/urmzd/saige/agent/projectcontext"
	"github.com/urmzd/saige/orchestration/event"
)

// invokedRepositorySkills resolves a person's explicit repository commands
// against the manifest already pinned on this root turn. It never reads the
// working tree. The returned skill contains provenance and tool limits only.
func (p *Platform) invokedRepositorySkills(ctx context.Context, tag event.Envelope) ([]pinnedSkill, error) {
	// Reserve the repository namespace without reparsing ordinary library
	// names or imposing its validation on unrelated connector text.
	if personOf(wire.ActorOf(tag)) == "" {
		return nil, nil
	}
	if wire.Origin(tag) != runs.OriginAPI && wire.Origin(tag) != runs.OriginSlack && wire.Origin(tag) != runs.OriginGitHub {
		return nil, nil
	}
	text := wire.TextOf(tag)
	if !strings.Contains(text, "$"+wire.RepositorySkillPrefix) && !strings.Contains(strings.ToLower(text), "@skill:"+wire.RepositorySkillPrefix) {
		return nil, nil
	}
	mentions, err := threads.ParseSkills(text, nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, mention := range mentions {
		if wire.ValidRepositorySkill(mention.Name) {
			names = append(names, mention.Name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	g, err := wire.DecodeRepositoryGuidance(wire.Meta(tag)[wire.MetaRepositoryGuidance])
	if err != nil || !g.Skills || g.Unavailable {
		return nil, fmt.Errorf("%w: this run's repository does not offer commands", ErrForbidden)
	}
	ctx, cancel := context.WithTimeout(ctx, guidanceTimeout)
	defer cancel()
	manifest, err := repoguidance.Load(ctx, p.Blobs, dirName(tag.Tenant), g.Pin)
	if err != nil {
		return nil, err
	}
	out := make([]pinnedSkill, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(manifest.Skills, func(s projectcontext.Skill) bool {
			return s.Invocation == projectcontext.InvocationPerson && wire.RepositorySkillPrefix+s.Package.Name == name
		})
		if i < 0 {
			return nil, fmt.Errorf("%w: repository command %q is unavailable at the pinned commit", ErrNotAvailable, name)
		}
		s := manifest.Skills[i]
		pin := repoSkillPin{Manifest: g.Pin, Path: s.Path, Hash: s.Package.Hash, Person: true}
		selected := pinnedSkill{Name: name, From: g.Pin.Repository + "@" + g.Pin.Ref,
			Resources: s.Package.Resources, Repository: &pin}
		if len(s.Package.AllowedTools) != 0 {
			tools := slices.Clone(s.Package.AllowedTools)
			selected.Tools = &tools
		}
		out = append(out, selected)
	}
	return out, nil
}

func pinInvokedRepositorySkills(tag *event.Envelope, commands []pinnedSkill) error {
	if len(commands) == 0 {
		return nil
	}
	var existing []pinnedSkill
	meta := wire.Meta(*tag)
	raw := meta[runs.MetaSkills]
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &existing); err != nil {
			return fmt.Errorf("platform: invalid pinned skills: %w", err)
		}
	}
	if len(existing)+len(commands) > maxPinnedSkills {
		return fmt.Errorf("%w: too many skills are pinned to this turn", threads.ErrInvalid)
	}
	old := meta[operations.MetaTools]
	wire.EditMeta(tag, func(m map[string]string) { pinSkills(m, append(existing, commands...)) })
	return keepToolLimit(tag, old)
}
