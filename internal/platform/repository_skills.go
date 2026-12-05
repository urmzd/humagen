package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/agent/projectcontext"
	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/turn"
)

// repoSkillPin is copied from the parent's authoritative guidance pin. It
// gives the child the same immutable skill without storing its body on the run.
type repoSkillPin struct {
	Manifest repoguidance.Pin `json:"manifest"`
	Path     string           `json:"path"`
	Hash     string           `json:"hash"`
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
	if slices.Contains(req.Definition.Spec.Tools, ToolUseSkill) {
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
	tools := slices.Clone(req.Definition.Spec.Tools)
	if len(s.Package.AllowedTools) != 0 {
		tools = slices.DeleteFunc(tools, func(n string) bool { return !slices.Contains(s.Package.AllowedTools, n) })
	}
	return pinnedSkill{
		Name: name, From: g.Pin.Repository + "@" + g.Pin.Ref,
		Tools: &tools, Resources: s.Package.Resources, Repository: &pin,
	}, nil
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
		if s.Path == pin.Path && s.Package.Hash == pin.Hash && s.Invocation == invocation &&
			wire.RepositorySkillPrefix+s.Package.Name == name {
			return s, nil
		}
	}
	return projectcontext.Skill{}, fmt.Errorf("%w: repository skill %q does not match this run", ErrSandbox, name)
}

func (p *Platform) withRepositorySkill(req runtime.Request) (runtime.Request, error) {
	raw := req.Meta[runs.MetaSkills]
	if raw == "" {
		return req, nil
	}
	var pinned []pinnedSkill
	if err := json.Unmarshal([]byte(raw), &pinned); err != nil {
		return req, fmt.Errorf("platform: cannot read pinned skills: %w", err)
	}
	for _, s := range pinned {
		if s.Repository == nil {
			continue
		}
		pin := *s.Repository
		sk, err := p.repositorySkill(context.Background(), req.Tenant, s.Name, pin)
		if err != nil {
			return req, err
		}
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
	return req, nil
}

func skillFileDirectory(s pinnedSkill) string {
	if s.Repository != nil {
		return "repo-" + strings.TrimPrefix(s.Name, wire.RepositorySkillPrefix)
	}
	return s.Name
}
