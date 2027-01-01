package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/projectcontext"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// unofferedCommand refuses a turn for the repository skills its message
// named that the run's repository does not offer. The message is posted by
// then, so what refused it is kept on the tags that named them
// (refuseCommands).
type unofferedCommand struct {
	names []string
	err   error
}

func (e *unofferedCommand) Error() string { return e.err.Error() }
func (e *unofferedCommand) Unwrap() error { return e.err }

// refuseCommands marks the tags of ms that named a repository skill err
// refused, so whoever reads the message sees why nobody answered it.
func refuseCommands(ms []threads.Mention, err error) {
	var unoffered *unofferedCommand
	if !errors.As(err, &unoffered) {
		return
	}
	for i := range ms {
		if ms[i].Kind == threads.Skill && slices.Contains(unoffered.names, ms[i].Name) {
			ms[i].Refused = refusalOf(err)
		}
	}
}

// invokedRepositorySkills resolves a person's explicit repository commands
// against the manifest already pinned on this root turn. It never reads the
// working tree. The returned skill contains provenance only.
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
	if !strings.Contains(text, "$"+wire.RepositorySkillPrefix) && !strings.Contains(text, "/"+wire.RepositorySkillPrefix) && !strings.Contains(strings.ToLower(text), "@skill:"+wire.RepositorySkillPrefix) {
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
		return nil, &unofferedCommand{names, fmt.Errorf("%w: no repository here offers the skill %s", ErrNotAvailable, strings.Join(names, ", "))}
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
			return nil, &unofferedCommand{[]string{name}, fmt.Errorf("%w: the repository has no skill a person may name called %s", ErrNotAvailable, name)}
		}
		s := manifest.Skills[i]
		pin := repoSkillPin{Manifest: g.Pin, Path: s.Path, Hash: s.Package.Hash, Person: true}
		out = append(out, pinnedSkill{Name: name, From: g.Pin.Repository + "@" + g.Pin.Ref,
			Resources: s.Package.Resources, Repository: &pin})
	}
	return out, nil
}

func pinInvokedRepositorySkills(tag *event.Envelope, commands []pinnedSkill) error {
	if len(commands) == 0 {
		return nil
	}
	existing, err := pinnedSkillsOf(wire.Meta(*tag))
	if err != nil {
		return err
	}
	if len(existing)+len(commands) > maxPinnedSkills {
		return fmt.Errorf("%w: too many skills are pinned to this turn", threads.ErrInvalid)
	}
	wire.EditMeta(tag, func(m map[string]string) { pinSkills(m, append(existing, commands...)) })
	return nil
}
