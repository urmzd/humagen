package platform_test

import (
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestRepositorySkillLoadsThroughTheExistingSkillRunner(t *testing.T) {
	f := &fakes{}
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-repository", "repo:review"), say("Done.")}},
		tools: map[string][]string{"lead": {platform.ToolFileRead}},
	}
	cfg := f.config()
	cfg.Limits = call.Limits{MaxDepth: 2, MaxFanOut: 4}
	p := loading(t, c, map[string][]string{"lead": {"repo:review"}}, cfg)
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true,
			Agents: []string{clients.AnyAgent}, DefaultAgent: "lead",
			Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"},
			GitHub: &clients.GitHubOptions{
				ReadRepositories: []string{"acme/site"},
				RepoContext:      &reposettings.RepoContext{Skills: reposettings.SkillsOffer},
			},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	remote := f.githubFor("token-gh")
	ref := github.Ref{Owner: "acme", Repo: "site"}
	sha := strings.Repeat("a", 40)
	remote.SeedDefaultBranch(ref, github.RepositoryBase{Name: "main", SHA: sha})
	const body = "Check this repository's conventions."
	if err := remote.SeedTree(ref, sha, github.FakeTree{Files: map[string]string{
		".agents/skills/review/SKILL.md": "---\nname: review\ndescription: Review the repository\nallowed-tools: file_read file_list\n---\n" + body,
	}}); err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "repository-skill-runner", Tenant: tenant, Agent: "lead",
		Origin: runs.OriginGitHub, Channel: "github://acme/site/issues/7", Text: "Review this change",
		Actor: event.Actor{User: "ada"}, Context: map[string]string{runs.MetaClient: "gh"},
	})
	run, err := p.Invoke(t.Context(), tag)
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	child := called(t, p, run.ID, platform.BuiltinSkillRunner, runs.Completed)
	if got := pinnedNames(t, child); !slices.Equal(got, []string{"repo:review"}) {
		t.Fatalf("child skill not pinned: %v", got)
	}
	requests := strings.Join(c.requests(platform.BuiltinSkillRunner), "\n")
	if !strings.Contains(requests, body) || !strings.Contains(requests, "Repository guidance from") {
		t.Fatalf("child did not receive the fenced skill: %s", requests)
	}
	if got := c.offered(platform.BuiltinSkillRunner); !slices.Contains(got, platform.ToolFileRead) || slices.Contains(got, platform.ToolFileList) {
		t.Fatalf("child was offered tools outside the caller's grant: %v", got)
	}
	rootRequests := strings.Join(c.requests("lead"), "\n")
	if strings.Contains(rootRequests, body) || !strings.Contains(rootRequests, "repo:review") {
		t.Fatalf("caller did not receive only the concise offer: %s", rootRequests)
	}
}
