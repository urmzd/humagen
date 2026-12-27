package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/projectcontext"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
)

// repoSkillPin is one skill of the guidance a run was pinned with, so every
// attempt reads the same immutable file without its body on the run. One the
// session carries has no path or hash: it is the skill of that name at the
// commit this run was pinned to (carriedRepositorySkill).
type repoSkillPin struct {
	Manifest repoguidance.Pin `json:"manifest"`
	Path     string           `json:"path,omitempty"`
	Hash     string           `json:"hash,omitempty"`
	Person   bool             `json:"person,omitempty"`
}

func repositorySkillOffers(m projectcontext.Manifest) []turn.RepositorySkill {
	var offers []turn.RepositorySkill
	for _, s := range m.Skills {
		if s.Invocation == projectcontext.InvocationModel {
			offers = append(offers, turn.RepositorySkill{
				Name: wire.RepositorySkillPrefix + s.Package.Name, Path: s.Path,
				Hash: s.Package.Hash, Format: string(s.Format), Invocation: string(s.Invocation),
				Description: s.Package.Description,
			})
		}
	}
	return offers
}

func (p *Platform) filterRepositorySkillOffers(req runtime.Request) runtime.Request {
	if req.Repository == nil || len(req.Repository.Skills) == 0 {
		return req
	}
	repo := *req.Repository
	repo.Skills = nil
	if slices.Contains(req.Definition.Spec.Tools, ToolLoadSkill) {
		if spec, err := p.pinnedSpec(req); err == nil {
			for _, s := range req.Repository.Skills {
				if spec.Loads(s.Name) {
					repo.Skills = append(repo.Skills, s)
				}
			}
		}
	}
	req.Repository = &repo
	return req
}

// pinRepositorySkill is a skill of the run's pinned guidance that the turn
// was offered, with its body, for load_skill.
func (p *Platform) pinRepositorySkill(ctx context.Context, req runtime.Request, name string) (pinnedSkill, error) {
	if req.Repository == nil {
		return pinnedSkill{}, fmt.Errorf("%w: repository skills were not offered", ErrForbidden)
	}
	i := slices.IndexFunc(req.Repository.Skills, func(s turn.RepositorySkill) bool { return s.Name == name })
	if i < 0 {
		return pinnedSkill{}, fmt.Errorf("%w: repository skill %q was not offered", ErrForbidden, name)
	}
	offer := req.Repository.Skills[i]
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil {
		return pinnedSkill{}, err
	}
	g, err := wire.DecodeRepositoryGuidance(wire.Meta(run.Tag())[wire.MetaRepositoryGuidance])
	if err != nil || !g.Skills || g.Unavailable || g.Pin.Digest != req.Repository.Digest {
		return pinnedSkill{}, fmt.Errorf("%w: repository skill %q is outside the pinned guidance", ErrForbidden, name)
	}
	pin := repoSkillPin{Manifest: g.Pin, Path: offer.Path, Hash: offer.Hash}
	s, err := p.repositorySkill(ctx, req.Tenant, name, pin)
	if err != nil {
		return pinnedSkill{}, err
	}
	return pinnedSkill{
		Name: name, From: g.Pin.Repository + "@" + g.Pin.Ref, Instructions: s.Package.Body,
		Resources: s.Package.Resources, Repository: &pin,
	}, nil
}

// carriedRepositorySkill is a repository's skill a session goes on with, for
// a run pinned to the repository's guidance: false for one that is not. The
// session may have moved to a newer commit, so the skill is found by name at
// this run's, when its turn starts (withRepositorySkill).
func carriedRepositorySkill(tag event.Envelope, s sessionSkill) (pinnedSkill, bool) {
	g, err := wire.DecodeRepositoryGuidance(wire.Meta(tag)[wire.MetaRepositoryGuidance])
	if err != nil || !g.Skills || g.Unavailable {
		return pinnedSkill{}, false
	}
	return pinnedSkill{
		Name: s.Name, From: g.Pin.Repository + "@" + g.Pin.Ref,
		Repository: &repoSkillPin{Manifest: g.Pin, Person: s.Named},
	}, true
}

func (p *Platform) repositorySkill(ctx context.Context, tenant, name string, pin repoSkillPin) (projectcontext.Skill, error) {
	m, err := repoguidance.Load(ctx, p.Blobs, dirName(tenant), pin.Manifest)
	if err != nil {
		return projectcontext.Skill{}, err
	}
	invocation := projectcontext.InvocationModel
	if pin.Person {
		invocation = projectcontext.InvocationPerson
	}
	for _, s := range m.Skills {
		if (pin.Path == "" || s.Path == pin.Path && s.Package.Hash == pin.Hash) && s.Invocation == invocation &&
			wire.RepositorySkillPrefix+s.Package.Name == name {
			return s, nil
		}
	}
	if pin.Path == "" {
		return projectcontext.Skill{}, errNoCarriedSkill
	}
	return projectcontext.Skill{}, fmt.Errorf("%w: repository skill %q does not match this run", ErrSandbox, name)
}

// errNoCarriedSkill is a skill a session carries that the commit a run is
// pinned to no longer has.
var errNoCarriedSkill = fmt.Errorf("%w: the repository no longer has that skill", ErrSandbox)

func (p *Platform) withRepositorySkill(req runtime.Request) (runtime.Request, error) {
	pinned, err := pinnedSkillsOf(req.Meta)
	if err != nil {
		return req, err
	}
	found := make([]pinnedSkill, 0, len(pinned))
	for _, s := range pinned {
		if s.Repository == nil {
			found = append(found, s)
			continue
		}
		pin := *s.Repository
		sk, err := p.repositorySkill(context.Background(), req.Tenant, s.Name, pin)
		if errors.Is(err, errNoCarriedSkill) {
			continue
		}
		if err != nil {
			return req, err
		}
		s.Resources = sk.Package.Resources
		found = append(found, s)
		repo := turn.RepositoryContext{Repository: pin.Manifest.Repository, Ref: pin.Manifest.Ref, Digest: pin.Manifest.Digest}
		if req.Repository != nil {
			if req.Repository.Repository != repo.Repository || req.Repository.Digest != repo.Digest || req.Repository.Ref != repo.Ref {
				return req, fmt.Errorf("%w: repository skill and guidance use different pins", ErrSandbox)
			}
			repo = *req.Repository
		}
		repo.Instructions = append(slices.Clone(repo.Instructions), turn.RepositoryText{
			Path: sk.Path, Format: string(sk.Format), Hash: sk.Package.Hash,
			Bytes: len(sk.Package.Body), Text: sk.Package.Body,
		})
		req.Repository = &repo
	}
	if slices.ContainsFunc(pinned, func(s pinnedSkill) bool { return s.Repository != nil && s.Carried }) {
		// The turn is told what was found at its commit. The run's tag
		// keeps the pin as it was admitted.
		raw, err := json.Marshal(found)
		if err != nil {
			return req, err
		}
		req.Meta = maps.Clone(req.Meta)
		req.Meta[runs.MetaSkills] = string(raw)
	}
	return req, nil
}

func skillFileDirectory(s pinnedSkill) string {
	if s.Repository != nil {
		return "repo-" + strings.TrimPrefix(s.Name, wire.RepositorySkillPrefix)
	}
	return s.Name
}
