package platform

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/session"

	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// Every conversation a GitHub run is accepted into carries the run's
// project: the session's transcript only when its record is the project's
// owner key exactly, else the agent's own conversation there, and with no
// session the place's conversation in the project. Nothing else is GitHub's
// to choose: a console turn keeps its conversation as before.
func TestAGitHubRunsConversationKeyCarriesItsProject(t *testing.T) {
	const tenant, place = "acme", "github://acme/site/pull/815"
	at := place + "?head_sha=" + strings.Repeat("a", 40)
	tag := func(origin string, meta map[string]string) event.Envelope {
		e := wire.NewEvent(wire.Raise{ID: "e-" + origin, Tenant: tenant, Agent: "docs", Origin: origin, Channel: at, Context: meta})
		if origin == runs.OriginGitHub {
			// A GitHub event's source is its place; a console turn's is
			// the console's.
			e.Source = at
		}
		return e
	}
	session_ := func(project, label string) *threads.Thread {
		return &threads.Thread{ID: "s_1", Project: project, Session: &threads.SessionIdentity{Agent: "docs", Parent: place, Label: label}}
	}
	record := func(agent, label string) *session.Record {
		return &session.Record{ID: "s_1", Key: session.Key{Tenant: tenant, Parent: place, Agent: agent, Label: label}}
	}
	key := func(agent, label string) session.Key {
		return session.Key{Tenant: tenant, Parent: place, Agent: agent, Label: label}
	}
	console := &threads.Thread{ID: "s_2", Project: "site", Session: &threads.SessionIdentity{Agent: "docs", Parent: "console://abc"}}
	for _, tc := range []struct {
		name               string
		tag                event.Envelope
		th                 *threads.Thread
		rec                *session.Record
		agent, project     string
		want               session.Key
		transcript, github bool
	}{
		{"the owner in its project's session", tag(runs.OriginGitHub, nil), session_("site", "home:site"), record("docs", "home:site"), "docs", "site", key("docs", "home:site"), true, true},
		// A record under no project's key is never a GitHub run's transcript.
		{"the owner in an unlabelled session", tag(runs.OriginGitHub, nil), session_("site", ""), record("docs", ""), "docs", "site", key("docs", "home:site/own"), false, true},
		{"the owner in another project's session", tag(runs.OriginGitHub, nil), session_("site", "home:docs"), record("docs", "home:docs"), "docs", "site", key("docs", "home:site/own"), false, true},
		{"the owner after a handoff", tag(runs.OriginGitHub, map[string]string{wire.MetaHandedOff: "true"}), session_("site", "home:site"), record("docs", "home:site"), "docs", "site", key("docs", "home:site/own"), false, true},
		{"another agent", tag(runs.OriginGitHub, nil), session_("site", "home:site"), record("docs", "home:site"), "ops", "site", key("ops", "home:site/own"), false, true},
		{"no session", tag(runs.OriginGitHub, nil), nil, nil, "docs", "site", key("docs", "home:site"), false, true},
		// A GitHub run in a session of no GitHub place keeps its place's
		// conversation in its project, never that session's own.
		{"a session of no GitHub place", tag(runs.OriginGitHub, nil), console, &session.Record{ID: "s_2", Key: session.Key{Tenant: tenant, Parent: "console://abc", Agent: "docs"}}, "docs", "site", key("docs", "home:site"), false, true},
		{"the root", tag(runs.OriginGitHub, nil), nil, nil, "docs", "", key("docs", "home:~"), false, true},
		{"a console turn", tag(runs.OriginAPI, nil), session_("site", "home:site"), record("docs", "home:site"), "ops", "site", session.Key{}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, transcript, github := githubRunConversation(tc.tag, tc.th, tc.rec, tc.agent, tc.project)
			if got != tc.want.Normalize() && (tc.github || got != (session.Key{})) || transcript != tc.transcript || github != tc.github {
				t.Fatalf("= %+v, transcript %v, github %v; want %+v, %v, %v", got, transcript, github, tc.want, tc.transcript, tc.github)
			}
		})
	}
}

// The backfill's session of a place is the one at the place's key from
// before sessions were keyed by project, or none: a session a mention
// opened on the surface by the time the backfill opens it is never given.
func TestTheBackfillNeverOpensAPlacesKeyedSession(t *testing.T) {
	const tenant = "acme"
	p, err := New(Config{Workspace: t.TempDir(), ClientInterval: -1, GitHubAPI: func(string) github.API { return github.NewFake() }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: "ada"}, ProjectInput{Name: "site"}); err != nil {
		t.Fatal(err)
	}
	place := "github://acme/site/pull/815"
	sf := threads.Surface{Client: "gh", Channel: "acme/site", TS: "pull/815"}
	tag := wire.NewEvent(wire.Raise{ID: "past", Tenant: tenant, Agent: "docs", Origin: runs.OriginGitHub, Channel: place, Context: map[string]string{runs.MetaClient: "gh"}})
	keyed, err := p.openGitHubSession(t.Context(), tag, "site", place, sf, "docs", "")
	if err != nil || keyed.Session.Label != "home:site" {
		t.Fatalf("the mention's session = %+v, %v", keyed, err)
	}
	if got, err := p.openPastGitHubSession(t.Context(), tag, "site", place, sf, "docs", ""); !errors.Is(err, errGitHubSessionSince) {
		t.Fatalf("the backfill's session with a keyed one on the surface = %+v, %v", got, err)
	}
	// With nothing on another surface, it opens the place's past session.
	other := threads.Surface{Client: "gh2", Channel: "acme/site", TS: "pull/815"}
	past, err := p.openPastGitHubSession(t.Context(), tag, "site", place, other, "docs", "")
	if err != nil || past.Session.Label != "" || past.ID != (session.Key{Tenant: tenant, Parent: place, Agent: "docs"}).ID() {
		t.Fatalf("the backfill's session = %+v, %v", past, err)
	}
}
