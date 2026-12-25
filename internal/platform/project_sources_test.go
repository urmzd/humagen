package platform_test

import (
	"errors"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/sourcelinks"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestProjectLinksShareCoordinatorAcrossSlackAndRepositories(t *testing.T) {
	p, ana := slackWorkspace(t)
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true, Identity: clients.Identity{Owners: []string{"acme"}}, Agents: []string{"*"}, DefaultAgent: "ops"},
		Token:  clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	for _, rule := range []sourcelinks.Rule{
		{ID: "chat", Provider: "slack", Attribute: "channel", Pattern: "C01TEAM"},
		{ID: "web", Provider: "github", Attribute: "repository", Pattern: "acme/web"},
		{ID: "api", Provider: "github", Attribute: "repository", Pattern: "acme/api"},
	} {
		rule.Project, rule.Mode = "Field", sourcelinks.Auto
		if _, err := p.SourceLinks.Put(tenant, rule); err != nil {
			t.Fatal(err)
		}
	}
	roots := map[string]bool{}
	for _, ref := range []*platform.ExternalRef{
		slackRef("C01TEAM", "1700000000.000100", ""),
		{Type: platform.RefGitHub, Client: "gh", Repo: "acme/web", Kind: "pull", Number: 7},
		{Type: platform.RefGitHub, Client: "gh", Repo: "acme/api", Kind: "issue", Number: 7},
	} {
		out, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("What changed?", ref))
		if err != nil {
			t.Fatal(err)
		}
		th, err := p.Threads.Get(tenant, out.Root)
		if err != nil || th.Project != "Field" || th.Session == nil || th.Session.Agent != platform.BuiltinEntry || roots[out.Root] {
			t.Fatalf("%+v: project %q session %+v runs %d: %v", ref, th.Project, th.Session, len(out.Posted.Runs), err)
		}
		if len(out.Posted.Runs) != 1 || out.Posted.Runs[0].Agent != platform.BuiltinEntry {
			t.Fatalf("%+v: expected one coordinator run, got %+v", ref, out.Posted.Runs)
		}
		roots[out.Root] = true
	}
}

func TestLinkedRepositoryFollowupUsesCurrentProject(t *testing.T) {
	p, r := githubSessionRoom(t)
	if _, err := p.SourceLinks.Put(tenant, sourcelinks.Rule{ID: "docs", Provider: "github", Attribute: "repository", Pattern: "acme/handbook", Project: "Vault", Mode: sourcelinks.Auto}); err != nil {
		t.Fatal(err)
	}
	ref := &platform.ExternalRef{Type: platform.RefGitHub, Repo: "acme/handbook", Kind: "pull", Number: 12}
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	first := mentionAt("linked-pr", "docs", "github://acme/handbook/pull/12", "octocat")
	r.raise(t, first)
	_, th := filedRun(t, p, r, first)
	if th.Project != "Vault" {
		t.Fatalf("filed in %s", th.Project)
	}
	out, err := p.SendMessages(t.Context(), ana, sayIn("@docs what changed?", ref))
	if err != nil || out.Root != th.ID || out.Created {
		t.Fatalf("root %q, want %q: %v", out.Root, th.ID, err)
	}
	if err := p.SourceLinks.Delete(tenant, "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SendMessages(t.Context(), ana, sayIn("@docs again?", ref)); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("after unlink: %v", err)
	}
}

func TestSlackSessionUsesLinkOnFirstMessage(t *testing.T) {
	p, machine := slackRoom(t, nil)
	for _, rule := range []sourcelinks.Rule{
		{ID: "team", Pattern: "C01TEAM", Project: "Field"},
		{ID: "renew", Pattern: "C01RENEW", Project: "Initech"},
		{ID: "restricted", Pattern: "C01PRIVATE", Project: "Globex"},
	} {
		rule.Provider, rule.Attribute, rule.Mode = "slack", "channel", sourcelinks.Auto
		if _, err := p.SourceLinks.Put(tenant, rule); err != nil {
			t.Fatal(err)
		}
	}
	input := func(channel string) platform.SessionInput {
		return withAudience(slackSession(channel, "1700000000.000100", "", "<@UAPP> what changed?"), platform.ChannelPublic)
	}
	for channel, project := range map[string]string{"C01TEAM": "Field", "C01RENEW": "Field", "C01OTHER": "slack-c01other"} {
		got, started, err := p.StartSurfaceSession(t.Context(), machine, input(channel))
		if err != nil || !started || got.Project != project {
			t.Fatalf("%s: project %q, want %q: %v", channel, got.Project, project, err)
		}
	}
	if _, started, err := p.StartSurfaceSession(t.Context(), machine, input("C01PRIVATE")); started || !errors.Is(err, projects.ErrForbidden) {
		t.Fatalf("restricted project: started %v, error %v", started, err)
	}
}
