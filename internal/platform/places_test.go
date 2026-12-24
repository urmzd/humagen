package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/sourcelinks"
	"github.com/urmzd/humagen/pkg/threads"
)

func archiveProject(t *testing.T, p *platform.Platform, tenant, name string) {
	t.Helper()
	pr, err := p.Projects.Get(tenant, name)
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err := p.UpdateProject(t.Context(), tenant, name, ada, platform.ProjectUpdate{Version: pr.Version, Title: pr.Title, Archived: &yes}); err != nil {
		t.Fatal(err)
	}
}

// filedInHome archives the project of a client's Slack channel or repository,
// so what starts there goes to the client's home, wherever that is then.
func filedInHome(t *testing.T, p *platform.Platform, tenant, client, provider, id string) {
	t.Helper()
	name, err := p.PlaceProject(tenant, client, provider, id)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := p.Projects.Get(tenant, name)
	if err != nil {
		t.Fatal(err)
	}
	archiveProject(t, p, tenant, name)
	if above, err := p.Projects.Get(tenant, pr.Parent); err == nil && above.MadeFor != nil {
		archiveProject(t, p, tenant, above.Name)
	}
}

// A Slack channel nobody linked keeps its conversations in a project of its
// own, found again by the next message there whatever the channel is called
// by then. Linked to another project, it files there from then on; unlinked,
// it goes back to its own.
func TestASlackChannelHasAProjectUntilItIsLinkedElsewhere(t *testing.T) {
	p, machine := slackRoom(t, nil)
	ask := func(ts, name string) platform.SessionView {
		t.Helper()
		in := withAudience(slackSession("C09NEWS", ts, "", "<@UAPP> what changed?"), platform.ChannelPublic)
		in.Surface.ChannelName = name
		got, started, err := p.StartSurfaceSession(t.Context(), machine, in)
		if err != nil || !started {
			t.Fatalf("a first message there: started %v, %v", started, err)
		}
		return got
	}
	first := ask("1700000000.000100", "news")
	made, err := p.Projects.Get(tenant, first.Project)
	if err != nil || made.Name != "slack-news" || made.Title != "#news" || made.Parent != "Initech" || made.MadeFor == nil || made.MadeFor.ID != "T0TEAM/C09NEWS" {
		t.Fatalf("the channel's project = %+v, %v", made, err)
	}
	if made.CreatedBy != "svc-slack" {
		t.Fatalf("it says %q made it", made.CreatedBy)
	}
	if again := ask("1700000000.000200", "headlines"); again.Project != made.Name || again.ID == first.ID {
		t.Fatalf("the next thread is in %q", again.Project)
	}
	if renamed, _ := p.Projects.Get(tenant, made.Name); renamed.Title != "#headlines" {
		t.Fatalf("a renamed channel's project is titled %q", renamed.Title)
	}
	rule := sourcelinks.Rule{ID: "news", Provider: "slack", Attribute: "channel", Pattern: "C09NEWS", Project: "Field", Mode: sourcelinks.Auto}
	if _, err := p.SourceLinks.Put(tenant, rule); err != nil {
		t.Fatal(err)
	}
	if linked := ask("1700000000.000300", "headlines"); linked.Project != "Field" {
		t.Fatalf("a linked channel's thread is in %q", linked.Project)
	}
	if err := p.SourceLinks.Delete(tenant, rule.ID); err != nil {
		t.Fatal(err)
	}
	if back := ask("1700000000.000400", "headlines"); back.Project != made.Name {
		t.Fatalf("an unlinked channel's thread is in %q", back.Project)
	}
	archiveProject(t, p, tenant, made.Name)
	if home := ask("1700000000.000500", "headlines"); home.Project != "Initech" {
		t.Fatalf("with its project archived, the channel's thread is in %q", home.Project)
	}
}

// A message that may start nothing makes no project.
func TestARefusedMessageMakesNoProject(t *testing.T) {
	p, machine := slackRoom(t, nil)
	before := len(p.Projects.List(tenant))
	in := withAudience(slackSession("C09NEWS", "1700000000.000100", "", "<@UAPP> what changed?"), platform.ChannelPublic)
	in.ActAs.User = "U0VIC"
	if _, _, err := p.StartSurfaceSession(t.Context(), machine, in); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("someone who may start no run: %v", err)
	}
	if after := p.Projects.List(tenant); len(after) != before {
		t.Fatalf("it made a project: %+v", after)
	}
}

// A channel's project is made under one that holds only its members only for
// those of them who ask there: being in the channel opens nothing above it.
func TestAChannelUnderAMembersProjectTakesOnlyItsMembers(t *testing.T) {
	p, machine := slackRoom(t, func(in *platform.ClientInput) { in.Home = &clients.Home{Project: "Globex"} })
	in := withAudience(slackSession("C09NEWS", "1700000000.000100", "", "<@UAPP> what changed?"), platform.ChannelPublic)
	if _, started, err := p.StartSurfaceSession(t.Context(), machine, in); started || !errors.Is(err, projects.ErrForbidden) && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("someone outside the project above: started %v, %v", started, err)
	}
	if made, ok := p.Projects.MadeFor(tenant, projects.PlaceSlack, "T0TEAM/C09NEWS"); ok {
		t.Fatalf("a refused message made %+v", made)
	}
	above, err := p.Projects.Get(tenant, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Projects.Update(tenant, "Globex", above.Version, ada, time.Now(), func(pr *projects.Project) error {
		pr.Members = append(pr.Members, projects.Entry{Who: "ana", Role: projects.Member})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, started, err := p.StartSurfaceSession(t.Context(), machine, in)
	if err != nil || !started || got.Project != "slack-c09news" {
		t.Fatalf("a member of the project above: started %v in %q, %v", started, got.Project, err)
	}
	if made, _ := p.Projects.Get(tenant, got.Project); !slices.Equal(made.Members, []projects.Entry{{Who: projects.Everyone, Role: projects.Viewer}, {Who: "ana", Role: projects.Member}}) {
		t.Fatalf("the channel's project is open to %+v", made.Members)
	}
}

// Two repositories have two projects, whose sessions are theirs alone, and
// each person who asks on one is who its session is for.
func TestEachRepositoryHasItsOwnProject(t *testing.T) {
	p, r := githubSessionRoom(t)
	filed := map[string]string{}
	for _, repo := range []string{"acme/handbook", "acme/site"} {
		tag := mentionAt("gh-"+repo, "docs", "github://"+repo+"/pull/12", "octocat")
		tag.Data = event.MessagePosted{Request: event.Request{Text: "what changed?", Actor: event.Actor{ID: "octocat"}, Mentions: []string{"docs"}, Context: map[string]string{
			"github_event": "issue_comment", "github_owner": "acme", "github_repo": strings.TrimPrefix(repo, "acme/"), "github_number": "12", "github_kind": "pull", "github_sender": "octocat",
		}}}
		r.raise(t, tag)
		_, th := filedRun(t, p, r, tag)
		filed[repo] = th.Project
		pr, err := p.Projects.Get(tenant, th.Project)
		if err != nil || pr.Title != repo || pr.Parent != "Launch" || pr.CreatedBy != "client:gh" || th.Visibility != threads.Private {
			t.Fatalf("%s's project = %+v, %v", repo, pr, err)
		}
	}
	if filed["acme/handbook"] != "github-acme-handbook" || filed["acme/site"] != "github-acme-site" {
		t.Fatalf("filed at %v", filed)
	}
}

// Under primary sign-in a GitHub login acts for nobody, and what it asks in a
// repository someone linked still starts there only for a person the project
// lets file: the one who linked that login.
func TestALinkedRepositoryTakesOnlyWhoMayFileThereUnderPrimarySignIn(t *testing.T) {
	f := &fakes{}
	p, _ := guardedStage(t, f)
	create(t, p, tenant, homedClient(nil))
	seedPull815(t, f)
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: "ada"}, platform.ProjectInput{Name: "vault"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SourceLinks.Put(tenant, sourcelinks.Rule{ID: "site", Provider: "github", Attribute: "repository", Pattern: "acme/site", Project: "vault", Mode: sourcelinks.Auto}); err != nil {
		t.Fatal(err)
	}
	open := func(to string) {
		t.Helper()
		vault, err := p.Projects.Get(tenant, "vault")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Projects.Update(tenant, "vault", vault.Version, projects.Writer{By: "ada"}, time.Now(), func(pr *projects.Project) error {
			pr.Members = []projects.Entry{{Who: "ada", Role: projects.Owner}, {Who: to, Role: projects.Member}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	asked := func(delivery string) string {
		t.Helper()
		return runtime.RunID(tenant, githubMention(t, p, delivery, 815, "octocat", "@humagen review please, "+delivery))
	}
	open("bob")
	refused := asked("closed")
	open(projects.Everyone)
	if run := awaitEnded(t, p, asked("open")); run.Project != "vault" {
		t.Fatalf("someone who may file in the linked project is filed in %q", run.Project)
	}
	if run, err := p.Runs.Get(tenant, refused); !errors.Is(err, runs.ErrNotFound) {
		t.Fatalf("someone it was closed to started %q, %v", run.Project, err)
	}
}

// A copy of a channel's project is a project of its own: the channel keeps
// the one it has.
func TestACopyOfAChannelsProjectIsMadeForNoPlace(t *testing.T) {
	p, machine := slackRoom(t, nil)
	in := withAudience(slackSession("C09NEWS", "1700000000.000100", "", "<@UAPP> what changed?"), platform.ChannelPublic)
	first, _, err := p.StartSurfaceSession(t.Context(), machine, in)
	if err != nil {
		t.Fatal(err)
	}
	above, err := p.Projects.Get(tenant, first.Project)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Projects.Update(tenant, above.Name, above.Version, govern, time.Now(), func(pr *projects.Project) error {
		pr.Members = append(pr.Members, projects.Entry{Who: operator.Subject, Role: projects.Owner})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	who := operator
	who.Scopes = append(slices.Clone(who.Scopes), auth.ProjectsWrite, auth.AgentsWrite, auth.AgentsRead, auth.ProjectsRead)
	if op, err := p.ForkProject(t.Context(), who, first.Project, platform.ProjectForkInput{Name: "Copy"}); err != nil || op.State != "ready" {
		t.Fatalf("the copy: %+v, %v", op, err)
	}
	if copied, err := p.Projects.Get(tenant, "Copy"); err != nil || copied.MadeFor != nil {
		t.Fatalf("the copy = %+v, %v", copied, err)
	}
	if made, ok := p.Projects.MadeFor(tenant, projects.PlaceSlack, "T0TEAM/C09NEWS"); !ok || made.Name != first.Project {
		t.Fatalf("the channel's project is %q", made.Name)
	}
}
