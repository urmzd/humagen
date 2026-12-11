package platform_test

import (
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestRepositoryCommandReachesTheNativeTurnFromAnExplicitRequest(t *testing.T) {
	f := &fakes{}
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {say("Done.")}}}
	p := stage(t, c, f.config())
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
	const guide = "Command convention about tests."
	if err := remote.SeedTree(ref, sha, github.FakeTree{Files: map[string]string{".claude/commands/read.md": guide}}); err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "repository-command-person", Tenant: tenant, Agent: "lead",
		Origin: runs.OriginGitHub, Channel: "github://acme/site/issues/7", Text: "$repo:read",
		Actor: event.Actor{User: "ada"}, Context: map[string]string{runs.MetaClient: "gh"},
	})
	run, err := p.Invoke(t.Context(), tag)
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	requests := strings.Join(c.requests("lead"), "\n")
	if !strings.Contains(requests, guide) || !strings.Contains(requests, "Repository guidance from") {
		t.Fatalf("the native turn did not receive the fenced command: %s", requests)
	}
	if strings.Contains(wire.Meta(run.Tag())[runs.MetaSkills], guide) {
		t.Fatal("the command body was stored in the run tag")
	}
}
