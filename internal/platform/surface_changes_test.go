package platform

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

const slackRootTS = "1700000000.000100"

// slackBench is a followup bench with the Slack client "app", whose runs work
// until the test ends them.
type slackBench struct {
	*followupBench
	machine auth.Principal
}

func newSlackBench(t *testing.T) *slackBench {
	t.Helper()
	b := &slackBench{followupBench: newFollowupBench(t, followupModel("queue"))}
	if _, err := b.p.CreateClient(b.ctx, b.tenantID, "test", ClientInput{
		Client: clients.Client{
			ID: "app", Name: "app", Surface: clients.Slack, Enabled: true, DefaultAgent: "helper", Agents: []string{clients.AnyAgent},
			Identity: clients.Identity{AppID: "A0app", Team: "T0TEAM"},
			Slack:    &clients.SlackOptions{Sessions: true, Machine: "svc-slack", People: map[string]string{"U0ANA": "ana", "U0BO": "bo"}},
			Home:     &clients.Home{Project: "Field"},
		},
		Token: clients.SecretInput{Value: "token-app"}, SigningSecret: clients.SecretInput{Value: "secret-app"},
	}); err != nil {
		t.Fatal(err)
	}
	pol, err := auth.ParsePolicy("test", "role viewer { allow read on * }\nrole operator extends viewer { allow write on runs }\ngrant operator to subject \"ana\"\ngrant operator to subject \"bo\"\n")
	if err != nil {
		t.Fatal(err)
	}
	b.machine = auth.Principal{Subject: "svc-slack", Tenant: b.tenantID, Kind: auth.Machine, Scopes: []auth.Permission{auth.RunsRead, auth.RunsWrite}}.WithPolicy(pol)
	return b
}

// says posts a Slack message as user, or an edit of it.
func (b *slackBench) says(user, ts, text, edited string, postOnly bool) (SessionView, error) {
	in := SessionInput{Text: text, PostOnly: postOnly, ActAs: &ActAs{Client: "app", User: user}, Surface: &SurfaceRef{
		Client: "app", Channel: "C0TEAM", TS: slackRootTS, Message: ts, AppUser: "UAPP", Edited: edited, Audience: &SurfaceAudience{Type: ChannelPublic},
	}}
	out, _, err := b.p.StartSurfaceSession(b.ctx, b.machine, in)
	if err == nil {
		b.thread = out.ID
	}
	return out, err
}

func (b *slackBench) must(t *testing.T, user, ts, text, edited string, postOnly bool) SessionView {
	t.Helper()
	out, err := b.says(user, ts, text, edited, postOnly)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (b *slackBench) deletes(ts string) (Retraction, error) {
	return b.p.RetractSurfaceMessage(b.ctx, b.machine, "app", SurfaceMessage{Channel: "C0TEAM", Thread: slackRootTS, Message: ts})
}

// working is the thread's top-level runs that have not ended.
func (b *slackBench) working(t *testing.T) []runs.Run {
	t.Helper()
	return slices.DeleteFunc(b.turns(t), func(r runs.Run) bool { return r.Status.Terminal() })
}

// An edit of the message being answered stops that answer and answers the new
// words once it has stopped, whatever they were sent as.
func TestAnEditOfAMessageBeingAnsweredIsAnsweredAgain(t *testing.T) {
	b := newSlackBench(t)
	first := b.must(t, "U0ANA", "", "<@UAPP> plan the lease renewal", "", false)
	if len(first.Posted.Runs) != 1 {
		t.Fatalf("the message started %+v", first.Posted.Runs)
	}
	old := first.Posted.Runs[0]
	edited := b.must(t, "U0ANA", "", "<@UAPP> plan the contract renewal", "1700000000.000500", false)
	if stops := b.stopped(); len(stops) != 1 || stops[0].RunID != old.ID {
		t.Fatalf("the edit stopped %+v", stops)
	}
	if edited.Posted.Rule != threads.RuleFollowup || len(b.turns(t)) != 1 {
		t.Fatalf("before the old answer ended: rule %q, %d turns", edited.Posted.Rule, len(b.turns(t)))
	}
	b.end(t, old.ID)
	now := b.working(t)
	if len(now) != 1 || now[0].Message != "m-1" || now[0].ID == old.ID {
		t.Fatalf("after it ended: %+v", now)
	}
	if text := now[0].Text; !strings.Contains(text, "plan the contract renewal") || strings.Contains(text, "lease") {
		t.Fatalf("asked %q", text)
	}
	// The same edit sent again changes nothing.
	b.end(t, now[0].ID)
	again := b.must(t, "U0ANA", "", "<@UAPP> plan the contract renewal", "1700000000.000500", false)
	if !again.Posted.Repeated || len(b.turns(t)) != 2 {
		t.Fatalf("the edit again: repeated %v, %d turns", again.Posted.Repeated, len(b.turns(t)))
	}
}

// An edit of a message already answered keeps the answer. The agent is told
// what it says now ahead of the next message, once.
func TestAnEditOfAnAnsweredMessageIsToldWithTheNext(t *testing.T) {
	b := newSlackBench(t)
	first := b.must(t, "U0ANA", "", "<@UAPP> the budget is 10", "", false)
	b.end(t, first.Posted.Runs[0].ID)
	b.must(t, "U0ANA", "", "<@UAPP> the budget is 20", "1700000000.000500", true)
	if n := len(b.turns(t)); n != 1 {
		t.Fatalf("the edit started work: %d turns", n)
	}
	if m := b.message(t, "m-1"); m.Text != "the budget is 20" || m.EditedAt == nil {
		t.Fatalf("the message = %+v", m)
	}
	th, _ := b.p.Threads.Get(b.tenantID, b.thread)
	sent := func(id string) string {
		return b.p.commandsFor(b.tenantID, th, b.message(t, id), "helper")
	}
	next := b.must(t, "U0ANA", "1700000000.000600", "<@UAPP> what can we buy?", "", false)
	b.end(t, next.Posted.Runs[0].ID)
	if len(next.Posted.Runs) != 1 {
		t.Fatalf("the next message started %+v", next.Posted.Runs)
	}
	// commandsFor reads the runs there are now, so it is asked for the message
	// before its own run counts as the latest.
	last := b.must(t, "U0ANA", "1700000000.000700", "note for later", "", true)
	if got := sent(last.Posted.Message.ID); strings.Contains(got, "budget") {
		t.Fatalf("told again: %q", got)
	}
	b.must(t, "U0ANA", "1700000000.000600", "<@UAPP> what can we rent?", "1700000000.000800", true)
	if got := sent(last.Posted.Message.ID); !strings.Contains(got, `"what can we rent?"`) || !strings.HasSuffix(got, "note for later") || strings.Contains(got, "budget") {
		t.Fatalf("told of the edit = %q", got)
	}
}

func TestOnlyItsAuthorEditsAMessageAndAnEditStartsNoConversation(t *testing.T) {
	b := newSlackBench(t)
	if _, err := b.says("U0ANA", "", "<@UAPP> hello", "1700000000.000500", false); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("an edit of a message nobody posted = %v", err)
	}
	b.must(t, "U0ANA", "", "<@UAPP> hello", "", false)
	if _, err := b.says("U0BO", "", "<@UAPP> goodbye", "1700000000.000500", false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("someone else's edit = %v", err)
	}
	if _, err := b.says("U0ANA", "", "<@UAPP> goodbye", "yesterday", false); !errors.Is(err, threads.ErrInvalid) {
		t.Fatalf("an edit with no Slack ts = %v", err)
	}
}

// Deleting the message a conversation began with, when it is all one
// person's, stops the answer, hides it from everyone, and archives the
// conversation.
func TestDeletingTheFirstMessageArchivesItsConversation(t *testing.T) {
	b := newSlackBench(t)
	first := b.must(t, "U0ANA", "", "<@UAPP> plan the lease renewal", "", false)
	run := first.Posted.Runs[0]
	seen := b.p.Seer(b.ana)
	if !seen.Run(run) || !seen.RunID(run.ID) {
		t.Fatal("ana does not see their own run")
	}
	got, err := b.deletes("")
	if err != nil || got.Session != b.thread || got.Message != "m-1" || !got.Archived || !slices.Equal(got.Runs, []string{run.ID}) {
		t.Fatalf("deleted = %+v, %v", got, err)
	}
	if stops := b.stopped(); len(stops) != 1 || stops[0].RunID != run.ID {
		t.Fatalf("the deletion stopped %+v", stops)
	}
	b.end(t, run.ID)
	if n := len(b.turns(t)); n != 1 {
		t.Fatalf("something started for a deleted message: %d turns", n)
	}
	if seen := b.p.Seer(b.ana); seen.Run(run) || seen.RunID(run.ID) || b.p.Seer(b.ana).Snapshot().Run(run) {
		t.Fatal("the run that answered it is still shown")
	}
	view, err := b.p.ReadSession(b.ctx, b.ana, b.thread, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(view); strings.Contains(string(raw), "lease") || strings.Contains(string(raw), "partial") {
		t.Fatalf("the session still says it: %s", raw)
	}
	if len(view.Messages) != 1 || view.Messages[0].Message.DeletedAt == nil || view.Title != deletedTitle {
		t.Fatalf("the session = %q, %+v", view.Title, view.Messages)
	}
	if again, err := b.deletes(""); err != nil || !again.Archived || again.Message != "m-1" {
		t.Fatalf("deleted again = %+v, %v", again, err)
	}
	// Slack sending the message once more, late, starts nothing.
	late := b.must(t, "U0ANA", "", "<@UAPP> plan the lease renewal", "", false)
	if len(b.working(t)) != 0 || late.Posted.Message.Text != "" {
		t.Fatalf("the deleted message sent again = %+v", late.Posted)
	}
}

// A conversation others wrote in stays: only the message and what answered it
// go, for people and for every agent that answers there next.
func TestDeletingAMessageLeavesWhatOthersSaid(t *testing.T) {
	b := newSlackBench(t)
	first := b.must(t, "U0ANA", "", "<@UAPP> plan the lease renewal", "", false)
	b.end(t, first.Posted.Runs[0].ID)
	second := b.must(t, "U0BO", "1700000000.000200", "<@UAPP> @helper book a review with <@U0ANA>", "", false)
	b.end(t, second.Posted.Runs[0].ID)
	got, err := b.deletes("")
	if err != nil || got.Archived {
		t.Fatalf("deleted = %+v, %v", got, err)
	}
	third := b.must(t, "U0BO", "1700000000.000300", "<@UAPP> what is left?", "", false)
	run := third.Posted.Runs[0]
	if strings.Contains(run.Text, "lease") {
		t.Fatalf("asked %q", run.Text)
	}
	if !b.p.handedOffAt(b.ctx, wire.NewEvent(wire.Raise{ID: "x", Tenant: b.tenantID, Agent: "helper", Context: map[string]string{runs.MetaThread: b.thread}})) {
		t.Fatal("the agent is still sent its own transcript, which holds the deleted words")
	}
	th, _ := b.p.Threads.Get(b.tenantID, b.thread)
	var room []string
	for _, turn := range b.p.roomBefore(b.tenantID, th, b.message(t, "m-3")) {
		switch {
		case turn.Message != nil:
			room = append(room, turn.Message.ID)
		case turn.Run != nil:
			room = append(room, turn.Run.Message+" answered")
		}
	}
	if !slices.Equal(room, []string{"m-2", "m-2 answered"}) {
		t.Fatalf("the room = %v", room)
	}
	// The mention bo's message sent goes with it.
	mention, ok := b.p.Inbox.ByKey(b.tenantID, inbox.MentionKey(b.thread, "m-2", "ana"))
	if !ok {
		t.Fatal("ana was not told of the mention")
	}
	if _, err := b.deletes("1700000000.000200"); err != nil {
		t.Fatal(err)
	}
	if mention, _ = b.p.Inbox.ByID(b.tenantID, mention.ID); mention.State != inbox.Dismissed {
		t.Fatalf("the mention = %q", mention.State)
	}
}

func TestOnlyTheClientsMachineDeletesOnItsSurface(t *testing.T) {
	b := newSlackBench(t)
	b.must(t, "U0ANA", "", "<@UAPP> hello", "", false)
	at := SurfaceMessage{Channel: "C0TEAM", Thread: slackRootTS}
	stranger := b.machine
	stranger.Subject = "svc-other"
	for name, who := range map[string]auth.Principal{"another machine": stranger, "a person": b.ana} {
		if _, err := b.p.RetractSurfaceMessage(b.ctx, who, "app", at); !errors.Is(err, clients.ErrNotFound) {
			t.Errorf("%s deleted it: %v", name, err)
		}
	}
	if _, err := b.deletes("1700000000.000999"); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("a message nobody posted = %v", err)
	}
	if m := b.message(t, "m-1"); m.DeletedAt != nil {
		t.Fatal("the message went")
	}
}

// What people said in a Slack thread before one of them asked the app is kept
// in the conversation, and its agent is told it with the question, once.
func TestAnAgentIsToldWhatWasSaidInTheThreadBeforeItWasAsked(t *testing.T) {
	b := newSlackBench(t)
	b.must(t, "U0ANA", "", "the release slipped again", "", true)
	b.must(t, "U0BO", "1700000000.000200", "it is on Friday now", "", true)
	asked := b.must(t, "U0ANA", "1700000000.000300", "<@UAPP> tell sales the new date", "", false).Posted.Runs
	if len(asked) != 1 {
		t.Fatalf("the question started %+v", asked)
	}
	if text := wire.TextOf(asked[0].Tag()); !strings.Contains(text, "it is on Friday now") || !strings.Contains(text, "the release slipped again") || !strings.HasSuffix(text, "tell sales the new date") {
		t.Fatalf("it was asked:\n%s", text)
	}
	b.end(t, asked[0].ID)
	next := b.must(t, "U0ANA", "1700000000.000400", "<@UAPP> and support", "", false).Posted.Runs
	if len(next) != 1 || strings.Contains(wire.TextOf(next[0].Tag()), "Friday") {
		t.Fatalf("the next question was asked:\n%+v", next)
	}
}
