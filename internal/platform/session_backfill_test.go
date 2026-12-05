package platform_test

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/saige/orchestration/event"
	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/session"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// pastGitHubRun records a GitHub run as a release before GitHub sessions
// recorded it, and as production holds them: raised at the pull request's
// address with its head commit, by a login the client maps or not, in no
// thread and no project, with GitHub's own body, and answered.
func pastGitHubRun(t *testing.T, p *platform.Platform, id, agent, at, login string, number int, when time.Time, private bool) runs.Run {
	t.Helper()
	return pastGitHubRunWith(t, p, id, agent, at, login, number, when, private, nil)
}

// pastGitHubRunWith is pastGitHubRun with what meta says in its context
// over the defaults (its client, gh).
func pastGitHubRunWith(t *testing.T, p *platform.Platform, id, agent, at, login string, number int, when time.Time, private bool, meta map[string]string) runs.Run {
	t.Helper()
	runID := recordGitHubRun(t, p, id, agent, at, login, number, when, meta)
	if private {
		if err := p.Runs.MarkPrivateContext(tenant, runID); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := p.Runs.End(tenant, runID, runs.Completed, "Done.", "", when.Add(time.Minute)); !ok {
		t.Fatalf("run %s did not end", runID)
	}
	r, err := p.Runs.Get(tenant, runID)
	if err != nil || (r.Thread != runID && meta[wire.MetaSession] == "") || r.Project != meta[runs.MetaProject] || r.Origin != runs.OriginGitHub {
		t.Fatalf("the past run is %+v, %v", r, err)
	}
	return r
}

// recordGitHubRun records a GitHub run as pastGitHubRunWith does, and
// leaves it as it is accepted, with no ending.
func recordGitHubRun(t *testing.T, p *platform.Platform, id, agent, at, login string, number int, when time.Time, meta map[string]string) string {
	t.Helper()
	context := map[string]string{runs.MetaClient: "gh", "github_event": "issue_comment", "github_owner": "acme", "github_repo": "handbook", "github_sender": login}
	maps.Copy(context, meta)
	tag := wire.NewEvent(wire.Raise{ID: id, Agent: agent, Tenant: tenant, Origin: "github", Text: "@" + agent + " what changed?", Channel: at, Actor: event.Actor{ID: login}, At: when, Context: context})
	tag.Source, tag.Type = at, event.TypeGitHubIssueCommentCreated
	tag.Data = event.GitHubIssueCommentCreated{
		Request:   event.Request{Text: "@" + agent + " what changed?", Actor: event.Actor{ID: login}, Mentions: []string{agent}, Context: wire.ContextOf(tag)},
		GitHubRef: event.GitHubRef{Owner: "acme", Repo: "handbook", Number: number, Pull: strings.Contains(at, "/pull/"), Title: "Fix the handbook", Sender: login},
	}
	runID := runtime.RunID(tenant, id)
	if err := p.Runs.Record(runID, tag, 1); err != nil {
		t.Fatal(err)
	}
	return runID
}

// stored is every record the backfill could write, by namespace.
func stored(t *testing.T, st state.Store) map[string][]state.Record {
	t.Helper()
	out := map[string][]state.Record{}
	for _, ns := range []string{"threads", "runs.v2", "agent-sessions", "session-audiences"} {
		recs, err := st.Load(context.Background(), ns)
		if err != nil {
			t.Fatal(err)
		}
		out[ns] = recs
	}
	return out
}

// Past work is filed into sessions as a mention files it now. A dry run
// writes nothing and says what an apply does; the apply opens the session
// of each pull request, moves each run's conversation into it oldest first,
// binds the owner's runs to its record, and makes it private to the people
// the client maps the askers to; a second apply writes nothing. Nobody
// reads a run afterwards that they could not read before. A conversation
// from before sessions that names its agent is adopted as that agent's
// session under the id it has, read by whom it was read by, and one the
// backfill cannot decide is left as it is.
func TestBackfillFilesPastGitHubRunsInTheirSessions(t *testing.T) {
	ctx := t.Context()
	st := state.NewMemory()
	p, _, _ := githubRoom(t, platform.Backends{State: st}, func(in *platform.ClientInput) {
		in.GitHub.People = map[string]string{"octocat": "ana", "monalisa": "mona"}
	})
	pull12, pull13 := "github://acme/handbook/pull/12", "github://acme/handbook/pull/13"
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	a := pastGitHubRun(t, p, "gh-past-a", "docs", pull12+"?head_sha="+strings.Repeat("a", 40), "octocat", 12, t0, false)
	b := pastGitHubRun(t, p, "gh-past-b", "docs", pull12+"?head_sha="+strings.Repeat("b", 40), "monalisa", 12, t0.Add(time.Hour), false)
	c := pastGitHubRun(t, p, "gh-past-c", "ops", pull12+"?head_sha="+strings.Repeat("b", 40), "octocat", 12, t0.Add(2*time.Hour), false)
	d := pastGitHubRun(t, p, "gh-past-d", "docs", pull13+"?head_sha="+strings.Repeat("c", 40), "ghost", 13, t0.Add(3*time.Hour), false)
	// Used monalisa's private context: filed with octocat, ana would read it.
	private := pastGitHubRun(t, p, "gh-past-private", "docs", pull12+"?head_sha="+strings.Repeat("b", 40), "monalisa", 12, t0.Add(4*time.Hour), true)
	// Raised at the repository, not an issue or pull request.
	repo := pastGitHubRun(t, p, "gh-past-repo", "docs", "github://acme/handbook", "octocat", 0, t0.Add(5*time.Hour), false)
	// The runtime opened pull 12's record for docs when a ran, and bound it.
	rec, err := p.Sessions.Open(ctx, tenant, session.Open{Parent: pull12, Agent: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Sessions.BindRun(ctx, tenant, rec.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	// A conversation from before sessions that docs answers, and a direct
	// message's on a Slack client the store does not hold.
	plain, err := p.Threads.Create(tenant, threads.Thread{ID: "th-00112233445566aa", Project: "", Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Title: "Old notes", Default: "docs"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	dm, err := p.Threads.Create(tenant, threads.Thread{ID: "th-00112233445566bb", Project: "", Channel: "general", Visibility: threads.Private, CreatedBy: "ana", Title: "A direct message", Surface: &threads.Surface{Client: "slack-app-t0b3qnbk4fl", Channel: "D0CBZBLGLNA", TS: "1760000000.000100"}}, t0)
	if err != nil {
		t.Fatal(err)
	}

	people := []auth.Principal{
		{Subject: "ana", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}},
		{Subject: "mona", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}},
		{Subject: "vic", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Viewer}},
	}
	all := []runs.Run{a, b, c, d, private, repo}
	saw := map[string]bool{}
	for _, who := range people {
		for _, r := range all {
			saw[who.Subject+" "+r.ID] = p.Seer(who).RunID(r.ID)
		}
		saw[who.Subject+" "+plain.ID] = p.SeesThread(who, plain.ID)
	}
	if !saw["ana "+plain.ID] || saw["mona "+plain.ID] || saw["vic "+plain.ID] {
		t.Fatalf("before the backfill the private conversation is read by %v", saw)
	}

	before := stored(t, st)
	dry, err := p.BackfillSessions(ctx, tenant, false)
	if err != nil {
		t.Fatal(err)
	}
	if after := stored(t, st); !reflect.DeepEqual(before, after) {
		t.Fatal("a dry run wrote to the store")
	}
	want := map[string]int{
		platform.BackfillSessionOpened:    2, // pull 12 and pull 13
		platform.BackfillRunFiled:         4, // a, b, c and d
		platform.BackfillRunBound:         2, // b and d: a is bound, c is ops's
		platform.BackfillParticipantAdded: 1, // mona; ana started it, ghost maps to nobody
		platform.BackfillSessionDated:     2, // pull 12 and pull 13, from their runs
		platform.BackfillRunLeft:          2, // private and repo
		platform.BackfillThreadAdopted:    1, // the conversation docs answers
		platform.BackfillSlackThreadLeft:  1, // its client is not in the store
	}
	for _, l := range dry.Lines {
		t.Logf("%s: %s -> %s (%s)", l.Kind, l.Subject, l.Session, l.Detail)
	}
	if !reflect.DeepEqual(dry.Counts, want) {
		t.Fatalf("the dry run counts %v, want %v", dry.Counts, want)
	}

	applied, err := p.BackfillSessions(ctx, tenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(applied.Counts, dry.Counts) || !reflect.DeepEqual(applied.Lines, dry.Lines) {
		t.Fatalf("the apply did %v, the dry run said %v", applied.Counts, dry.Counts)
	}

	th, ok, err := p.Threads.BySurface(tenant, threads.Surface{Client: "gh", Channel: "acme/handbook", TS: "pull/12"})
	switch {
	case err != nil || !ok:
		t.Fatalf("pull 12 has no session: %v", err)
	case th.ID != rec.ID || th.Session == nil || th.Session.Parent != pull12 || th.Session.Agent != "docs":
		t.Fatalf("pull 12's session is %s %+v, want %s", th.ID, th.Session, rec.ID)
	case th.Visibility != threads.Private || th.CreatedBy != "ana" || th.Project != "":
		t.Fatalf("pull 12's session is %s, by %q, in %q", th.Visibility, th.CreatedBy, th.Project)
	case !slices.ContainsFunc(th.Participants, func(pt threads.Participant) bool { return pt.Name == "mona" }):
		t.Fatalf("mona, who asked on pull 12, is not one of %+v", th.Participants)
	case !th.CreatedAt.Equal(a.CreatedAt) || !th.UpdatedAt.Equal(c.UpdatedAt):
		// Started when a was asked, last active when c, the latest, ended:
		// not when the backfill ran.
		t.Fatalf("pull 12's session is dated %v to %v, want %v to %v", th.CreatedAt, th.UpdatedAt, a.CreatedAt, c.UpdatedAt)
	}
	for _, r := range []runs.Run{a, b, c} {
		if got, _ := p.Runs.Get(tenant, r.ID); got.Thread != th.ID {
			t.Fatalf("run %s is in %q, want %q", r.ID, got.Thread, th.ID)
		}
		if old, _ := p.Runs.ConversationSummary(tenant, r.ID); old.Turns != 0 {
			t.Fatalf("run %s's own conversation is still listed: %+v", r.ID, old)
		}
	}
	turns, err := p.Runs.Conversation(tenant, th.ID)
	if err != nil || len(turns) != 3 || turns[0].ID != a.ID || turns[2].ID != c.ID {
		t.Fatalf("pull 12's turns = %v, %v", turns, err)
	}
	if sum, err := p.Runs.ConversationSummary(tenant, th.ID); err != nil || sum.Turns != 3 || sum.Title != "Fix the handbook" || !slices.Equal(sum.Agents, []string{"docs", "ops"}) {
		t.Fatalf("pull 12's summary = %+v, %v", sum, err)
	}
	if bound, err := p.Sessions.Runs(ctx, tenant, th.ID, 10); err != nil || !slices.Equal(bound, []string{a.ID, b.ID}) {
		t.Fatalf("pull 12's session binds %v, %v", bound, err)
	}
	for _, r := range []runs.Run{private, repo} {
		if got, _ := p.Runs.Get(tenant, r.ID); got.Thread != r.ID {
			t.Fatalf("run %s, which is left, moved to %q", r.ID, got.Thread)
		}
	}
	if got, err := p.Threads.Get(tenant, dm.ID); err != nil || got.Session != nil || got.Version != dm.Version {
		t.Fatalf("the direct message, which is left, changed: %+v, %v", got, err)
	}
	// The conversation is docs's session under its own id, filed where it
	// was, private to the same people, and read by the same people.
	adopted, err := p.Threads.Get(tenant, plain.ID)
	switch {
	case err != nil || adopted.Session == nil || adopted.Session.Agent != "docs" || adopted.Session.Parent != "console://"+plain.ID:
		t.Fatalf("the conversation's session is %+v, %v", adopted.Session, err)
	case adopted.Visibility != threads.Private || adopted.Project != plain.Project || adopted.Channel != plain.Channel || adopted.CreatedBy != "ana" || adopted.Title != "Old notes":
		t.Fatalf("the adopted conversation moved: %+v", adopted)
	case !reflect.DeepEqual(adopted.Participants, plain.Participants):
		t.Fatalf("its participants are %+v, were %+v", adopted.Participants, plain.Participants)
	}
	for _, who := range people {
		was := saw[who.Subject+" "+plain.ID]
		if p.SeesThread(who, plain.ID) != was || p.SeesSession(who, plain.ID) != was {
			t.Fatalf("%s reads the adopted conversation: as a conversation %v, as a session %v; before %v", who.Subject, p.SeesThread(who, plain.ID), p.SeesSession(who, plain.ID), was)
		}
		listed, err := p.ListSessions(ctx, who, "", "", "", "")
		if err != nil || slices.ContainsFunc(listed, func(s platform.SessionSummary) bool { return s.ID == plain.ID }) != was {
			t.Fatalf("%s's sessions list the adopted conversation, or not, against %v: %v", who.Subject, was, err)
		}
	}
	if got, ok, err := p.Threads.BySurface(tenant, *dm.Surface); err != nil || !ok || got.ID != dm.ID {
		t.Fatalf("the direct message's replies reach %q, %v", got.ID, err)
	}

	// Listed for the people who asked, as Recent and Sessions list it.
	for _, who := range people[:2] {
		listed, err := p.ListSessions(ctx, who, "", "", "", "")
		if err != nil || !slices.ContainsFunc(listed, func(s platform.SessionSummary) bool { return s.ID == th.ID }) {
			t.Fatalf("%s's sessions do not list pull 12's: %v", who.Subject, err)
		}
	}
	// Nobody reads a run they could not read before.
	for _, who := range people {
		for _, r := range all {
			if now := p.Seer(who).RunID(r.ID); now && !saw[who.Subject+" "+r.ID] {
				t.Fatalf("%s reads run %s, which they could not read before", who.Subject, r.ID)
			}
		}
	}
	vic := people[2]
	if p.SeesSession(vic, th.ID) || p.Seer(vic).RunID(a.ID) {
		t.Fatal("vic, who asked nowhere, reads pull 12's session")
	}
	pull13Session := session.Key{Tenant: tenant, Parent: pull13, Agent: "docs"}.ID()
	if p.SeesSession(people[0], pull13Session) || p.Seer(people[0]).RunID(d.ID) {
		t.Fatal("ana reads pull 13's session, where only a login mapped to nobody asked")
	}

	// A second apply finds the first one's work.
	before = stored(t, st)
	again, err := p.BackfillSessions(ctx, tenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if after := stored(t, st); !reflect.DeepEqual(before, after) {
		t.Fatal("a second apply wrote to the store")
	}
	if again.Changes() != 0 || again.Counts[platform.BackfillSessionFound] != 2 || again.Counts[platform.BackfillRunAlreadyFiled] != 4 || again.Counts[platform.BackfillThreadAlreadyAdopted] != 1 || again.Counts[platform.BackfillSlackThreadLeft] != 1 {
		t.Fatalf("a second apply did %v", again.Counts)
	}
}

// What a dry run cannot see coming does not stop an apply halfway, and what
// was bound before keeps its place:
//   - a second GitHub client on the repository, with the same owner, names
//     the session the first client's pull request opens; its runs are left,
//     as a mention there is left now (errGitHubSessionElsewhere);
//   - a past run filed in another project than its session is left;
//   - a past run is bound ahead of a newer run the server bound already, so
//     the session's latest run is still the newest.
func TestBackfillLeavesWhatItCannotFileAndKeepsTheLatestRunLatest(t *testing.T) {
	ctx := t.Context()
	st := state.NewMemory()
	p, _, _ := githubRoom(t, platform.Backends{State: st}, func(in *platform.ClientInput) {
		in.GitHub.People = map[string]string{"octocat": "ana"}
		in.Identity.Installation = "101"
	})
	second := platform.ClientInput{
		Client: clients.Client{
			ID: "gh2", Name: "gh2", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}, Installation: "202"}, DefaultAgent: "docs",
			GitHub: &clients.GitHubOptions{Login: "other[bot]", People: map[string]string{"octocat": "ana"}},
			Home:   &clients.Home{Project: "Launch"},
		},
		Token: clients.SecretInput{Value: "token-gh2"}, SigningSecret: clients.SecretInput{Value: "secret-gh2"},
	}
	create(t, p, tenant, second)
	pull12 := "github://acme/handbook/pull/12"
	head := pull12 + "?head_sha=" + strings.Repeat("a", 40)
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	past := pastGitHubRun(t, p, "gh-order-past", "docs", head, "octocat", 12, t0, false)
	launch := pastGitHubRunWith(t, p, "gh-order-launch", "docs", head, "octocat", 12, t0.Add(time.Hour), false, map[string]string{runs.MetaProject: "Launch"})
	other := pastGitHubRunWith(t, p, "gh-order-other", "docs", head, "octocat", 12, t0.Add(2*time.Hour), false, map[string]string{runs.MetaClient: "gh2"})
	// The server filed and bound a newer mention there already, in the
	// session's record, before the backfill ran.
	rec, err := p.Sessions.Open(ctx, tenant, session.Open{Parent: pull12, Agent: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	newer := pastGitHubRunWith(t, p, "gh-order-newer", "docs", head, "octocat", 12, t0.Add(24*time.Hour), false, map[string]string{wire.MetaSession: rec.ID})
	if err := p.Sessions.BindRun(ctx, tenant, rec.ID, newer.ID); err != nil {
		t.Fatal(err)
	}

	dry, err := p.BackfillSessions(ctx, tenant, false)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := p.BackfillSessions(ctx, tenant, true)
	if err != nil {
		t.Fatalf("the apply stopped: %v", err)
	}
	if !reflect.DeepEqual(applied.Lines, dry.Lines) {
		t.Fatalf("the apply did\n%+v\nthe dry run said\n%+v", applied.Lines, dry.Lines)
	}
	left := map[string]string{}
	for _, l := range dry.Lines {
		if l.Kind == platform.BackfillRunLeft {
			left[l.Subject] = l.Detail
		}
	}
	if !strings.Contains(left[other.ID], "another client") {
		t.Fatalf("gh2's run on the same pull request was not left: %v", left)
	}
	if !strings.Contains(left[launch.ID], `filed in "Launch"`) {
		t.Fatalf("the run filed in Launch was not left: %v", left)
	}
	for _, r := range []runs.Run{launch, other} {
		if got, _ := p.Runs.Get(tenant, r.ID); got.Thread != r.ID {
			t.Fatalf("run %s, which is left, moved to %q", r.ID, got.Thread)
		}
	}
	if got, _ := p.Runs.Get(tenant, past.ID); got.Thread != rec.ID {
		t.Fatalf("the past run is in %q, want %q", got.Thread, rec.ID)
	}
	if bound, err := p.Sessions.Runs(ctx, tenant, rec.ID, 10); err != nil || !slices.Equal(bound, []string{past.ID, newer.ID}) {
		t.Fatalf("the session binds %v, %v; want the past run ahead of the newer one", bound, err)
	}
	if latest, err := p.Sessions.Runs(ctx, tenant, rec.ID, 1); err != nil || !slices.Equal(latest, []string{newer.ID}) {
		t.Fatalf("the session's latest run is %v, %v; want %s", latest, err, newer.ID)
	}
	if again, err := p.BackfillSessions(ctx, tenant, true); err != nil || again.Changes() != 0 {
		t.Fatalf("a second apply did %v, %v", again.Counts, err)
	}
}

// A session an earlier backfill opened carries the time it ran, so it sits
// at the top of Recent. A backfill run again dates it from its runs and
// changes nothing else; its dry run says so and writes nothing. A session a
// mention opened, before its run, keeps its times.
func TestBackfillDatesASessionAnEarlierBackfillOpenedFromItsRuns(t *testing.T) {
	ctx := t.Context()
	st := state.NewMemory()
	p, _, _ := githubRoom(t, platform.Backends{State: st}, func(in *platform.ClientInput) {
		in.GitHub.People = map[string]string{"octocat": "ana", "monalisa": "mona"}
	})
	pull12, pull13 := "github://acme/handbook/pull/12", "github://acme/handbook/pull/13"
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	a := pastGitHubRun(t, p, "gh-dated-a", "docs", pull12+"?head_sha="+strings.Repeat("a", 40), "octocat", 12, t0, false)
	b := pastGitHubRun(t, p, "gh-dated-b", "docs", pull12+"?head_sha="+strings.Repeat("b", 40), "monalisa", 12, t0.Add(time.Hour), false)
	// Pull 13's session was opened by a mention, a second before its run.
	rec, err := p.Sessions.Open(ctx, tenant, session.Open{Parent: pull13, Agent: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	live := rec.ID
	opened := t0.Add(3*time.Hour - time.Second)
	if _, err := p.Threads.Create(tenant, threads.Thread{
		ID: live, Project: "", Channel: runs.DefaultChannel, Title: "Fix the handbook", Visibility: threads.Private, CreatedBy: "ana", Default: "docs", Agents: []string{"docs"},
		Surface: &threads.Surface{Client: "gh", Channel: "acme/handbook", TS: "pull/13"},
		Session: &threads.SessionIdentity{Agent: "docs", Parent: pull13},
	}, opened); err != nil {
		t.Fatal(err)
	}
	d := pastGitHubRunWith(t, p, "gh-dated-live", "docs", pull13+"?head_sha="+strings.Repeat("c", 40), "octocat", 13, t0.Add(3*time.Hour), false, map[string]string{wire.MetaSession: live})
	if err := p.Sessions.BindRun(ctx, tenant, live, d.ID); err != nil {
		t.Fatal(err)
	}
	liveBefore, err := p.Threads.Get(tenant, live)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.BackfillSessions(ctx, tenant, true); err != nil {
		t.Fatal(err)
	}
	th, ok, err := p.Threads.BySurface(tenant, threads.Surface{Client: "gh", Channel: "acme/handbook", TS: "pull/12"})
	if err != nil || !ok {
		t.Fatalf("pull 12 has no session: %v", err)
	}
	// What a backfill before this fix left: the session dated when it ran.
	migrated := t0.Add(30 * 24 * time.Hour)
	if th, err = p.Threads.Redate(tenant, th.ID, migrated, migrated); err != nil {
		t.Fatal(err)
	}
	newest := func() string {
		t.Helper()
		page, _, err := p.Threads.List(tenant, threads.Query{Project: ""})
		if err != nil || len(page) == 0 {
			t.Fatalf("the list = %v, %v", page, err)
		}
		return page[0].ID
	}
	if got := newest(); got != th.ID {
		t.Fatalf("the newest conversation is %s, want the misdated %s", got, th.ID)
	}

	before := stored(t, st)
	dry, err := p.BackfillSessions(ctx, tenant, false)
	if err != nil {
		t.Fatal(err)
	}
	if after := stored(t, st); !reflect.DeepEqual(before, after) {
		t.Fatal("a dry run wrote to the store")
	}
	want := map[string]int{
		platform.BackfillSessionFound:    2, // pull 12 and pull 13
		platform.BackfillRunAlreadyFiled: 3,
		platform.BackfillSessionDated:    1, // pull 12 only
	}
	if !reflect.DeepEqual(dry.Counts, want) || dry.Changes() != 1 {
		t.Fatalf("the dry run counts %v, want %v", dry.Counts, want)
	}
	i := slices.IndexFunc(dry.Lines, func(l platform.BackfillLine) bool { return l.Kind == platform.BackfillSessionDated })
	if l := dry.Lines[i]; l.Session != th.ID || l.Detail != "started 2026-10-01T09:00:00Z, last active 2026-10-01T10:01:00Z; was started 2026-10-31T09:00:00Z, last active 2026-10-31T09:00:00Z" {
		t.Fatalf("the dry run says %+v", l)
	}

	applied, err := p.BackfillSessions(ctx, tenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(applied.Lines, dry.Lines) {
		t.Fatalf("the apply did %v, the dry run said %v", applied.Counts, dry.Counts)
	}
	got, err := p.Threads.Get(tenant, th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(a.CreatedAt) || !got.UpdatedAt.Equal(b.UpdatedAt) {
		t.Fatalf("pull 12's session is dated %v to %v, want %v to %v", got.CreatedAt, got.UpdatedAt, a.CreatedAt, b.UpdatedAt)
	}
	// Nothing but its times changed.
	got.CreatedAt, got.UpdatedAt = th.CreatedAt, th.UpdatedAt
	if !reflect.DeepEqual(got, th) {
		t.Fatalf("dating changed more than the times:\n%+v\nwas\n%+v", got, th)
	}
	after := stored(t, st)
	for _, ns := range []string{"runs.v2", "agent-sessions", "session-audiences"} {
		if !reflect.DeepEqual(before[ns], after[ns]) {
			t.Fatalf("dating wrote to %s", ns)
		}
	}
	keep := func(recs []state.Record) []state.Record {
		return slices.DeleteFunc(slices.Clone(recs), func(r state.Record) bool {
			return r.Key == "t:"+th.ID || strings.HasPrefix(r.Key, "u:")
		})
	}
	if !reflect.DeepEqual(keep(before["threads"]), keep(after["threads"])) {
		t.Fatal("dating wrote a thread record other than the session's and its place in the activity order")
	}
	if got := newest(); got != live {
		t.Fatalf("the newest conversation is %s, want pull 13's %s", got, live)
	}
	if got, err := p.Threads.Get(tenant, live); err != nil || !reflect.DeepEqual(got, liveBefore) {
		t.Fatalf("pull 13's session, which a mention opened, changed: %+v, %v", got, err)
	}

	before = stored(t, st)
	if again, err := p.BackfillSessions(ctx, tenant, true); err != nil || again.Changes() != 0 {
		t.Fatalf("a third apply did %v, %v", again.Counts, err)
	}
	if after := stored(t, st); !reflect.DeepEqual(before, after) {
		t.Fatal("a third apply wrote to the store")
	}
}

// A past GitHub run told its asker's own skill is private as one that read
// private context: the backfill leaves it out of the session others read.
func TestBackfillLeavesARunToldAPersonalSkill(t *testing.T) {
	p, _, _ := githubRoom(t, platform.Backends{State: state.NewMemory()}, func(in *platform.ClientInput) {
		in.GitHub.People = map[string]string{"octocat": "ana"}
	})
	at := "github://acme/handbook/pull/12?head_sha=" + strings.Repeat("a", 40)
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	told := pastGitHubRunWith(t, p, "gh-past-skill", "docs", at, "octocat", 12, t0, false, map[string]string{platform.MetaPrivateLibraryContext: "true"})
	if err := p.ContextFlags.Mark(tenant, told.ID); err != nil {
		t.Fatal(err)
	}
	dry, err := p.BackfillSessions(t.Context(), tenant, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range dry.Lines {
		if l.Subject == told.ID && l.Kind != platform.BackfillRunLeft {
			t.Fatalf("a run told a personal skill was %s into %s (%s)", l.Kind, l.Session, l.Detail)
		}
	}
	if dry.Counts[platform.BackfillRunLeft] != 1 {
		t.Fatalf("the backfill left %d runs, want the one told a personal skill: %v", dry.Counts[platform.BackfillRunLeft], dry.Counts)
	}
}
