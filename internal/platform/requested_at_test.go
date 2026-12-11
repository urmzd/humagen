package platform_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

func requestedAtmsgs(t *testing.T, msgs []sdktypes.Message) []string {
	out := []string{}
	for _, m := range msgs {
		raw, _ := json.Marshal(m)
		out = append(out, fmt.Sprintf("%T %s", m, raw))
	}
	return out
}

// Cross-run conversation cache: run 1's whole request (the Conversation
// breakpoint sits on its trailing user message) must be a prefix of run 2's,
// so run 2 reads the history from the cache.
func TestALaterTurnReadsTheSessionFromTheCacheAndIsToldWhenItWasAsked(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{"host": {say("One."), say("Two.")}}, continues: true}
	p := stage(t, c, platform.Config{})
	t.Cleanup(func() { _ = p.Close() })
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	seePeople(t, p, ana, ben)
	field(t, p)
	workIn(t, p, "Field", ana, ben)
	v, err := p.StartSession(t.Context(), ana, platform.SessionInput{Project: "Field", Agent: "host", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	second := post(t, p, ana, v.ID, platform.MessageInput{Text: "second"})
	await(t, p, second.Runs[0].ID, runs.Completed)
	sent := c.rawRequests("host")
	if len(sent) != 2 {
		t.Fatalf("%d requests", len(sent))
	}
	a, b := requestedAtmsgs(t, sent[0].Messages.All()), requestedAtmsgs(t, sent[1].Messages.All())
	if !strings.Contains(strings.Join(a, "\n"), "requested_at: ") || strings.Contains(a[0], "requested_at") {
		t.Fatalf("run 1 was not told when it was asked in its request, or was told in its system prompt:\n%s", strings.Join(a, "\n"))
	}
	for i := range a {
		if i >= len(b) || a[i] != b[i] {
			t.Fatalf("run 1's message %d (where its cache breakpoint is) is not in run 2's prefix:\nrun1: %s\nrun2: %s", i, a[i], b[min(i, len(b)-1)])
		}
	}
}

// A delegated child of an eval run.
func TestAnEvalRunAndTheRunsItCallsAreToldNoTime(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{
		"lead":   {tagging("helper", "look it up"), say("Done.")},
		"helper": {say("Found.")},
	}, spawn: map[string][]string{"lead": {"helper"}}}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	t.Cleanup(func() { _ = p.Close() })
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	res := evalOf(t, p, "lead", 1)
	t.Logf("eval results: %+v", res)
	for _, agent := range []string{"lead", "helper"} {
		for i, r := range c.requests(agent) {
			if strings.Contains(r, "- requested_at: ") {
				t.Errorf("eval %s request %d carries a time:\n%s", agent, i, r)
			}
		}
	}
	if len(c.requests("helper")) == 0 {
		t.Fatal("helper never ran")
	}
}

func requestedAtchild(t *testing.T, own bool, vis threads.Visibility) (lead, helper string) {
	c := &cast{says: map[string][][]sdktypes.Delta{
		"lead":   {tagging("helper", "look it up"), say("Done.")},
		"helper": {say("Found.")},
	}, spawn: map[string][]string{"lead": {"helper"}}}
	p := stage(t, c, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	t.Cleanup(func() { _ = p.Close() })
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}})
	seePeople(t, p, ana, ben)
	next := prefs.DefaultPersonal()
	next.Timezone = "Asia/Tokyo"
	if _, err := p.Prefs.SetPersonal(tenant, ana.Subject, next); err != nil {
		t.Fatal(err)
	}
	if own {
		home, err := p.PersonalProject(auth.Principal{Kind: auth.User, Tenant: tenant, Subject: ana.Subject})
		if err != nil {
			t.Fatal(err)
		}
		r, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "own", Agent: "lead", Text: "go", Project: home.Name, Actor: platform.ActorOf(ana)})
		if err != nil {
			t.Fatal(err)
		}
		await(t, p, r.ID, runs.Completed)
	} else {
		field(t, p)
		workIn(t, p, "Field", ana, ben)
		setAgents(t, p, "Field", platform.AgentsInput{Enable: []string{"*"}})
		th := startThread(t, p, ana, platform.ThreadInput{Project: "Field", Visibility: vis, Default: "lead", Text: "@lead go"})
		if len(th.Runs) == 0 {
			t.Fatalf("no runs: %+v", th)
		}
		await(t, p, th.Runs[0].ID, runs.Completed)
	}
	l, h := c.requests("lead"), c.requests("helper")
	if len(l) == 0 || len(h) == 0 {
		t.Fatalf("lead %d helper %d", len(l), len(h))
	}
	return l[0], h[0]
}

func requestedAtzone(s string) string {
	i := strings.Index(s, "- requested_at: ")
	if i < 0 {
		return "NONE"
	}
	j := strings.Index(s[i:], ")")
	return s[i : i+j+1]
}

func checkRequestedAt(t *testing.T, lead, helper, zone string) {
	t.Helper()
	l, h := requestedAtzone(lead), requestedAtzone(helper)
	if l == "NONE" || !strings.Contains(l, "("+zone+", UTC") {
		t.Fatalf("lead was told %q, want the zone %s", l, zone)
	}
	if h != l {
		t.Fatalf("the helper was told %q, its caller %q", h, l)
	}
}

func TestARunInThePersonsOwnProjectIsToldTheirTimeAndSoAreTheRunsItCalls(t *testing.T) {
	l, h := requestedAtchild(t, true, "")
	checkRequestedAt(t, l, h, "Asia/Tokyo")
}

func TestAPrivateThreadIsToldThePersonsTimeAndSoAreTheRunsItCalls(t *testing.T) {
	l, h := requestedAtchild(t, false, threads.Private)
	checkRequestedAt(t, l, h, "Asia/Tokyo")
}

func TestASharedThreadIsToldUTCAndSoAreTheRunsItCalls(t *testing.T) {
	l, h := requestedAtchild(t, false, threads.Shared)
	checkRequestedAt(t, l, h, "UTC")
}
