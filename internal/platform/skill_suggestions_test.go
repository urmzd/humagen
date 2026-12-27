package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/prefs"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// suggesting is a platform with three workspace skills, one of ada's own,
// and an agent, mine, that may load any skill.
func suggesting(t *testing.T) *platform.Platform {
	t.Helper()
	p := loading(t, &cast{}, map[string][]string{"mine": {wire.AnySkill}}, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	publishSuggestionSkills(t, p)
	return p
}

func publishSuggestionSkills(t *testing.T, p *platform.Platform) {
	t.Helper()
	workspace := library.Scope{Kind: "workspace"}
	publishSkill(t, p, admin.Subject, workspace, "secure-review", "Look for leaked tokens, secrets and unsafe logging in the login handler.", nil)
	publishSkill(t, p, admin.Subject, workspace, "go-style", "Check Go formatting and naming.", nil)
	publishSkill(t, p, admin.Subject, workspace, "release-notes", "Write the release notes for a version.", nil)
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "personal", Subject: admin.Subject}, "token-audit", "Audit where tokens are kept.", nil)
}

func suggestFor(t *testing.T, p *platform.Platform, subject string, on bool) {
	t.Helper()
	pref := prefs.DefaultPersonal()
	pref.SuggestSkills = on
	if _, err := p.Prefs.SetPersonal(tenant, subject, pref); err != nil {
		t.Fatal(err)
	}
}

func suggested(t *testing.T, p *platform.Platform, who auth.Principal, text string) (bool, []string) {
	t.Helper()
	got, err := p.SuggestSkills(who, platform.SkillSuggestionsInput{Project: projects.Root, Visibility: "private", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got.Skills {
		names = append(names, s.Name)
	}
	return got.Enabled, names
}

// Skills are suggested only to a person who turned suggestions on: at most
// three strong matches for a draft that names no skill, their own skills
// among them and nobody else's.
func TestSkillsAreSuggestedOnlyToAPersonWhoTurnedThemOn(t *testing.T) {
	p := suggesting(t)
	draft := "Look for leaked tokens in the login handler"
	if on, names := suggested(t, p, admin, draft); on || len(names) != 0 {
		t.Fatalf("suggestions before opting in: %v %v", on, names)
	}
	suggestFor(t, p, admin.Subject, true)
	on, names := suggested(t, p, admin, draft)
	if !on || !slices.Contains(names, "secure-review") || !slices.Contains(names, "token-audit") || slices.Contains(names, "release-notes") || len(names) > platform.MaxSkillSuggestions {
		t.Fatalf("suggested %v", names)
	}
	if _, names := suggested(t, p, admin, "$go-style "+draft); len(names) != 0 {
		t.Fatalf("a draft that names a skill was offered %v", names)
	}
	if _, names := suggested(t, p, admin, "hello there"); len(names) != 0 {
		t.Fatalf("a draft that fits nothing was offered %v", names)
	}
	eve := auth.Principal{Subject: "eve", Tenant: tenant, Kind: auth.User}
	suggestFor(t, p, "eve", true)
	if _, names := suggested(t, p, eve, draft); slices.Contains(names, "token-audit") || !slices.Contains(names, "secure-review") {
		t.Fatalf("eve was offered %v", names)
	}
	machine := auth.Principal{Subject: "svc", Tenant: tenant, Kind: auth.Machine}
	if on, names := suggested(t, p, machine, draft); on || len(names) != 0 {
		t.Fatalf("a machine was offered %v", names)
	}
	if _, err := p.SuggestSkills(admin, platform.SkillSuggestionsInput{Project: projects.Root, Text: strings.Repeat("a", platform.MaxSuggestText+1)}); err == nil {
		t.Fatal("an unbounded draft was searched")
	}
	// In a conversation others read, her own skills are not offered.
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	in := platform.SkillSuggestionsInput{Project: projects.Root, Thread: v.ID, Text: draft}
	if got, err := p.SuggestSkills(admin, in); err != nil || !slices.ContainsFunc(got.Skills, func(s projects.SkillRef) bool { return s.Name == "token-audit" }) {
		t.Fatalf("her own private conversation was offered %+v, %v", got.Skills, err)
	}
	if _, err := p.SuggestSkills(eve, in); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("someone who cannot read her private conversation was answered: %v", err)
	}
	share(t, p, v.ID)
	got, err := p.SuggestSkills(admin, in)
	if err != nil || slices.ContainsFunc(got.Skills, func(s projects.SkillRef) bool { return s.Name == "token-audit" }) || !slices.ContainsFunc(got.Skills, func(s projects.SkillRef) bool { return s.Name == "secure-review" }) {
		t.Fatalf("a shared conversation was offered %+v, %v", got.Skills, err)
	}
}

// share makes a conversation one everyone who reads its project reads.
func share(t *testing.T, p *platform.Platform, id string) {
	t.Helper()
	th, err := p.Threads.Get(tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Threads.Update(tenant, th.ID, th.Version, time.Now(), func(th *threads.Thread) error { th.Visibility = threads.Shared; return nil }); err != nil {
		t.Fatal(err)
	}
}

// An agent that may load skills is told the shortlist of a message that
// names none, for a person who turned suggestions on. Nothing is pinned or
// loaded for it, and an agent that loads no skill is told nothing.
func TestAnAgentThatLoadsSkillsIsToldWhichMayFit(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{
		"mine":  {say("Done."), say("Done."), say("Done.")},
		"plain": {say("Done.")},
	}}
	// Test a standalone skill loader. A specialist called by the
	// coordinator must never inherit the caller's personal skills. plain may
	// load one skill, which is not published.
	c.shape = map[string]func(*wire.AgentSpec){"plain": func(s *wire.AgentSpec) { s.Skills = &wire.Skills{Loadable: []string{"unpublished"}} }}
	p := stage(t, c, platform.Config{})
	publishSuggestionSkills(t, p)
	ask := func(text string) runs.Run {
		t.Helper()
		v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return await(t, p, sessionRun(t, v).ID, runs.Completed)
	}
	last := func(agent string) string {
		sent := c.requests(agent)
		return sent[len(sent)-1]
	}
	ask("@mine look for leaked tokens in the login handler")
	if strings.Contains(last("mine"), "<skills>") {
		t.Fatalf("an agent was told skills before the person opted in: %s", last("mine"))
	}
	suggestFor(t, p, admin.Subject, true)
	run := ask("@mine look for leaked tokens in the login handler")
	sent := last("mine")
	if !strings.Contains(sent, "<skills>") || !strings.Contains(sent, "- secure-review") || !strings.Contains(sent, "- token-audit") || strings.Contains(sent, "release-notes") {
		t.Fatalf("the agent was told %s", sent)
	}
	if got := pinnedNames(t, run); len(got) != 0 || strings.Contains(sent, "Look for leaked tokens, secrets and unsafe logging") {
		t.Fatalf("a hint pinned %v or loaded a skill: %s", got, sent)
	}
	// The same, once the conversation is shared: her own skills are left out.
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: "@mine hello"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	share(t, p, v.ID)
	if _, err := p.PostSession(t.Context(), admin, v.ID, platform.MessageInput{Text: "look for leaked tokens in the login handler"}); err != nil {
		t.Fatal(err)
	}
	answers(t, p, v.ID, 2)
	if sent := last("mine"); !strings.Contains(sent, "- secure-review") || strings.Contains(sent, "- token-audit") {
		t.Fatalf("an agent in a shared conversation was told %s", sent)
	}
	ask("@mine $go-style look for leaked tokens")
	if strings.Contains(last("mine"), "<skills>") {
		t.Fatalf("a message that names a skill was given hints: %s", last("mine"))
	}
	ask("@plain look for leaked tokens in the login handler")
	if strings.Contains(last("plain"), "<skills>") {
		t.Fatalf("an agent that loads no skill was given hints: %s", last("plain"))
	}
}

// A person's own skills are suggested for a new conversation only when it
// starts private, and in an existing one only where she alone reads it as
// her plugins and live sources require (ownPrivateThread): a session in a tree a
// Slack thread started is not hers alone, though no one else is in it.
func TestOwnSkillsAreSuggestedOnlyWhereSheAloneReads(t *testing.T) {
	p := suggesting(t)
	suggestFor(t, p, admin.Subject, true)
	draft := "Look for leaked tokens in the login handler"
	own := func(in platform.SkillSuggestionsInput) bool {
		t.Helper()
		in.Project, in.Text = projects.Root, draft
		got, err := p.SuggestSkills(admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(got.Skills, func(s projects.SkillRef) bool { return s.Name == "token-audit" })
	}
	if !own(platform.SkillSuggestionsInput{Visibility: "private"}) {
		t.Fatal("a new private conversation was not offered her skill")
	}
	if own(platform.SkillSuggestionsInput{Visibility: "shared"}) || own(platform.SkillSuggestionsInput{}) {
		t.Fatal("a new conversation started in a channel, or one that says nothing, was offered her skill")
	}
	root, err := p.Threads.Create(tenant, threads.Thread{ID: "th-00000000005ac1a0", Channel: "general", Visibility: threads.Private, CreatedBy: admin.Subject,
		Participants: []threads.Participant{{Kind: threads.Person, Name: admin.Subject, Owner: true}},
		Surface:      &threads.Surface{Client: "slack", Channel: "C01SHARED", TS: "1700000000.000100"},
		Agents:       []string{"mine"}, Default: "mine",
		Session: &threads.SessionIdentity{Agent: "mine", Parent: "slack://T0/C01SHARED/1700000000.000100"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	child, err := p.Threads.Create(tenant, threads.Thread{ID: "th-00000000005ac1a1", Channel: "general", Visibility: threads.Private, CreatedBy: admin.Subject,
		Participants: []threads.Participant{{Kind: threads.Person, Name: admin.Subject, Owner: true}},
		Agents:       []string{"mine"}, Default: "mine",
		Session: &threads.SessionIdentity{Agent: "mine", Parent: root.ID}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if own(platform.SkillSuggestionsInput{Thread: child.ID}) {
		t.Fatal("a session in a tree a Slack thread started was offered her skill")
	}
}
