package platform_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// personalOf is a person's Personal project, "" when nobody has made it: it
// reads, where PersonalProject would make one.
func personalOf(p *platform.Platform, subject string) string {
	for _, pr := range p.Projects.List(tenant) {
		if pr.PersonalOwner == subject {
			return pr.Name
		}
	}
	return ""
}

func readsAs(subject string) auth.Principal {
	return auth.Principal{Subject: subject, Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}}
}

// Every direct message to the app is filed in its sender's Personal project,
// private to them, whichever way the app posts it and whatever the client's
// home is. The client here is homed in Initech.
func TestEveryDirectMessageIsFiledInItsSendersPersonalProject(t *testing.T) {
	const ts = "1700000000.000100"
	for name, send := range map[string]func(t *testing.T) (*platform.Platform, threads.Thread, runs.Run){
		"as a session": func(t *testing.T) (*platform.Platform, threads.Thread, runs.Run) {
			p, machine := slackRoom(t, nil)
			v, started, err := p.StartSurfaceSession(t.Context(), machine, slackSession("D0ANA", ts, "", "what changed?"))
			if err != nil || !started {
				t.Fatalf("a direct message = %v, started %v", err, started)
			}
			return p, storedThread(t, p, v.ID), v.Posted.Runs[0]
		},
		"as a conversation": func(t *testing.T) (*platform.Platform, threads.Thread, runs.Run) {
			p, machine := slackRoom(t, nil)
			got, err := p.StartThread(t.Context(), machine, fromSlack("D0ANA", ts, "", "what changed?"))
			if err != nil || len(got.Runs) != 1 {
				t.Fatalf("a direct message started %+v, %v", got.Runs, err)
			}
			return p, storedThread(t, p, got.Thread.ID), got.Runs[0]
		},
		"from a surface built into the server": func(t *testing.T) (*platform.Platform, threads.Thread, runs.Run) {
			p, ana := slackWorkspace(t)
			out, err := p.SendSurfaceMessages(t.Context(), ana, sayIn("what changed?", slackRef("D0ANA", ts, "")))
			if err != nil || len(out.Posted.Runs) != 1 {
				t.Fatalf("a direct message started %+v, %v", out.Posted.Runs, err)
			}
			return p, storedThread(t, p, out.Root), out.Posted.Runs[0]
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, th, run := send(t)
			own := personalOf(p, "ana")
			if own == "" || th.Project != own || th.Channel != projects.General || th.Visibility != threads.Private || th.CreatedBy != "ana" {
				t.Fatalf("filed at %q #%s, %s, by %s; want ana's Personal project %q", th.Project, th.Channel, th.Visibility, th.CreatedBy, own)
			}
			if done := settle(t, p, run.ID); done.Project != own {
				t.Fatalf("its run is filed in %q, want %q", done.Project, own)
			}
			if !p.SeesThread(readsAs("ana"), th.ID) || p.SeesThread(readsAs("vic"), th.ID) || p.SeesThread(operator, th.ID) {
				t.Fatal("a direct message is not read by its sender alone")
			}
		})
	}
}

func storedThread(t *testing.T, p *platform.Platform, id string) threads.Thread {
	t.Helper()
	th, err := p.Threads.Get(tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// The same holds for a direct message a client's in-process connector
// raises from Slack's webhook. A mention in a channel still files in the
// client's home, and someone the team maps to nobody is given no project.
func TestAWebhooksDirectMessageIsFiledInItsSendersPersonalProject(t *testing.T) {
	f := &fakes{}
	cfg := f.config()
	cfg.Policy = operators(t, "ada")
	p := stage(t, &cast{says: map[string][][]sdktypes.Delta{"docs": {say("One."), say("Two."), say("Three.")}}}, cfg)
	if _, err := p.CreateProject(t.Context(), tenant, ada, platform.ProjectInput{Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	in := slackClient("docs-app", "A0DOCS", team, "docs")
	in.Slack.People = map[string]string{"U0HUMAN1": "ada", "U0EVE": "eve"}
	in.Home = &clients.Home{Project: "Launch"}
	create(t, p, tenant, in)
	ingress := p.IngressHandler()
	deliver := func(event, inner string) {
		t.Helper()
		body := `{"type":"event_callback","api_app_id":"A0DOCS","team_id":"` + team + `","event_id":"` + event + `","event":` + inner + `}`
		if code := signedSlack(ingress, "secret-docs-app", body); code != http.StatusOK {
			t.Fatalf("%s answered %d", event, code)
		}
	}
	// Nobody the team knows, and someone it maps who may start no run.
	deliver("Ev1", `{"type":"message","channel_type":"im","user":"U0STRANGER","text":"hello from nobody","ts":"1700000000.000100","channel":"D09"}`)
	deliver("Ev2", `{"type":"message","channel_type":"im","user":"U0EVE","text":"hello from eve","ts":"1700000000.000200","channel":"D08"}`)
	deliver("Ev3", `{"type":"message","channel_type":"im","user":"U0HUMAN1","text":"first question","ts":"1700000000.000300","channel":"D01"}`)
	deliver("Ev4", `{"type":"message","channel_type":"im","user":"U0HUMAN1","text":"a reply","ts":"1700000000.000400","thread_ts":"1700000000.000300","channel":"D01"}`)
	deliver("Ev5", `{"type":"app_mention","user":"U0HUMAN1","text":"<@U08BOTID> in public","ts":"1700000000.000500","channel":"C09"}`)
	first, reply, mention := runWith(t, p, "first question", "D01"), runWith(t, p, "a reply", "D01"), runWith(t, p, "in public", "C09")
	own := personalOf(p, "ada")
	if own == "" || first.Project != own || first.Channel != projects.General || reply.Project != own {
		t.Fatalf("direct messages are filed at %q #%s and %q, want ada's Personal project %q", first.Project, first.Channel, reply.Project, own)
	}
	if p.Seer(readsAs("bob")).Run(first) || !p.Seer(readsAs("ada")).Run(first) || !p.Seer(readsAs("bob")).Run(mention) {
		t.Fatal("a direct message is read by its sender alone, and a mention in a channel by whoever reads its project")
	}
	if mention.Project != "slack-c09" {
		t.Fatalf("a mention in an unbound channel is filed at %q, want the channel's own project", mention.Project)
	}
	if n := p.Projects.Tree(tenant).Personal(); n != 1 {
		t.Fatalf("%d personal projects, want ada's alone: a refused message makes none", n)
	}
	for _, r := range p.Runs.List(tenant, 50) {
		if r.Channel == "D08" || r.Channel == "D09" || r.Actor.User == "eve" {
			t.Fatalf("a refused direct message started %+v", r)
		}
		settle(t, p, r.ID)
	}
}

// Someone who may not start a run is refused before a project is made for
// them, and a message that cannot be filed in its sender's own project is
// refused rather than filed in the client's home.
func TestADirectMessageThatIsNotTakenIsFiledNowhere(t *testing.T) {
	p, machine := slackRoom(t, nil)
	const ts = "1700000000.000100"
	session, thread := slackSession("D0VIC", ts, "", "hello"), fromSlack("D0VIC", ts, "", "hello")
	session.ActAs.User, thread.ActAs.User = "U0VIC", "U0VIC"
	if _, _, err := p.StartSurfaceSession(t.Context(), machine, session); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("a session for someone who may start no run = %v", err)
	}
	if _, err := p.StartThread(t.Context(), machine, thread); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("a conversation for someone who may start no run = %v", err)
	}
	if _, err := p.SendSurfaceMessages(t.Context(), machine, sayIn("hello", slackRef("D0VIC", ts, ""))); err == nil {
		t.Fatal("a direct message from no person was taken")
	}
	if n := p.Projects.Tree(tenant).Personal(); n != 0 {
		t.Fatalf("refused messages made %d personal projects", n)
	}
	if _, found, err := p.Threads.BySurface(tenant, threads.Surface{Client: "app", Channel: "D0VIC", TS: ts}); found || err != nil {
		t.Fatalf("a refused message is kept: %v, %v", found, err)
	}
}

// The app's machine reads the direct message it hosts, so its answer can be
// shown there, and nothing else in anyone's Personal project: not the
// project, not a conversation started in the console, and not a direct
// message another app hosts. No other machine reads it at all.
func TestTheAppReadsOnlyTheDirectMessageItHosts(t *testing.T) {
	p, machine := slackRoom(t, nil)
	other := slackClient("second", "A0SECOND", "T0TEAM", "helper")
	other.Agents = []string{clients.AnyAgent}
	other.Slack.Machine, other.Slack.People = "svc-second", map[string]string{"U0ANA": "ana"}
	create(t, p, tenant, other)
	second := auth.Principal{Subject: "svc-second", Tenant: tenant, Kind: auth.Machine, Scopes: []auth.Permission{auth.RunsRead, auth.RunsWrite}}.WithPolicy(machine.Policy())

	const ts = "1700000000.000100"
	v, _, err := p.StartSurfaceSession(t.Context(), machine, slackSession("D0ANA", ts, "", "what changed?"))
	if err != nil {
		t.Fatal(err)
	}
	run := settle(t, p, v.Posted.Runs[0].ID)
	own := personalOf(p, "ana")
	if !p.SeesThread(machine, v.ID) || !p.SeesSession(machine, v.ID) || !p.Seer(machine).Run(run) {
		t.Fatal("the app's machine cannot read the direct message it hosts")
	}
	if ok, err := p.BridgeDeliveryAllowed(t.Context(), machine, "app", "D0ANA", ts, run.ID); err != nil || !ok {
		t.Fatalf("the answer may not be posted where it was asked: %v, %v", ok, err)
	}
	if p.SeesThread(second, v.ID) || p.Seer(second).Run(run) {
		t.Fatal("another app's machine reads the direct message")
	}
	if p.Seer(machine).Project(own) {
		t.Fatal("the app's machine reads the Personal project itself")
	}
	ana := auth.Principal{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Operator}}.WithPolicy(machine.Policy())
	console, err := p.StartThread(t.Context(), ana, platform.ThreadInput{Project: own, Visibility: threads.Private, Agents: []string{"lead"}, Text: "@lead keep this between us"})
	if err != nil || len(console.Runs) != 1 {
		t.Fatalf("a console conversation in the Personal project = %+v, %v", console.Runs, err)
	}
	private := settle(t, p, console.Runs[0].ID)
	if p.SeesThread(machine, console.Thread.ID) || p.Seer(machine).Run(private) {
		t.Fatal("the app's machine reads a console conversation in the Personal project")
	}
	if ok, err := p.BridgeDeliveryAllowed(t.Context(), machine, "app", "D0ANA", ts, private.ID); ok || err == nil {
		t.Fatalf("a console conversation is delivered to the direct message: %v, %v", ok, err)
	}
}

// A direct message is one by its channel's id: a report that it is a private
// channel with more people in it adds nobody, when it starts or later.
func TestAReportedAudienceAddsNobodyToADirectMessage(t *testing.T) {
	p, machine := slackRoom(t, nil)
	const ts = "1700000000.000100"
	for _, in := range []platform.SessionInput{
		withAudience(slackSession("D0ANA", ts, "", "what changed?"), platform.ChannelPublic),
		withAudience(slackSession("D0ANA", ts, "1700000000.000200", "and now?"), platform.ChannelPrivate, "U0ANA", "U0VIC"),
	} {
		v, _, err := p.StartSurfaceSession(t.Context(), machine, in)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range v.Posted.Runs {
			settle(t, p, r.ID)
		}
		th := storedThread(t, p, v.ID)
		people := slices.DeleteFunc(slices.Clone(th.Participants), func(pt threads.Participant) bool { return pt.Kind != threads.Person })
		if th.Visibility != threads.Private || len(people) != 1 || people[0].Name != "ana" || p.SeesSession(readsAs("vic"), v.ID) {
			t.Fatalf("a direct message is %s, with %+v", th.Visibility, people)
		}
		if a, ok := p.SessionAudience(tenant, v.ID); !ok || a.Kind != "direct" || !slices.Equal(a.Members, []string{"ana"}) {
			t.Fatalf("its audience is %+v", a)
		}
	}
}

// A direct message filed in the client's home before this one rule keeps its
// place: a reply lands there, and the next message that starts a thread is
// filed in the Personal project.
func TestAnOlderDirectMessageKeepsItsPlace(t *testing.T) {
	p, machine := slackRoom(t, nil)
	const old, next = "1700000000.000100", "1700000000.000900"
	before, err := p.Threads.Create(tenant, threads.Thread{
		ID: "th-00112233445566bb", Project: "Initech", Channel: projects.General, Visibility: threads.Private, CreatedBy: "ana", Title: "Before",
		Participants: []threads.Participant{{Kind: threads.Person, Name: "ana", Owner: true}},
		Surface:      &threads.Surface{Client: "app", Channel: "D0ANA", TS: old},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := p.StartThread(t.Context(), machine, fromSlack("D0ANA", old, "1700000000.000200", "and now?"))
	if err != nil || reply.Thread.ID != before.ID || reply.Thread.Project != "Initech" || !p.SeesThread(machine, before.ID) {
		t.Fatalf("a reply is in %s at %q, %v", reply.Thread.ID, reply.Thread.Project, err)
	}
	started, err := p.StartThread(t.Context(), machine, fromSlack("D0ANA", next, "", "something new"))
	if err != nil || started.Thread.Project != personalOf(p, "ana") {
		t.Fatalf("a new direct message is filed at %q, %v", started.Thread.Project, err)
	}
	for _, r := range slices.Concat(reply.Runs, started.Runs) {
		settle(t, p, r.ID)
	}
}
