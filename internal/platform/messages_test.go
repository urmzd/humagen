package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// slackWorkspace is a platform that ships its agents, the entry agent among
// them, with a Slack client for team T0TEAM mapping U0ANA to ana.
func slackWorkspace(t *testing.T) (*platform.Platform, auth.Principal) {
	t.Helper()
	p := withEntry(t, platform.Config{})
	field(t, p)
	specialists(t, p)
	seePeople(t, p, auth.Principal{Subject: "ana"})
	in := slackClient("app", "A0APP", "T0TEAM", "*")
	in.Agents = []string{"*"}
	in.Slack.Machine, in.Slack.People = "svc-slack", map[string]string{"U0ANA": "ana"}
	in.Home = &clients.Home{Project: "Initech"}
	create(t, p, tenant, in)
	pol, err := auth.ParsePolicy("test", "role viewer { allow read on * }\nrole operator extends viewer { allow write on runs }\ngrant operator to subject \"ana\"\n")
	if err != nil {
		t.Fatal(err)
	}
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User}.WithPolicy(pol)
	return p, ana
}

func sayIn(text string, ref *platform.ExternalRef) platform.MessagesInput {
	return platform.MessagesInput{Messages: []platform.Message{{Role: "user", Content: platform.Content{{Type: "text", Text: text}}}}, Ref: ref}
}

func slackRef(channel, ts, thread string) *platform.ExternalRef {
	return &platform.ExternalRef{Type: platform.RefSlack, Client: "app", Team: "T0TEAM", Channel: channel, TS: ts, ThreadTS: thread}
}

func TestASlackDirectMessageIsAlwaysAnsweredInItsPlacesRoot(t *testing.T) {
	p, ana := slackWorkspace(t)
	out, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("howdy", slackRef("D0ANA", "1700000000.000100", "")))
	if err != nil {
		t.Fatalf("a direct message was refused: %v", err)
	}
	if !out.Created || out.Root == "" || !strings.HasPrefix(out.ID, out.Root+":") {
		t.Fatalf("message = %+v", out)
	}
	root, err := p.ReadSession(t.Context(), ana, out.Root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if root.Agent != platform.BuiltinEntry || root.Parent != "slack://T0TEAM/D0ANA/1700000000.000100" || root.Thread.Visibility != threads.Private {
		t.Fatalf("root = %s, %s, %s", root.Agent, root.Parent, root.Thread.Visibility)
	}
	if len(out.Posted.Runs) != 1 || out.Posted.Runs[0].Thread != out.Root {
		t.Fatalf("the direct message was answered by %+v, want one run in its root", out.Posted.Runs)
	}
	if strings.Contains(out.Posted.Reason, "No agent took it") {
		t.Fatalf("a person was told %q", out.Posted.Reason)
	}
}

func TestAReplyInTheSameThreadPicksTheRootUpAndPostsOnce(t *testing.T) {
	p, ana := slackWorkspace(t)
	first, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("why did the deploy fail?", slackRef("C01ANY", "1700000000.000100", "")))
	if err != nil {
		t.Fatal(err)
	}
	reply, err := p.SendMessages(t.Context(), ana, sayIn("and what did it cost?", slackRef("C01ANY", "1700000000.000200", "1700000000.000100")))
	if err != nil || reply.Created || reply.Root != first.Root {
		t.Fatalf("a reply in the thread = root %s (created %v), want %s: %v", reply.Root, reply.Created, first.Root, err)
	}
	again, err := p.SendMessages(t.Context(), ana, sayIn("and what did it cost?", slackRef("C01ANY", "1700000000.000200", "1700000000.000100")))
	if err != nil || !again.Posted.Repeated || again.ID != reply.ID {
		t.Fatalf("the same Slack message again = %+v, %v", again, err)
	}
}

func TestAMentionedAgentAnswersInThePlacesRootAndActivitySaysWhy(t *testing.T) {
	p, ana := slackWorkspace(t)
	out, err := p.SendSurfaceMessages(t.Context(), ana, platform.MessagesInput{Ref: slackRef("C01ANY", "1700000000.000100", ""), Messages: []platform.Message{{Role: "user", Content: platform.Content{
		{Type: "mention", Agent: "costs"},
		{Type: "text", Text: "what did it cost?"},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Posted.Runs) != 1 || out.Posted.Runs[0].Agent != platform.BuiltinEntry || out.Posted.Runs[0].Thread != out.Root || out.Posted.Runs[0].Picked != "" {
		t.Fatalf("runs = %+v", out.Posted.Runs)
	}
	root, err := p.ReadSession(t.Context(), ana, out.Root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if root.Agent != platform.BuiltinEntry || len(root.Children) != 0 {
		t.Fatalf("the root belongs to %q with children %+v, want the entry agent's and none", root.Agent, root.Children)
	}
	for _, m := range root.Messages {
		if m.Run == nil && m.Message == nil {
			t.Fatalf("the root shows a message that is neither a person's nor an answer: %+v", m)
		}
	}
	trace, err := p.MessageTrace(t.Context(), ana, out.ID)
	if err != nil || len(trace.Nodes) != 1 || trace.Nodes[0].Agent != platform.BuiltinEntry || trace.Nodes[0].Pick == nil || !slices.Equal(trace.Nodes[0].Pick.Agents, []string{"costs"}) {
		t.Fatalf("trace = %+v, %v", trace, err)
	}
}

func TestAPlaceElsewhereHasOneRootAndTheConsoleStartsANewOne(t *testing.T) {
	p, ana := slackWorkspace(t)
	pr := &platform.ExternalRef{Type: platform.RefGitHub, Repo: "acme/web", Kind: "pull", Number: 5}
	a, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("review the deploy change", pr))
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.SendMessages(t.Context(), ana, sayIn("and check the migration", pr))
	if err != nil || b.Root != a.Root || b.Created {
		t.Fatalf("a second message on the pull request = %s (created %v), want %s: %v", b.Root, b.Created, a.Root, err)
	}
	if root, _ := p.ReadSession(t.Context(), ana, a.Root, "", "", false); root.Parent != "github://acme/web/pull/5" {
		t.Fatalf("the pull request's root is at %q", root.Parent)
	}
	page := &platform.ExternalRef{Type: platform.RefURL, URL: "HTTPS://Example.com/Docs/#intro"}
	u, err := p.SendMessages(t.Context(), ana, sayIn("summarise this page", page))
	if err != nil {
		t.Fatal(err)
	}
	if root, _ := p.ReadSession(t.Context(), ana, u.Root, "", "", false); root.Parent != "https://example.com/Docs" || root.Thread.Visibility != threads.Private {
		t.Fatalf("the page's root = %q, %s", root.Parent, root.Thread.Visibility)
	}
	c1, err := p.SendMessages(t.Context(), ana, sayIn("why did the deploy fail?", nil))
	if err != nil {
		t.Fatal(err)
	}
	c2, err := p.SendMessages(t.Context(), ana, sayIn("why did the deploy fail?", nil))
	if err != nil || c1.Root == c2.Root || !c1.Created || !c2.Created {
		t.Fatalf("console messages share a root: %s, %s (%v)", c1.Root, c2.Root, err)
	}
	follow, err := p.SendMessagesUnder(t.Context(), ana, c1.ID, sayIn("and what did it cost?", nil))
	if err != nil || follow.Root != c1.Root {
		t.Fatalf("a follow-up under a message = %s, want %s: %v", follow.Root, c1.Root, err)
	}
}

func TestABatchPostsItsEarlierMessagesQuietly(t *testing.T) {
	p, ana := slackWorkspace(t)
	in := platform.MessagesInput{Ref: slackRef("C01ANY", "1700000000.000300", ""), Messages: []platform.Message{
		{Role: "user", Content: platform.Content{{Type: "text", Text: "the deploy failed at 2am"}}, Ref: slackRef("C01ANY", "1700000000.000100", "1700000000.000300")},
		{Role: "user", Content: platform.Content{{Type: "text", Text: "@ops why?"}}, Ref: slackRef("C01ANY", "1700000000.000300", "")},
	}}
	out, err := p.SendSurfaceMessages(t.Context(), ana, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Posted.Runs) != 1 || out.Posted.Runs[0].Agent != platform.BuiltinEntry {
		t.Fatalf("the batch started %+v", out.Posted.Runs)
	}
	root, _ := p.ReadSession(t.Context(), ana, out.Root, "", "", false)
	people := 0
	for _, m := range root.Messages {
		if m.Message != nil {
			people++
		}
	}
	if people != 2 {
		t.Fatalf("the root holds %d people's messages, want 2", people)
	}
}

func TestAMessagesRequestIsPeoplesMessagesFromAPlaceThatExists(t *testing.T) {
	p, ana := slackWorkspace(t)
	for name, in := range map[string]platform.MessagesInput{
		"an agent's message":       {Messages: []platform.Message{{Role: "assistant", Content: platform.Content{{Type: "text", Text: "hi"}}}}},
		"no messages":              {},
		"an image":                 {Messages: []platform.Message{{Role: "user", Content: platform.Content{{Type: "image"}}}}},
		"an unknown origin":        sayIn("hi", &platform.ExternalRef{Type: "fax"}),
		"a slack ref with no team": sayIn("hi", &platform.ExternalRef{Type: platform.RefSlack, Channel: "C01", TS: "1.2"}),
	} {
		if _, err := p.SendMessages(t.Context(), ana, in); !errors.Is(err, threads.ErrInvalid) {
			t.Errorf("%s = %v, want invalid", name, err)
		}
	}
	otherTeam := sayIn("hi", &platform.ExternalRef{Type: platform.RefSlack, Client: "app", Team: "T0OTHER", Channel: "C01", TS: "1.2"})
	if _, err := p.SendSurfaceMessages(t.Context(), ana, otherTeam); !errors.Is(err, threads.ErrInvalid) {
		t.Errorf("a surface's message through another team's client = %v, want invalid", err)
	}
}

func TestAPlaceNobodyAnswersIsRefusedSayingWhy(t *testing.T) {
	p := start(t, call.Limits{})
	empty := admin
	empty.Tenant = "initech"
	_, err := p.SendMessages(t.Context(), empty, sayIn("summarise this page", &platform.ExternalRef{Type: platform.RefURL, URL: "https://example.com/page"}))
	if !errors.Is(err, platform.ErrNoDefault) {
		t.Fatalf("a place in a workspace with no agents = %v", err)
	}
	out, err := p.SendMessages(t.Context(), admin, sayIn("@helper summarise this page", &platform.ExternalRef{Type: platform.RefURL, URL: "https://example.com/page"}))
	if err != nil || len(out.Posted.Runs) != 1 || out.Posted.Runs[0].Agent != "helper" {
		t.Fatalf("with a mention, the agent named answers: %+v, %v", out.Posted.Runs, err)
	}
}

func TestASlackMessagesRunsAnswerOnItsThreadThroughItsClient(t *testing.T) {
	p, ana := slackWorkspace(t)
	ref := slackRef("C01ANY", "1700000000.000100", "")
	ref.User = "U0ANA"
	out, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("@ops why did the deploy fail?", ref))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Posted.Runs) != 1 {
		t.Fatalf("runs = %+v", out.Posted.Runs)
	}
	r := out.Posted.Runs[0]
	tag := r.Tag()
	if r.Client != "app" || wire.ActorOf(tag).ID != "U0ANA" || wire.ActorOf(tag).User != "ana" || !strings.HasPrefix(tag.Channel, "slack://T0TEAM/C01ANY") || !strings.Contains(tag.Channel, "1700000000.000100") {
		t.Fatalf("run client %q, actor %+v, channel %q", r.Client, wire.ActorOf(tag), tag.Channel)
	}
	// Over the API a Slack thread the app has not posted in has no root,
	// and none is started: only a surface built into the server starts it.
	if api, err := p.SendMessages(t.Context(), ana, sayIn("@ops and the cost?", &platform.ExternalRef{Type: platform.RefSlack, Client: "app", Team: "T0TEAM", Channel: "C01OTHER", TS: "1700000000.000900", User: "U0SPOOF"})); !errors.Is(err, threads.ErrNotFound) || len(api.Posted.Runs) != 0 {
		t.Fatalf("an API message to a Slack thread with no root = %+v, %v; want not found", api, err)
	}
	console, err := p.SendMessages(t.Context(), ana, sayIn("@ops why did the deploy fail?", nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range console.Posted.Runs {
		if r.Client != "" || strings.HasPrefix(r.Tag().Channel, "slack://") || wire.ActorOf(r.Tag()).ID == "U0SPOOF" {
			t.Fatalf("a run started over the API answers on %q through %q as %+v", r.Tag().Channel, r.Client, wire.ActorOf(r.Tag()))
		}
	}
}

func TestASurfaceRunsApprovalIsAddressedOnlyToItsApprovers(t *testing.T) {
	f := &fakes{}
	cfg := f.config()
	cfg.Policy = operators(t, "ada")
	p := stage(t, &cast{continues: true,
		says:  map[string][][]sdktypes.Delta{"deployer": {writing("plan.md", "ship"), say("Written.")}},
		tools: map[string][]string{"deployer": {platform.ToolFileWrite}},
		shape: map[string]func(*wire.AgentSpec){"deployer": func(s *wire.AgentSpec) { s.Approvals = []string{platform.ToolFileWrite} }},
	}, cfg)
	in := slackClient("app", "A0APP", team, "deployer")
	in.Slack.Machine, in.Slack.People = "svc-slack", map[string]string{"U0HUMAN1": "ada", "U0OLU": "olu"}
	create(t, p, tenant, in)
	ada := auth.Principal{Subject: "ada", Tenant: tenant, Kind: auth.User}.WithPolicy(cfg.Policy)
	ref := &platform.ExternalRef{Type: platform.RefSlack, Client: "app", Team: team, Channel: "C01", TS: "1700000000.000100", User: "U0HUMAN1", Audience: &platform.SurfaceAudience{Type: platform.ChannelPublic}}
	if _, err := p.SendSurfaceMessages(t.Context(), ada, sayIn("@deployer go", ref)); err != nil {
		t.Fatal(err)
	}
	var run runs.Run
	within(t, "the mention parked on its approval", func() bool {
		r, ok := runOf(p, tenant, "deployer")
		run = r
		return ok && r.Status == runs.Parked && r.Question != nil
	})
	m := questionFor(t, p, run.ID)
	adaOp := auth.Principal{Subject: "ada", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Operator}}
	if sees(p, adaOp, m.ID) || !sees(p, olu, m.ID) {
		t.Fatalf("the approval is shown to ada %v (want false) and olu %v (want true)", sees(p, adaOp, m.ID), sees(p, olu, m.ID))
	}
}

func TestAGitHubMessagesRunsAnswerOnItsPullRequest(t *testing.T) {
	p, ana := slackWorkspace(t)
	create(t, p, tenant, platform.ClientInput{
		Client: clients.Client{ID: "gh", Name: "gh", Surface: clients.GitHub, Enabled: true, Identity: clients.Identity{Owners: []string{"acme"}}, DefaultAgent: "ops"},
		Token:  clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	})
	ref := &platform.ExternalRef{Type: platform.RefGitHub, Client: "gh", Repo: "acme/web", Kind: "pull", Number: 7, User: "ana-gh"}
	out, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("@ops why did the checks fail?", ref))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Posted.Runs) != 1 {
		t.Fatalf("runs = %+v", out.Posted.Runs)
	}
	tag := out.Posted.Runs[0].Tag()
	if tag.Channel != "github://acme/web/pull/7" || wire.ActorOf(tag).ID != "ana-gh" || out.Posted.Runs[0].Client != "gh" {
		t.Fatalf("run channel %q, actor %+v, client %q", tag.Channel, wire.ActorOf(tag), out.Posted.Runs[0].Client)
	}
}

func TestAReplyFromAnywhereUnderASlackRootAnswersInTheThread(t *testing.T) {
	p, ana := slackWorkspace(t)
	ref := slackRef("C01ANY", "1700000000.000100", "")
	ref.User = "U0ANA"
	first, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("@ops why did the deploy fail?", ref))
	if err != nil {
		t.Fatal(err)
	}
	// The first answer ends before the reply, which would otherwise wait
	// behind it as a follow-up.
	for _, r := range first.Posted.Runs {
		await(t, p, r.ID, runs.Completed)
	}
	reply, err := p.SendMessagesUnder(t.Context(), ana, first.Root, sayIn("@ops and what did it cost?", nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.Posted.Runs) != 1 {
		t.Fatalf("runs = %+v", reply.Posted.Runs)
	}
	tag := reply.Posted.Runs[0].Tag()
	if !strings.HasPrefix(tag.Channel, "slack://T0TEAM/C01ANY") || reply.Posted.Runs[0].Client != "app" || wire.ActorOf(tag).User != "ana" {
		t.Fatalf("a console reply answers on %q through %q as %+v", tag.Channel, reply.Posted.Runs[0].Client, wire.ActorOf(tag))
	}
}

// legacyPullSession records the session of acme/handbook#12 as it was opened
// before sessions were keyed by project: at the place's unlabelled key,
// owned by docs, filed in Launch, read by ana.
func legacyPullSession(t *testing.T, p *platform.Platform) threads.Thread {
	t.Helper()
	place := "github://acme/handbook/pull/12"
	rec, err := p.Sessions.Open(t.Context(), tenant, session.Open{Parent: place, Agent: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	sf := threads.Surface{Client: "gh", Channel: "acme/handbook", TS: "pull/12"}
	th, err := p.Threads.Create(tenant, threads.Thread{ID: rec.ID, Project: "Launch", Channel: "general", Visibility: threads.Private, Default: "docs", Agents: []string{"docs"}, Surface: &sf,
		Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", At: time.Now()}},
		Session:      &threads.SessionIdentity{Agent: "docs", Parent: place}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// A message through the API that names a pull request goes to its session,
// keyed by the project its GitHub client files it in, for someone who reads
// it, and is not found for anyone else. A session from before that keying
// is posted to only while no keyed one was opened on its surface; once a
// mention opens one, the API posts there.
func TestTheAPIPostsIntoAPullRequestsSessionInItsClientsHome(t *testing.T) {
	ref := &platform.ExternalRef{Type: platform.RefGitHub, Repo: "acme/handbook", Kind: "pull", Number: 12}
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	vic := auth.Principal{Subject: "vic", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
	pull := "github://acme/handbook/pull/12"

	t.Run("keyed", func(t *testing.T) {
		p, r := githubSessionRoom(t)
		r.raise(t, mentionAt("gh-pr-1", "docs", pull+"?head_sha="+strings.Repeat("a", 40), "octocat"))
		_, th := filedRun(t, p, r, mentionAt("gh-pr-1", "docs", pull+"?head_sha="+strings.Repeat("a", 40), "octocat"))
		if th.Session.Label != "home:github-acme-handbook" {
			t.Fatalf("the mention's session is labelled %q", th.Session.Label)
		}
		out, err := p.SendMessages(t.Context(), ana, sayIn("@docs and the follow-up?", ref))
		if err != nil || out.Root != th.ID || out.Created {
			t.Fatalf("ana's message on the pull request: root %q created %v, %v; want %s", out.Root, out.Created, err, th.ID)
		}
		if out, err := p.SendMessages(t.Context(), vic, sayIn("@docs anything?", ref)); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("vic's message on the pull request: root %q, %v; want not found", out.Root, err)
		}
	})
	t.Run("from before the keying", func(t *testing.T) {
		p, r := githubSessionRoom(t)
		legacy := legacyPullSession(t, p)
		out, err := p.SendMessages(t.Context(), ana, sayIn("@docs where are we?", ref))
		if err != nil || out.Root != legacy.ID {
			t.Fatalf("with only the unlabelled session: root %q, %v; want %s", out.Root, err, legacy.ID)
		}
		first := mentionAt("gh-pr-1", "docs", pull+"?head_sha="+strings.Repeat("a", 40), "octocat")
		r.raise(t, first)
		_, th := filedRun(t, p, r, first)
		if th.ID == legacy.ID {
			t.Fatal("the mention continued the unlabelled session")
		}
		if out, err := p.SendMessages(t.Context(), ana, sayIn("@docs and now?", ref)); err != nil || out.Root != th.ID {
			t.Fatalf("once a keyed session is open: root %q, %v; want %s", out.Root, err, th.ID)
		}
		// The client files in another project now, where no mention has
		// opened a session yet: the earlier roots are not posted to.
		if _, err := p.CreateProject(t.Context(), tenant, ada, platform.ProjectInput{Name: "Field"}); err != nil && !errors.Is(err, projects.ErrExists) {
			t.Fatal(err)
		}
		c, err := p.Clients.Get(tenant, "gh")
		if err != nil {
			t.Fatal(err)
		}
		c.Home = &clients.Home{Project: "Field"}
		if _, err := p.UpdateClient(t.Context(), tenant, "gh", "test", platform.ClientInput{Client: c}); err != nil {
			t.Fatal(err)
		}
		if out, err := p.SendMessages(t.Context(), ana, sayIn("@docs and here?", ref)); !errors.Is(err, threads.ErrNotFound) {
			t.Fatalf("with no session in the client's home now: root %q, %v; want not found", out.Root, err)
		}
	})
}
