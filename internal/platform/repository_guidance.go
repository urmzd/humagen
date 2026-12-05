package platform

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/agent/projectcontext"
	"github.com/urmzd/saige/durable"
	"github.com/urmzd/saige/orchestration/connectors/github"
	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/turn"
)

const guidanceTimeout = 2 * time.Second

// repositoryGuidancePolicy requires a tenant seat that still covers the
// repository. An old repository settings row grants nothing on its own.
func (p *Platform) repositoryGuidancePolicy(ctx context.Context, st *seat, repo, agent string) (reposettings.RepoContext, bool) {
	if st == nil || st.guidance == nil && st.repos == nil {
		return reposettings.RepoContext{}, false
	}
	c, enabled := p.currentInstallation(st.client)
	if !enabled || c.Surface != clients.GitHub || agent != "" && !c.Routes(agent) {
		return reposettings.RepoContext{}, false
	}
	key, err := reposettings.RepoKey(repo)
	if err != nil {
		return reposettings.RepoContext{}, false
	}
	stored, ok := p.repoSettingsOf(c, key)
	if !ok {
		return reposettings.RepoContext{}, false
	}
	policy := clientDefaults(c, key).RepoContext
	if stored.RepoContext != nil {
		policy = *stored.RepoContext
	}
	if len(policy.DiscoveryFormats()) == 0 {
		return reposettings.RepoContext{}, false
	}
	owner, name, _ := strings.Cut(key, "/")
	covered := slices.ContainsFunc(namedGitHubRepositories(c), func(named string) bool {
		return strings.EqualFold(strings.TrimSpace(named), key)
	}) || st.installed.Covers(ctx, owner, name)
	return policy, covered
}

func (p *Platform) discoverRepositoryGuidance(ctx context.Context, st *seat, repo string, policy reposettings.RepoContext) (projectcontext.Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, guidanceTimeout)
	defer cancel()
	api, ref, err := repositoryGuidanceReader(ctx, st, repo)
	if err != nil {
		return projectcontext.Manifest{}, err
	}
	return repoguidance.DiscoverGitHub(ctx, api, ref, projectcontext.WithFormats(policy.DiscoveryFormats()...))
}

func repositoryGuidanceReader(ctx context.Context, st *seat, repo string) (repoguidance.GitHubAPI, github.Ref, error) {
	owner, name, _ := strings.Cut(repo, "/")
	api := st.guidance
	if st.repos != nil {
		scoped, err := st.repos.RepoReader(ctx, owner, name)
		if err != nil {
			return nil, github.Ref{}, err
		}
		api, _ = scoped.(repoguidance.GitHubAPI)
	}
	if api == nil {
		return nil, github.Ref{}, fmt.Errorf("repository guidance: GitHub client has no tree reader")
	}
	return api, github.Ref{Owner: owner, Repo: name}, nil
}

type guidanceSource struct {
	seat   *seat
	repo   string
	kind   string
	number int
	policy reposettings.RepoContext
}

func (p *Platform) sourceOfRepositoryGuidance(ctx context.Context, tag event.Envelope) guidanceSource {
	surface := p.surfaces["github"]
	if surface == nil {
		return guidanceSource{}
	}
	agent := wire.AgentOf(tag)
	if wire.Origin(tag) == runs.OriginGitHub {
		repo, kind, number, ok := channelRepository(tag.Channel)
		if !ok || number <= 0 {
			return guidanceSource{}
		}
		st := surface.seat(tag.Tenant, runs.ClientOf(tag))
		if policy, covered := p.repositoryGuidancePolicy(ctx, st, repo, agent); covered {
			return guidanceSource{seat: st, repo: repo, kind: kind, number: number, policy: policy}
		}
		return guidanceSource{}
	}
	if origin := wire.Origin(tag); origin != runs.OriginAPI && origin != runs.OriginSlack {
		return guidanceSource{}
	}
	// Only a session's explicit repository choice gives it guidance.
	// The GitHub connector's other cross-surface read grants give data.
	selected := p.sessionRepos(tag.Tenant, wire.Meta(tag)[runs.MetaThread])
	if len(selected) != 1 || !p.readableElsewhere(tag.Tenant, selected[0].Repo) {
		return guidanceSource{}
	}
	repo := selected[0].Repo
	for _, st := range surface.all() {
		if st.client.Tenant != tag.Tenant {
			continue
		}
		if policy, covered := p.repositoryGuidancePolicy(ctx, st, repo, agent); covered {
			return guidanceSource{seat: st, repo: repo, policy: policy}
		}
	}
	return guidanceSource{}
}

// The incoming repository is derived separately from the session. A
// GitHub trigger may only reuse a pin from its own client's surface thread.
func (p *Platform) repositoryGuidanceThread(tag event.Envelope) string {
	if wire.Origin(tag) == runs.OriginGitHub {
		_, surface, ok := githubPlace(tag, runs.ClientOf(tag))
		if ok {
			thread, found, err := p.Threads.BySurface(tag.Tenant, surface)
			if err == nil && found {
				return thread.ID
			}
		}
		return ""
	}
	return wire.Meta(tag)[runs.MetaThread]
}

func (p *Platform) keepPreviousGuidance(tag event.Envelope, current *wire.RepositoryGuidance) bool {
	thread := p.repositoryGuidanceThread(tag)
	if thread == "" {
		return false
	}
	previous, err := p.Runs.LatestConversationTurn(tag.Tenant, thread)
	if err != nil {
		return false
	}
	old, err := wire.DecodeRepositoryGuidance(wire.Meta(previous.Tag())[wire.MetaRepositoryGuidance])
	if err != nil || old.Unavailable || old.Pin.SHA256 == "" || old.Pin.Repository != current.Pin.Repository || old.Policy != current.Policy {
		return false
	}
	if current.SubjectCommit != "" && !strings.EqualFold(old.SubjectCommit, current.SubjectCommit) {
		return false
	}
	current.Pin, current.Paths, current.SubjectCommit = old.Pin, old.Paths, old.SubjectCommit
	current.Unavailable = false
	return true
}

// pinRepositoryGuidance runs before acceptance and only reads live guidance
// for a new root. Child runs keep their parent's pin rather than reading a
// moving branch. A deadline or unavailable source leaves a notice in the turn.
func (p *Platform) pinRepositoryGuidance(ctx context.Context, tag *event.Envelope, edge call.Edge) error {
	if !edge.IsRoot() {
		parent, err := p.Runs.Get(tag.Tenant, runtime.RunID(tag.Tenant, edge.Parent))
		if err == nil {
			if raw := wire.Meta(parent.Tag())[wire.MetaRepositoryGuidance]; raw != "" {
				wire.SetMeta(tag, wire.MetaRepositoryGuidance, raw)
			}
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, guidanceTimeout)
	defer cancel()
	src := p.sourceOfRepositoryGuidance(ctx, *tag)
	if src.seat == nil {
		return nil
	}
	g := wire.RepositoryGuidance{
		Pin:          repoguidance.Pin{Repository: "github.com/" + strings.ToLower(src.repo)},
		Instructions: src.policy.Instructions,
		Skills:       src.policy.Skills == reposettings.SkillsOffer,
		Review:       wire.ShapeOf(*tag) == wire.ShapeReview,
		Policy:       fmt.Sprintf("%t/%s/%v", src.policy.Instructions, src.policy.Skills, src.policy.DiscoveryFormats()),
	}
	if src.kind == "pull" {
		g.SubjectCommit = pinnedHead(*tag)
	}
	if !p.keepPreviousGuidance(*tag, &g) {
		manifest, err := p.discoverRepositoryGuidance(ctx, src.seat, src.repo, src.policy)
		if err == nil {
			var pin repoguidance.Pin
			pin, err = repoguidance.Save(ctx, p.Blobs, dirName(tag.Tenant), manifest)
			if err == nil {
				g.Pin = pin
			}
		}
		if err != nil {
			p.log.Warn("platform: repository guidance unavailable", "tenant", tag.Tenant, "repository", src.repo)
			g.Unavailable = true
		} else if src.kind == "pull" && g.Instructions {
			g.Paths = guidancePaths(ctx, src)
		}
	}
	return setRepositoryGuidance(tag, g)
}

func setRepositoryGuidance(tag *event.Envelope, guidance wire.RepositoryGuidance) error {
	raw, err := guidance.Encode()
	if err != nil {
		return err
	}
	wire.SetMeta(tag, wire.MetaRepositoryGuidance, raw)
	return nil
}

// A first turn may have been admitted while we read outside the lock. Use
// its pin for a follow-up on the same subject and with the same policy.
func (p *Platform) keepAcceptedRepositoryGuidance(tag *event.Envelope, edge call.Edge) error {
	raw := wire.Meta(*tag)[wire.MetaRepositoryGuidance]
	if raw == "" || !edge.IsRoot() {
		return nil
	}
	g, err := wire.DecodeRepositoryGuidance(raw)
	if err != nil {
		return err
	}
	if p.keepPreviousGuidance(*tag, &g) {
		return setRepositoryGuidance(tag, g)
	}
	return nil
}

func guidancePaths(ctx context.Context, source guidanceSource) []string {
	if source.seat.context == nil || ctx.Err() != nil {
		return nil
	}
	owner, name, _ := strings.Cut(source.repo, "/")
	subject, err := source.seat.context.ReadContext(ctx, github.Ref{Owner: owner, Repo: name, Number: source.number}, 1)
	if err != nil {
		return nil
	}
	var paths []string
	for _, file := range subject.Files {
		path := file.Filename
		if len(path) <= 256 && path != "." && fs.ValidPath(path) && utf8.ValidString(path) && strings.IndexFunc(path, unicode.IsControl) < 0 {
			paths = append(paths, path)
			if len(paths) == 100 {
				break
			}
		}
	}
	return paths
}

func (p *Platform) loadRepositoryGuidance(ctx context.Context, tenant, agent, raw string) (*turn.RepositoryContext, error) {
	g, err := wire.DecodeRepositoryGuidance(raw)
	if err != nil {
		return nil, durable.NonRetryable(err)
	}
	if g.Unavailable && g.Pin.Repository != "" && g.Pin.SHA256 == "" {
		return &turn.RepositoryContext{Repository: g.Pin.Repository, Unavailable: true}, nil
	}
	manifest, err := repoguidance.Load(ctx, p.Blobs, dirName(tenant), g.Pin)
	if errors.Is(err, repoguidance.ErrIntegrity) || errors.Is(err, blob.ErrNotFound) {
		return nil, durable.NonRetryable(err)
	}
	if err != nil {
		return nil, err
	}
	return guidanceForTurn(manifest, g, agent), nil
}

func guidanceForTurn(manifest projectcontext.Manifest, guidance wire.RepositoryGuidance, agent string) *turn.RepositoryContext {
	out := &turn.RepositoryContext{
		Repository: manifest.Origin.Repository,
		Ref:        manifest.Origin.Ref,
		Digest:     manifest.Digest,
	}
	for _, skip := range manifest.Skipped {
		out.Skipped = append(out.Skipped, event.ContextFile{Path: skip.Path, Status: "skipped", Reason: string(skip.Reason)})
	}
	if guidance.Skills {
		out.Skills = repositorySkillOffers(manifest)
	}
	if !guidance.Instructions {
		return out
	}
	review := guidance.Review || guidanceReviewer(agent)
	if review {
		manifest.Instructions = slices.DeleteFunc(manifest.Instructions, func(in projectcontext.Instruction) bool {
			return slices.Contains(in.ExcludeAgents, "code-review")
		})
	}
	eager := map[string]bool{}
	for _, in := range manifest.Select(guidance.Paths) {
		text := repositoryText(in)
		eager[text.Path] = true
		out.Instructions = append(out.Instructions, text)
	}
	if !review {
		for _, in := range manifest.Instructions {
			text := repositoryText(in)
			if !eager[text.Path] && len(text.Scope) > 0 {
				out.Scoped = append(out.Scoped, text)
			}
		}
	}
	return out
}

func repositoryText(in projectcontext.Instruction) turn.RepositoryText {
	var scopes []string
	switch in.Scope.Kind {
	case projectcontext.ScopeDirectory:
		// A directory name is literal, even if it contains glob characters.
		dir := strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]", "{", "\\{", "}", "\\}").Replace(in.Scope.Dir)
		scopes = []string{dir + "/**"}
	case projectcontext.ScopeGlobs:
		scopes = in.Scope.Globs
	}
	return turn.RepositoryText{
		Path: in.Paths[0], Format: string(in.Format), Hash: in.Hash, Bytes: in.Bytes, Scope: scopes, Text: in.Text,
	}
}

func guidanceReviewer(agent string) bool {
	switch agent {
	case "code-reviewer", "security-reviewer", "architect-reviewer", "qa-reviewer", "github-reviewer":
		return true
	default:
		return false
	}
}
