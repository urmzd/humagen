package platform

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/guardtest"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// primarySlack is a primary sign-in platform with the embedded Slack app,
// where ana and bo linked their Slack accounts. Its runs work until the test
// ends them.
type primarySlack struct {
	*followupBench
	c       clients.Client
	machine auth.Principal
	anaID   string
	boID    string
}

func newPrimarySlack(t *testing.T) *primarySlack {
	t.Helper()
	const tenant, team = "acme", "T0TEAM"
	st := state.NewMemory()
	dir, err := people.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	b := &primarySlack{followupBench: &followupBench{ctx: t.Context(), tenantID: tenant}}
	var grants strings.Builder
	grants.WriteString("role viewer { allow read on * }\nrole operator extends viewer { allow write on runs }\n")
	for login, to := range map[string]*string{"ana": &b.anaID, "bo": &b.boID} {
		if *to, err = dir.SignIn(b.ctx, tenant, "https://issuer.test", login); err != nil {
			t.Fatal(err)
		}
		grants.WriteString("grant operator to subject \"" + *to + "\"\n")
	}
	pol, err := auth.ParsePolicy("test", grants.String())
	if err != nil {
		t.Fatal(err)
	}
	models := guardtest.Start(t)
	registry := NewProtectedChat(models.Guard, models.Scope(func(ctx context.Context) egressscope.Scope { return b.p.ModelEgressScope(ctx) }), slog.New(slog.DiscardHandler), nil)
	block, keys := models.Anthropic()
	registry.Declare(KindAnthropic, KindAnthropic, block, keys)
	b.p, err = New(Config{
		Workspace: t.TempDir(), RequirePrimaryPerson: true, Backends: Backends{Shared: st}, Policy: pol, ProtectedChat: registry,
		PreinstallBuiltins: true, TestBuiltinProvider: KindAnthropic, TestBuiltinModel: "claude-sonnet-5-5",
		Stops: func(_ context.Context, req runtime.StopRequest) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.stops = append(b.stops, req)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b.p.titling.Wait() // naming sends through the transport the guard's fake puts back
		_ = b.p.Close()
	})
	b.p.asked = nil
	if b.c, err = b.p.ApplySlackApp(b.ctx, tenant, "file", SlackApp{Team: team, Machine: SlackAppMachine(team)}); err != nil {
		t.Fatal(err)
	}
	b.machine = auth.Principal{Tenant: tenant, Subject: SlackAppMachine(team), Kind: auth.Machine, Scopes: []auth.Permission{auth.RunsRead, auth.RunsWrite}}.WithPolicy(pol)
	for id, subject := range map[string]string{"U0ANA": b.anaID, "U0BO": b.boID} {
		if _, err := b.p.Accounts.Link(tenant, accounts.Account{Surface: accounts.Slack, Team: team, ID: id, Subject: subject, At: b.p.now()}); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// asks posts a Slack message in the thread slackRootTS of channel, or an edit
// of it.
func (b *primarySlack) asks(user, channel, ts, text, edited string, aud *SurfaceAudience) (SessionView, error) {
	out, _, err := b.p.StartSurfaceSession(b.ctx, b.machine, SessionInput{Text: text, ActAs: &ActAs{Client: b.c.ID, User: user}, Surface: &SurfaceRef{
		Client: b.c.ID, Channel: channel, TS: slackRootTS, Message: ts, AppUser: "UAPP", Edited: edited, Audience: aud,
	}})
	if err == nil {
		b.thread = out.ID
	}
	return out, err
}

// A message that waited its turn, or was edited while it was answered, starts
// as whoever wrote it once the answer ends, in a direct message and in a
// channel alike. Someone who unlinked their account meanwhile starts nothing.
func TestAMessageThatWaitedStartsAsItsOwnPosterUnderPrimarySignIn(t *testing.T) {
	public := &SurfaceAudience{Type: ChannelPublic}
	working := func(t *testing.T, b *primarySlack) []runs.Run {
		t.Helper()
		return slices.DeleteFunc(b.turns(t), func(r runs.Run) bool { return r.Status.Terminal() })
	}
	ask := func(t *testing.T, b *primarySlack, user, channel, ts, text, edited string, aud *SurfaceAudience) SessionView {
		t.Helper()
		out, err := b.asks(user, channel, ts, text, edited, aud)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Run("queued in a channel, beside someone else's", func(t *testing.T) {
		b := newPrimarySlack(t)
		first := ask(t, b, "U0ANA", "C0TEAM", "", "<@UAPP> plan the lease renewal", "", public).Posted.Runs[0]
		if waits := ask(t, b, "U0ANA", "C0TEAM", "1700000000.000200", "<@UAPP> and the budget", "", public); len(waits.Posted.Runs) != 0 {
			t.Fatalf("a message sent while her own was answered started %+v", waits.Posted.Runs)
		}
		beside := ask(t, b, "U0BO", "C0TEAM", "1700000000.000300", "<@UAPP> who signs it?", "", public).Posted.Runs
		if len(beside) != 1 || beside[0].Actor.User != b.boID {
			t.Fatalf("someone else's message started %+v", beside)
		}
		b.end(t, first.ID)
		now := slices.DeleteFunc(working(t, b), func(r runs.Run) bool { return r.ID == beside[0].ID })
		if len(now) != 1 || now[0].Actor.User != b.anaID || !strings.Contains(now[0].Text, "budget") || !b.p.MayDeliverSlackDM(b.machine, now[0]) {
			t.Fatalf("after the first answer: %+v", now)
		}
	})
	for _, tc := range []struct {
		name, channel string
		aud           *SurfaceAudience
	}{{"a direct message", "D0ANA", nil}, {"a channel", "C0TEAM", public}} {
		t.Run("edited in "+tc.name, func(t *testing.T) {
			b := newPrimarySlack(t)
			first := ask(t, b, "U0ANA", tc.channel, "", "plan the lease renewal", "", tc.aud).Posted.Runs[0]
			ask(t, b, "U0ANA", tc.channel, "", "plan the contract renewal", "1700000000.000500", tc.aud)
			if stops := b.stopped(); len(stops) != 1 || stops[0].RunID != first.ID {
				t.Fatalf("the edit stopped %+v", stops)
			}
			b.end(t, first.ID)
			now := working(t, b)
			if len(now) != 1 || now[0].Actor.User != b.anaID || !strings.Contains(now[0].Text, "contract") || !b.p.MayDeliverSlackDM(b.machine, now[0]) {
				t.Fatalf("after the old answer ended: %+v", now)
			}
		})
	}
	t.Run("from someone who unlinked since", func(t *testing.T) {
		b := newPrimarySlack(t)
		first := ask(t, b, "U0ANA", "C0TEAM", "", "<@UAPP> plan the lease renewal", "", public).Posted.Runs[0]
		ask(t, b, "U0ANA", "C0TEAM", "1700000000.000200", "<@UAPP> and the budget", "", public)
		if err := b.p.Accounts.Unlink(b.tenantID, accounts.Slack, b.anaID); err != nil {
			t.Fatal(err)
		}
		b.end(t, first.ID)
		if now := working(t, b); len(now) != 0 {
			t.Fatalf("an unlinked person's message started %+v", now)
		}
	})
}

// A private channel's project is its members': whoever Slack reports in it
// joins with their first message, and nobody else reads it.
func TestAPrivateChannelsProjectIsItsMembers(t *testing.T) {
	b := newPrimarySlack(t)
	with := func(who ...string) *SurfaceAudience { return &SurfaceAudience{Type: ChannelPrivate, Members: who} }
	first, err := b.asks("U0ANA", "C0PLANS", "", "<@UAPP> plan the lease renewal", "", with("U0ANA"))
	if err != nil {
		t.Fatal(err)
	}
	ana, bo := b.p.byPolicy(b.tenantID, b.anaID), b.p.byPolicy(b.tenantID, b.boID)
	if !b.p.Seer(ana).Project(first.Project) || b.p.Seer(bo).Project(first.Project) {
		t.Fatal("a private channel's project is read by someone who is not in it, or not by who asked")
	}
	if _, err := b.asks("U0BO", "C0PLANS", "1700000000.000200", "<@UAPP> and the budget", "", with("U0ANA", "U0BO")); err != nil {
		t.Fatalf("someone who joined the channel: %v", err)
	}
	if !b.p.Seer(bo).Project(first.Project) || !b.p.SeesThread(bo, first.ID) {
		t.Fatal("someone who joined the channel cannot read its project")
	}
	if _, err := b.asks("U0ANA", "C0PLANS", "1700000000.000300", "<@UAPP> and the date", "", with("U0ANA")); err != nil {
		t.Fatal(err)
	}
	if b.p.Seer(bo).Project(first.Project) || b.p.SeesThread(bo, first.ID) {
		t.Fatal("someone who left the channel still reads it")
	}
}

// A private channel's people are kept when the session changes between being
// read and being written, as when it is named in the background: nobody's
// message is refused for it, and who left is read from what it holds now.
func TestAPrivateChannelsPeopleAreKeptWhenTheSessionChangesMeanwhile(t *testing.T) {
	b := newPrimarySlack(t)
	first, err := b.asks("U0ANA", "C0PLANS", "", "<@UAPP> plan the lease renewal", "", &SurfaceAudience{Type: ChannelPrivate, Members: []string{"U0ANA"}})
	if err != nil {
		t.Fatal(err)
	}
	b.p.titling.Wait()
	read, err := b.p.Threads.Get(b.tenantID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, renamed, err := b.p.Threads.Retitle(b.tenantID, first.ID, b.p.now(), func(threads.Thread) (string, string, bool) {
		return "Lease renewal plan", threads.TitleGenerated, true
	}); err != nil || !renamed {
		t.Fatalf("renamed %v: %v", renamed, err)
	}
	ana, bo := threads.Participant{Kind: threads.Person, Name: b.anaID}, threads.Participant{Kind: threads.Person, Name: b.boID}
	holdsBo := func() bool {
		t.Helper()
		th, err := b.p.Threads.Get(b.tenantID, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(th.Participants, func(pt threads.Participant) bool { return pt.Kind == bo.Kind && pt.Name == bo.Name })
	}
	if err := b.p.keepAudience(b.tenantID, read, []threads.Participant{ana, bo}, false); err != nil || !holdsBo() {
		t.Fatalf("someone who joined while the session was named: kept %v, %v", holdsBo(), err)
	}
	// read is older than Bo's joining. A third person makes it a write, so
	// this finds the change and sees that Bo is there to leave.
	cy := threads.Participant{Kind: threads.Person, Name: "cy"}
	if err := b.p.keepAudience(b.tenantID, read, []threads.Participant{ana, cy}, false); err != nil || holdsBo() {
		t.Fatalf("someone who left while the session was named: kept %v, %v", holdsBo(), err)
	}
}

// Slack may not say who is in a private channel. Whoever asks there joins,
// and nobody is taken out for not having asked last.
func TestAPrivateChannelWithNoMemberListTakesWhoAsks(t *testing.T) {
	b := newPrimarySlack(t)
	known := func(who string) *SurfaceAudience {
		return &SurfaceAudience{Type: ChannelPrivate, Members: []string{who}, Partial: true}
	}
	first, err := b.asks("U0ANA", "C0PLANS", "", "<@UAPP> plan the lease renewal", "", known("U0ANA"))
	if err != nil {
		t.Fatal(err)
	}
	ana, bo := b.p.byPolicy(b.tenantID, b.anaID), b.p.byPolicy(b.tenantID, b.boID)
	if b.p.Seer(bo).Project(first.Project) || b.p.SeesThread(bo, first.ID) {
		t.Fatal("someone who did not ask there reads it")
	}
	if _, err := b.asks("U0BO", "C0PLANS", "1700000000.000200", "<@UAPP> and the budget", "", known("U0BO")); err != nil {
		t.Fatalf("the second person to ask in the thread: %v", err)
	}
	for _, who := range []auth.Principal{ana, bo} {
		if !b.p.Seer(who).Project(first.Project) || !b.p.SeesThread(who, first.ID) {
			t.Fatalf("%s asked there and cannot read it", who.Subject)
		}
	}
	if aud, ok := b.p.SessionAudience(b.tenantID, first.ID); !ok || aud.Unmapped == 0 {
		t.Fatalf("knowledge is gated as if everyone there were known: %+v", aud)
	}
}

// Slack writes an agent asks for go where its project files: its own channel
// and, for the client's home, any channel nobody linked elsewhere.
func TestAChannelsProjectPostsOnlyInItsOwnChannel(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	c, err := p.Clients.Create("t", clients.Client{ID: "app", Name: "App", Surface: clients.Slack, Identity: clients.Identity{Team: "T01"}, Enabled: true, Agents: []string{"a"}, Slack: &clients.SlackOptions{Machine: "svc"}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	peer := &capabilityPeer{}
	station := &seat{client: c, peer: peer, verifier: capabilityVerifier{}}
	p.surfaces["slack"].seats = []*seat{station}
	project, err := p.PlaceProject("t", "app", projects.PlaceSlack, "C01")
	if err != nil {
		t.Fatal(err)
	}
	post := func(in, channel string) error {
		req := runtime.Request{Tenant: "t", RunID: "run", Definition: native.Revision{Spec: native.Spec{Name: "a"}}}
		p.admitting.Store(req.RunID, admitted{tenant: "t", place: Place{Project: in}})
		_, err := capabilityActor{p: p, st: station, req: req}.Actions()[0].Invoke(t.Context(), address.MustParse("slack://T01/"+channel), json.RawMessage(`{}`))
		return err
	}
	if err := post(project, "C01"); err != nil || peer.writes != 1 {
		t.Fatalf("a post in the project's own channel: %v", err)
	}
	if err := post(project, "C02"); !errors.Is(err, operations.ErrDenied) || peer.writes != 1 {
		t.Fatalf("a post in another channel: %v", err)
	}
	if err := post(projects.Root, "C02"); err != nil || peer.writes != 2 {
		t.Fatalf("the home's post in an unlinked channel: %v", err)
	}
}
