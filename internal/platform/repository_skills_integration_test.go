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
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
)

// A repository's skill loads into the turn of an agent that lists it, marked
// as the repository's words, and the session goes on with it, at the commit
// each later run is pinned to.
func TestARepositorySkillLoadsAndStaysWithTheSession(t *testing.T) {
	f := &fakes{}
	c := &cast{
		says:  map[string][][]sdktypes.Delta{"lead": {loadingSkill("load-repository", "repo:review"), say("Done."), say("Again.")}},
		tools: map[string][]string{"lead": {platform.ToolFileRead, platform.ToolFileList}}, continues: true,
	}
	cfg := f.config()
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
	ask := func(id string) runs.Run {
		t.Helper()
		tag := wire.NewEvent(wire.Raise{ID: id, Tenant: tenant, Agent: "lead",
			Origin: runs.OriginGitHub, Channel: "github://acme/site/issues/7", Text: "Review this change",
			Actor: event.Actor{User: "ada"}, Context: map[string]string{runs.MetaClient: "gh"},
		})
		// The address the connector raises an issue's comment at.
		tag.Source = "github://acme/site/issues/7"
		run, err := p.Invoke(t.Context(), tag)
		if err != nil {
			t.Fatal(err)
		}
		return await(t, p, run.ID, runs.Completed)
	}
	first := ask("repository-skill-1")
	sent := c.requests("lead")
	if strings.Contains(sent[0], body) || !strings.Contains(c.description("lead", platform.ToolLoadSkill), "Load a skill") {
		t.Fatalf("the skill was sent before it was loaded: %s", sent[0])
	}
	if last := sent[len(sent)-1]; !strings.Contains(last, body) || !strings.Contains(last, "It is a file of the repository") {
		t.Fatalf("the load answered %s", last)
	}
	if got := c.offered("lead"); !slices.Contains(got, platform.ToolFileList) {
		t.Fatalf("the skill's allowed-tools took tools away: %v", got)
	}
	second := ask("repository-skill-2")
	if got := carriedNames(t, second); !slices.Equal(got, []string{"repo:review"}) || second.Thread != first.Thread {
		t.Fatalf("the session went on with %v in %q after %q, which keeps %v", got, second.Thread, first.Thread, p.KeptSkillNames(tenant, first.Thread, "lead"))
	}
	if last := lastSent(t, c, "lead"); !strings.Contains(last, body) || !strings.Contains(last, "Repository guidance from") {
		t.Fatalf("the carried skill did not reach the repository's own layer: %s", last)
	}
}
