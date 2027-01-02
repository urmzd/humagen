package platform_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/reposettings"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/sourcelinks"
)

// watchStage is stagePush with the code agent routed to and the
// repository's CI fixes set to mode ("" leaves them off).
func watchStage(t *testing.T, mode string, mutate func(*clients.Client)) *pushStage {
	t.Helper()
	s := stagePush(t, func(c *clients.Client) {
		c.Agents = []string{platform.BuiltinCoder}
		if mutate != nil {
			mutate(c)
		}
	})
	if mode != "" {
		s.ciFixes(t, mode)
	}
	return s
}

func (s *pushStage) ciFixes(t *testing.T, mode string) {
	t.Helper()
	who := auth.Principal{Tenant: tenant, Subject: "ada", Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	at, err := s.p.GitHubRepository(t.Context(), tenant, "gh", "acme/site")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.p.SetGitHubRepository(t.Context(), who, "gh", "acme/site", reposettings.Settings{CIFixes: mode}, at.Version); err != nil {
		t.Fatal(err)
	}
}

// comment posts a new comment on pull request #7 by ana, a collaborator.
func (s *pushStage) comment(t *testing.T, id int, text string) {
	t.Helper()
	s.commentBy(t, id, "ana", 583231, text)
}

// commentBy is comment by another collaborator.
func (s *pushStage) commentBy(t *testing.T, id int, login string, uid int, text string) {
	t.Helper()
	deliverGitHub(t, s.p, "issue_comment", fmt.Sprintf("comment-%d", id), fmt.Sprintf(`{"action":"created","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":%[3]q,"type":"User","id":%[4]d},"issue":{"number":7,"pull_request":{"url":"x"}},"comment":{"id":%[1]d,"body":%[2]q,"user":{"login":%[3]q,"id":%[4]d},"author_association":"COLLABORATOR"}}`, id, text, login, uid))
	s.p.WaitLinkNotes()
}

// fails reports that a workflow failed on pull request #7 at sha, after a
// commit of the app's own.
func (s *pushStage) fails(t *testing.T, delivery, sha string, workflow, attempt int) {
	t.Helper()
	s.failsFor(t, delivery, sha, workflow, attempt, `{"login":"humagen[bot]","id":9,"type":"Bot"}`)
}

// failsFor is fails after a commit of who's.
func (s *pushStage) failsFor(t *testing.T, delivery, sha string, workflow, attempt int, who string) {
	t.Helper()
	deliverGitHub(t, s.p, "workflow_run", delivery, fmt.Sprintf(`{"action":"completed","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":%[4]s,"workflow_run":{"event":"pull_request","name":"Untrusted title","id":%[1]d,"run_attempt":%[2]d,"actor":%[4]s,"triggering_actor":%[4]s,"head_sha":%[3]q,"head_repository":{"full_name":"acme/site"},"pull_requests":[{"number":7,"head":{"sha":%[3]q}}],"conclusion":"failure"}}`, workflow, attempt, sha, who))
	s.p.WaitLinkNotes()
}

func (s *pushStage) pull(t *testing.T, delivery, action, sha, login, kind string) {
	t.Helper()
	deliverGitHub(t, s.p, "pull_request", delivery, fmt.Sprintf(`{"action":%q,"number":7,"after":%q,"installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":%q,"id":583231,"type":%q},"pull_request":{"number":7,"state":"open","draft":false,"user":{"login":"stranger","id":4},"author_association":"NONE","head":{"sha":%q}}}`, action, sha, login, kind, sha))
}

// pull7 is the pull request the tests watch.
var pull7 = github.Ref{Owner: "acme", Repo: "site", Number: 7}

// seed is what GitHub says of a finished run of a workflow at sha.
func (s *pushStage) seed(t *testing.T, id int64, workflow, sha string, attempt int, conclusion string) {
	t.Helper()
	if err := s.app.SeedWorkflow(pull7, github.WorkflowRun{ID: id, Name: workflow, HeadSHA: sha, Attempt: attempt, Status: "completed", Conclusion: conclusion}); err != nil {
		t.Fatal(err)
	}
}

// rerun asks for a workflow run again in a turn of a run.
func (s *pushStage) rerun(t *testing.T, req runtime.Request, workflow int64) error {
	t.Helper()
	_, err := useIn(t, t.Context(), s.p, req, platform.ToolGitHubRerunCI, map[string]any{"run_id": float64(workflow)})
	return err
}

func ciRunID(round string) string {
	return runtime.RunID(tenant, "cifix/gh/acme%2Fsite/7/"+round)
}

func (s *pushStage) started(round string) bool {
	_, err := s.p.Runs.Get(tenant, ciRunID(round))
	return err == nil
}

// says is what the host posted on the pull request.
func (s *pushStage) says() []string {
	var out []string
	for _, c := range s.app.Comments() {
		out = append(out, c.Body)
	}
	return out
}

func (s *pushStage) said(t *testing.T, want string) int {
	t.Helper()
	n := 0
	for _, body := range s.says() {
		if strings.Contains(body, want) {
			n++
		}
	}
	return n
}

// ciTurn is the completed run a failure at round started, and a turn of it.
func (s *pushStage) ciTurn(t *testing.T, round string) (runs.Run, runtime.Request) {
	t.Helper()
	run := await(t, s.p, ciRunID(round), runs.Completed)
	return run, runtime.Request{RunID: run.ID, Tenant: tenant, Definition: native.Revision{
		Spec: native.Spec{Name: platform.BuiltinCoder, Tools: []string{platform.ToolShell, platform.ToolFileWrite, platform.ToolGitHubPushPR, platform.ToolGitHubCILog, platform.ToolGitHubRerunCI}}, Version: wire.VersionOf(1),
	}}
}

// push writes the fixed script and pushes it with check. "try" makes it
// another change.
func (s *pushStage) push(t *testing.T, req runtime.Request, args map[string]any) (string, error) {
	t.Helper()
	ctx, claim := s.p.Claim(t.Context(), req)
	defer func() { _ = claim.Release(context.WithoutCancel(ctx)) }()
	script := passingScript
	if n, ok := args["try"]; ok {
		script += fmt.Sprintf("# try %v\n", n)
	}
	if _, err := useIn(t, ctx, s.p, req, platform.ToolFileWrite, map[string]any{"path": "pr/ci/check.sh", "content": script}); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"message": "fix: make the check pass", "dir": "pr", "paths": []any{"ci/check.sh"}}
	for k, v := range args {
		in[k] = v
	}
	return useIn(t, ctx, s.p, req, platform.ToolGitHubPushPR, in)
}

// Nothing watches a pull request until its repository allows it and someone
// asks: a failure starts nothing, and the ask is answered with what is off.
func TestCIFixesAreOffUntilBothSwitchesAreOn(t *testing.T) {
	s := watchStage(t, "", nil)
	s.comment(t, 1, "@humagen watch")
	if s.said(t, "CI fixes are off for this repository") != 1 {
		t.Fatalf("the refusal was not said: %q", s.says())
	}
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	if s.started(pullHeadSHA) {
		t.Fatal("a repository with CI fixes off had a failure worked on")
	}
	s.ciFixes(t, reposettings.CIFixesFix)
	s.fails(t, "f2", pullHeadSHA, 21, 1)
	if s.started(pullHeadSHA) {
		t.Fatal("a pull request nobody asked to watch had a failure worked on")
	}
	s.comment(t, 2, "@humagen watch")
	if s.said(t, "I am watching this pull request's CI") != 1 || s.said(t, "push a small fix") != 1 {
		t.Fatalf("the watch was not said: %q", s.says())
	}
	s.fails(t, "f3", pullHeadSHA, 21, 1)
	run := await(t, s.p, ciRunID(pullHeadSHA), runs.Completed)
	if run.Agent != platform.BuiltinCoder || run.Actor.User != "" || !strings.Contains(run.Text, "@ana asked for this pull request's CI to be watched") || strings.Contains(run.Text, "Untrusted title") {
		t.Fatalf("the run = %s for %q: %q", run.Agent, run.Actor.User, run.Text)
	}
}

// A watched failure gets one small fix pushed for the person who asked, once
// the command that proves it passes here. The commit names the check.
func TestAWatchedFailuresFixIsPushedAfterItsCheckPasses(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	s.fails(t, "f1-other", pullHeadSHA, 22, 1) // A second workflow on the commit joins.
	run, req := s.ciTurn(t, pullHeadSHA)
	if c := repoRecordAfter(t, s, req, run.ID); c.Commit != pullHeadSHA || c.Status != runs.RepoCheckedOut {
		t.Fatalf("the checkout = %+v", c)
	}
	for name, args := range map[string]map[string]any{
		"with no check": {}, "with a failing check": {"check": "echo still red; exit 3"}, "with a check that edits": {"check": "echo '# more' >> pr/ci/check.sh"},
	} {
		if _, err := s.push(t, req, args); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "+exit 0") {
			t.Fatalf("a fix %s = %v", name, err)
		}
	}
	out, err := s.push(t, req, map[string]any{"check": "sh pr/ci/check.sh"})
	if err != nil || !strings.Contains(out, pushedSHA) {
		t.Fatalf("push = %q, %v", out, err)
	}
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	if len(s.app.pushes) != 1 {
		t.Fatalf("pushed %d times", len(s.app.pushes))
	}
	push := s.app.pushes[0]
	if push.Asker != "ana" || push.AskerID != 583231 || push.Expected != pullHeadSHA {
		t.Fatalf("pushed as %+v", push)
	}
	if !strings.Contains(push.Body, "Fixes failing CI on acme/site#7, which @ana asked Humagen to watch.\nChecked with: sh pr/ci/check.sh") {
		t.Fatalf("the commit's body = %q", push.Body)
	}
	if w, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); !ok || w.Fixes != 1 {
		t.Fatalf("the watch = %+v, %v", w, ok)
	}
}

// repoRecordAfter leases the run's instance once, so its checkout is made,
// and returns its record.
func repoRecordAfter(t *testing.T, s *pushStage, req runtime.Request, run string) runs.RepoCheckout {
	t.Helper()
	ctx, claim := s.p.Claim(t.Context(), req)
	defer func() { _ = claim.Release(context.WithoutCancel(ctx)) }()
	if out, err := useIn(t, ctx, s.p, req, platform.ToolShell, map[string]any{"command": "cat ../project/repos/acme/site/ci/check.sh"}); err != nil || !strings.Contains(out, "exit 1") {
		t.Fatalf("the failing commit is not checked out: %q, %v", out, err)
	}
	return repoRecord(t, s.p, run, "acme/site")
}

// A push GitHub refuses is not counted, and gives the change as a patch.
func TestARefusedFixIsNotCounted(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	_, req := s.ciTurn(t, pullHeadSHA)
	s.app.answer = &github.PushRefusal{Rule: github.PushWriteAccess, Reason: "@ana cannot write to acme/site, so the fix was not pushed."}
	if _, err := s.push(t, req, map[string]any{"check": "true"}); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "@ana cannot write") {
		t.Fatalf("err = %v", err)
	}
	if w, _ := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); w.Fixes != 0 {
		t.Fatalf("a refused fix was counted: %+v", w)
	}
}

// After MaxCIFixes pushes in a row the watch waits and says so once. A
// person's push, or asking again, lets it go on; the app's own does not.
func TestFixesInARowAreCapped(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.comment(t, 1, "@humagen watch")
	sha := func(i int) string { return fmt.Sprintf("%040x", i) }
	s.fails(t, "f0", pullHeadSHA, 21, 1)
	_, req := s.ciTurn(t, pullHeadSHA)
	for i := range platform.MaxCIFixes {
		for range 2 { // The same change tried again is one fix.
			if _, err := s.push(t, req, map[string]any{"check": "true", "try": i}); err != nil {
				t.Fatalf("fix %d: %v", i+1, err)
			}
		}
		s.pull(t, fmt.Sprintf("own-%d", i), "synchronize", sha(i), "humagen[bot]", "Bot")
	}
	if _, err := s.push(t, req, map[string]any{"check": "true", "try": "more"}); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "3 fixes in a row") {
		t.Fatalf("a fourth fix in a row = %v", err)
	}
	s.fails(t, "f1", sha(10), 31, 1)
	s.fails(t, "f2", sha(11), 32, 1)
	if s.started(sha(10)) || s.started(sha(11)) || s.said(t, "CI still fails after 3 fixes in a row") != 1 {
		t.Fatalf("past the cap: started %v %v, said %q", s.started(sha(10)), s.started(sha(11)), s.says())
	}
	// Whoever opened the pull request may not ask here; a person's push counts.
	s.pull(t, "person", "synchronize", sha(12), "ana", "User")
	s.fails(t, "f3", sha(12), 33, 1)
	if !s.started(sha(12)) {
		t.Fatal("a person's push did not let the watch go on")
	}
}

// The runs of a day are capped whoever pushes: a program with a person's
// token looks like that person, which starts the fixes in a row again, and
// with suggest there are no fixes to count. The person is told once, asking
// again changes nothing, and the next day's first failure starts a run.
func TestTheRunsOfADayAreCapped(t *testing.T) {
	for _, mode := range []string{reposettings.CIFixesSuggest, reposettings.CIFixesFix} {
		t.Run(mode, func(t *testing.T) {
			var ahead atomic.Int64
			s := stagePushAt(t, func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) },
				&cast{says: map[string][][]sdktypes.Delta{"lead": {say("Done.")}, platform.BuiltinCoder: {say("Done.")}}},
				func(c *clients.Client) { c.Agents = []string{platform.BuiltinCoder} })
			s.ciFixes(t, mode)
			s.comment(t, 1, "@humagen watch")
			sha := func(i int) string { return fmt.Sprintf("%040x", i+1) }
			push := func(i int) bool {
				s.pull(t, fmt.Sprintf("push-%d", i), "synchronize", sha(i), "ana", "User")
				s.fails(t, fmt.Sprintf("f-%d", i), sha(i), 100+i, 1)
				return s.started(sha(i))
			}
			for i := range platform.MaxCIDaily {
				if !push(i) {
					t.Fatalf("run %d of the day did not start: %q", i+1, s.says())
				}
			}
			const told = "I already started 10 runs on this pull request in the last 24 hours"
			if s.said(t, told) != 0 {
				t.Fatalf("told before the cap: %q", s.says())
			}
			if push(20) || push(21) || s.said(t, told) != 1 {
				t.Fatalf("past the cap: started %v %v, said %q", s.started(sha(20)), s.started(sha(21)), s.says())
			}
			s.seed(t, 121, "CI", pullHeadSHA, 1, "failure")
			s.comment(t, 2, "@humagen stop")
			s.comment(t, 3, "@humagen watch")
			if s.started(pullHeadSHA) || push(22) || s.said(t, "I am watching this pull request's CI. "+told) != 1 {
				t.Fatalf("asking again started the count again: %q", s.says())
			}
			ahead.Store(int64(24 * time.Hour))
			if !push(23) {
				t.Fatalf("the next day started nothing: %q", s.says())
			}
		})
	}
}

// Stop ends the watch for a run already working too, a redelivered command
// is answered once, and closing the pull request forgets it. Where nothing
// is watched, "stop" is a request like any other.
func TestAWatchEnds(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	_, req := s.ciTurn(t, pullHeadSHA)
	s.comment(t, 2, "@humagen stop")
	s.comment(t, 2, "@humagen stop")
	if s.said(t, "I stopped watching") != 1 {
		t.Fatalf("said %q", s.says())
	}
	if _, err := s.push(t, req, map[string]any{"check": "true"}); !errors.Is(err, operations.ErrDenied) {
		t.Fatalf("a run pushed after the watch ended: %v", err)
	}
	s.fails(t, "f2", strings.Repeat("c", 40), 22, 1)
	if s.started(strings.Repeat("c", 40)) {
		t.Fatal("a stopped watch worked on a failure")
	}
	s.comment(t, 3, "@humagen watch")
	s.pull(t, "closed", "closed", pullHeadSHA, "ana", "User")
	if w, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok {
		t.Fatalf("a closed pull request is watched: %+v", w)
	}
	count := func() (n int) {
		_ = s.p.Runs.Each(tenant, func(runs.Run) bool { n++; return true })
		return n
	}
	before := count()
	s.comment(t, 4, "@humagen stop")
	eventually(t, "stop asks the agent where nothing is watched", func() bool { return count() > before })
}

// With suggest, the failing commit is checked out and nothing may be pushed.
// Turning fixes down while a run works holds that run too.
func TestSuggestPushesNothing(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesSuggest, nil)
	s.comment(t, 1, "@humagen watch")
	if s.said(t, "I push nothing here") != 1 {
		t.Fatalf("said %q", s.says())
	}
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	run, req := s.ciTurn(t, pullHeadSHA)
	if !strings.Contains(run.Text, "do not push") {
		t.Fatalf("the run was told %q", run.Text)
	}
	if c := repoRecordAfter(t, s, req, run.ID); c.Commit != pullHeadSHA {
		t.Fatalf("the checkout = %+v", c)
	}
	if _, err := s.push(t, req, map[string]any{"check": "true"}); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "explained, not fixed") {
		t.Fatalf("err = %v", err)
	}
}

// A failure the change did not cause is rerun once. When the rerun fails too,
// one more run reports it, and may not rerun again.
func TestAnUnrelatedFailureIsRerunOnce(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	ref := github.Ref{Owner: "acme", Repo: "site", Number: 7}
	if err := s.app.SeedWorkflow(ref, github.WorkflowRun{ID: 21, HeadSHA: pullHeadSHA, Attempt: 1, Status: "completed", Conclusion: "failure"}); err != nil {
		t.Fatal(err)
	}
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	_, req := s.ciTurn(t, pullHeadSHA)
	rerun := func(req runtime.Request) error {
		_, err := useIn(t, t.Context(), s.p, req, platform.ToolGitHubRerunCI, map[string]any{"run_id": 21.0})
		return err
	}
	if err := rerun(req); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.app.WorkflowRun(t.Context(), ref, 21); got.Attempt != 2 {
		t.Fatalf("the workflow = %+v", got)
	}
	s.fails(t, "f2", pullHeadSHA, 21, 2)
	run, again := s.ciTurn(t, pullHeadSHA+"/rerun")
	if !strings.Contains(run.Text, "already rerun once") {
		t.Fatalf("the second run was told %q", run.Text)
	}
	if err := s.app.SeedWorkflow(ref, github.WorkflowRun{ID: 21, HeadSHA: pullHeadSHA, Attempt: 2, Status: "completed", Conclusion: "failure"}); err != nil {
		t.Fatal(err)
	}
	if err := rerun(again); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "already rerun") {
		t.Fatalf("a second rerun = %v", err)
	}
}

// The rerun is one of the connection's actions: an admin sees it there and
// turns it off, and then a run is told not to rerun and is refused.
func TestTheRerunIsAnActionAnAdminTurnsOff(t *testing.T) {
	for name, tc := range map[string]struct {
		actions []string
		attempt int
	}{
		"allowed": {[]string{platform.ToolGitHubRerunCI}, 2},
		"off":     {[]string{"github_run_checks", platform.ToolGitHubPushPR}, 1},
		"none":    {[]string{}, 1},
	} {
		s := watchStage(t, reposettings.CIFixesSuggest, func(c *clients.Client) {
			c.Capabilities = &clients.Capabilities{Events: []string{"issue_comment", "pull_request", "workflow_run"}, Actions: tc.actions, DeliverOutcomes: true}
		})
		on := tc.attempt > 1
		inventory, err := s.p.ClientCapabilities(tenant, "gh")
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(inventory.Actions, func(a platform.InstallationAction) bool { return a.ID == platform.ToolGitHubRerunCI }); i < 0 || inventory.Actions[i].Enabled != on {
			t.Errorf("%s: the connection's actions = %+v", name, inventory.Actions)
		}
		s.seed(t, 21, "CI", pullHeadSHA, 1, "failure")
		s.comment(t, 1, "@humagen watch")
		run, req := s.ciTurn(t, pullHeadSHA)
		if strings.Contains(run.Text, platform.ToolGitHubRerunCI) != on {
			t.Errorf("%s: the run was told %q", name, run.Text)
		}
		if err := s.rerun(t, req, 21); (err == nil) != on || err != nil && !errors.Is(err, operations.ErrDenied) {
			t.Errorf("%s: the rerun = %v", name, err)
		}
		if got, _ := s.app.WorkflowRun(t.Context(), pull7, 21); got.Attempt != tc.attempt {
			t.Errorf("%s: the workflow = %+v", name, got)
		}
	}
}

// A run a person's comment started has none of the tools for a failing check.
func TestOnlyAWatchedFailureHasTheCITools(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	_, req := s.asked(t, "ask-1", "ana")
	for name, args := range map[string]map[string]any{platform.ToolGitHubCILog: {"job_id": 5.0}, platform.ToolGitHubRerunCI: {"run_id": 21.0}} {
		if _, err := useIn(t, t.Context(), s.p, req, name, args); !errors.Is(err, operations.ErrDenied) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

// Who asked for the watch decides: once the client no longer lets them ask,
// failures are left alone and a run already working pushes nothing.
func TestAWatchLastsWhileItsAskerMayAsk(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	_, req := s.ciTurn(t, pullHeadSHA)
	c, err := s.p.Clients.Get(tenant, "gh")
	if err != nil {
		t.Fatal(err)
	}
	c.GitHub.Askers = []string{"rex"}
	replaceGitHubClient(t, s.p, platform.ClientInput{Client: c})
	if _, err := s.push(t, req, map[string]any{"check": "true"}); !errors.Is(err, operations.ErrDenied) {
		t.Fatalf("pushed for someone who may not ask: %v", err)
	}
	s.fails(t, "f2", strings.Repeat("d", 40), 22, 1)
	if s.started(strings.Repeat("d", 40)) {
		t.Fatal("a failure was worked on for someone who may not ask")
	}
}

// CI is often red before anyone asks, and GitHub reports each failure once, so
// a watch starts on what failed already. Asking again on that commit starts
// nothing more, and asking after the fixes ran out goes on.
func TestAWatchStartsOnCIThatAlreadyFailed(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	ref := github.Ref{Owner: "acme", Repo: "site", Number: 7}
	red := func(id int64, sha string) {
		t.Helper()
		if err := s.app.SeedWorkflow(ref, github.WorkflowRun{ID: id, HeadSHA: sha, Attempt: 1, Status: "completed", Conclusion: "failure"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.app.SeedWorkflow(ref, github.WorkflowRun{ID: 20, HeadSHA: pullHeadSHA, Attempt: 1, Status: "completed", Conclusion: "success"}); err != nil {
		t.Fatal(err)
	}
	s.comment(t, 1, "@humagen watch")
	if s.started(pullHeadSHA) || s.said(t, "CI already failed") != 0 {
		t.Fatalf("green CI was worked on; said %q", s.says())
	}
	red(21, pullHeadSHA)
	s.comment(t, 2, "@humagen watch")
	s.comment(t, 3, "@humagen watch")
	if !s.started(pullHeadSHA) || s.said(t, "CI already failed on the latest commit") != 1 {
		t.Fatalf("red CI: started %v; said %q", s.started(pullHeadSHA), s.says())
	}
	_, req := s.ciTurn(t, pullHeadSHA)
	for i := range platform.MaxCIFixes {
		if _, err := s.push(t, req, map[string]any{"check": "true", "try": i}); err != nil {
			t.Fatal(err)
		}
	}
	last := strings.Repeat("e", 40)
	s.app.head = func(h *github.PullHead) { h.SHA = last }
	red(22, last)
	s.fails(t, "f1", last, 22, 1)
	if s.started(last) || s.said(t, "so I stopped") != 1 {
		t.Fatalf("past the cap: started %v; said %q", s.started(last), s.says())
	}
	s.comment(t, 4, "@humagen watch")
	if !s.started(last) {
		t.Fatal("asking again after the fixes ran out started nothing")
	}
}

// A workflow that runs on both push and pull_request has two runs on one
// commit. The one that failed is worked on whatever the other did.
func TestAWatchSeesTheFailureOfEachTrigger(t *testing.T) {
	for name, tc := range map[string]struct {
		runs []github.WorkflowRun
		want bool
	}{
		"the other trigger passed later": {[]github.WorkflowRun{{ID: 20, Event: "push", Conclusion: "failure"}, {ID: 21, Event: "pull_request", Conclusion: "success"}}, true},
		"the same trigger passed later":  {[]github.WorkflowRun{{ID: 20, Event: "push", Conclusion: "failure"}, {ID: 21, Event: "push", Conclusion: "success"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := watchStage(t, reposettings.CIFixesFix, nil)
			for _, run := range tc.runs {
				run.Name, run.HeadSHA, run.Attempt, run.Status = "test", pullHeadSHA, 1, "completed"
				if err := s.app.SeedWorkflow(pull7, run); err != nil {
					t.Fatal(err)
				}
			}
			s.comment(t, 1, "@humagen watch")
			if got := s.started(pullHeadSHA); got != tc.want {
				t.Fatalf("work started: %v, want %v; said %q", got, tc.want, s.says())
			}
		})
	}
}

// Only someone GitHub confirms can write may ask for a watch. An answer
// GitHub does not give confirms nobody, and they may ask again.
func TestAWatchNeedsConfirmedWriteAccess(t *testing.T) {
	for name, tc := range map[string]struct {
		may  bool
		err  error
		want string
	}{
		"no access": {false, nil, "only people who can write"},
		"no answer": {false, errors.New("timeout"), "GitHub did not say whether you can write"},
	} {
		s := watchStage(t, reposettings.CIFixesFix, nil)
		s.app.writes = func(int64) (bool, error) { return tc.may, tc.err }
		s.comment(t, 1, "@humagen watch")
		if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, tc.want) != 1 {
			t.Errorf("%s: watched %v; said %q", name, ok, s.says())
		}
		s.app.writes = nil
		s.comment(t, 2, "@humagen watch")
		if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); !ok {
			t.Errorf("%s: asking again with access did not watch; said %q", name, s.says())
		}
	}
}

// A command about CI is no request for a review: automatic review that has
// paused on the pull request stays paused, until somebody asks for one.
func TestAWatchCommandLeavesAPausedReviewPaused(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesSuggest, func(c *clients.Client) {
		c.Agents, c.GitHub.AutoReview = append(c.Agents, "lead"), reviewOn()
	})
	for i := range platform.AutoReviewPushes + 1 {
		deliverGitHub(t, s.p, "pull_request", fmt.Sprintf("push-%d", i), fmt.Sprintf(`{"action":"synchronize","number":7,"after":%[1]q,"installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},"sender":{"login":"ana","id":583231,"type":"User"},"pull_request":{"number":7,"state":"open","draft":false,"user":{"login":"ana","id":583231},"author_association":"COLLABORATOR","head":{"sha":%[1]q}}}`, fmt.Sprintf("%040x", i+1)))
	}
	paused := func() bool {
		r, _ := s.p.PullReviewOf(tenant, "gh", "acme/site", 7)
		return r.Paused
	}
	if !paused() {
		t.Fatal("automatic review did not pause, so this tests nothing")
	}
	for i, command := range []string{"watch", "stop"} {
		s.comment(t, i+1, "@humagen "+command)
		if !paused() {
			t.Fatalf("@humagen %s resumed automatic review", command)
		}
	}
	// With nothing watched it asks an agent, as any request does.
	s.comment(t, 3, "@humagen stop")
	if paused() {
		t.Fatal("a request left automatic review paused")
	}
}

// A workflow that fails while a run works on its commit joins the run, which
// is told to look again before it ends.
func TestAFailureJoinsTheRunWorkingOnItsCommit(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{platform.BuiltinCoder: {say("Done.")}}, gates: map[string]chan struct{}{platform.BuiltinCoder: make(chan struct{})}}
	s := stagePushOf(t, c, func(c *clients.Client) { c.Agents = []string{platform.BuiltinCoder} })
	s.ciFixes(t, reposettings.CIFixesSuggest)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "lint", pullHeadSHA, 21, 1)
	s.fails(t, "tests", pullHeadSHA, 22, 1)
	c.release(platform.BuiltinCoder)
	run := await(t, s.p, ciRunID(pullHeadSHA), runs.Completed)
	if !strings.Contains(run.Text, "list the commit's failed runs again") {
		t.Errorf("the run was told %q", run.Text)
	}
	s.fails(t, "tests-again", pullHeadSHA, 22, 1)
	if s.started(pullHeadSHA + "/22") {
		t.Error("a failure the run was given started another")
	}
}

// A workflow that fails once the commit's run is over starts another. One a
// run was given does not, delivered again or rerun by a person, and a commit
// has a bounded number of runs.
func TestAFailureAfterItsCommitsRunStartsAnother(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesSuggest, nil)
	s.comment(t, 1, "@humagen watch")
	s.fails(t, "lint", pullHeadSHA, 21, 1)
	await(t, s.p, ciRunID(pullHeadSHA), runs.Completed)
	for i := range platform.MaxCIRuns {
		workflow := 22 + i
		round := fmt.Sprintf("%s/%d", pullHeadSHA, workflow)
		s.fails(t, "later-"+round, pullHeadSHA, workflow, 1)
		if i == platform.MaxCIRuns-1 {
			if s.started(round) {
				t.Fatalf("the commit had more than %d runs", platform.MaxCIRuns)
			}
			break
		}
		run := await(t, s.p, ciRunID(round), runs.Completed)
		if !strings.Contains(run.Text, fmt.Sprintf("run is %d, attempt 1", workflow)) || !strings.Contains(run.Text, "Another run already answered") {
			t.Errorf("the run for workflow %d was told %q", workflow, run.Text)
		}
	}
	s.fails(t, "lint-again", pullHeadSHA, 21, 1)
	s.fails(t, "lint-by-hand", pullHeadSHA, 21, 2)
	if s.started(pullHeadSHA+"/21") || s.started(pullHeadSHA+"/rerun") {
		t.Error("a failure the first run was given started another")
	}
}

// A failure counts only while it is its workflow's latest result on the
// commit: one that a newer run passed, or is about to answer, starts nothing.
func TestAWatchSkipsAFailureANewerRunReplaced(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.seed(t, 21, "CI", pullHeadSHA, 1, "failure")
	s.seed(t, 22, "CI", pullHeadSHA, 1, "success")
	s.seed(t, 23, "Lint", pullHeadSHA, 1, "success")
	s.comment(t, 1, "@humagen watch")
	if s.started(pullHeadSHA) || s.said(t, "CI already failed") != 0 || s.said(t, "I am watching") != 1 {
		t.Fatalf("work began: %v; said %q", s.started(pullHeadSHA), s.says())
	}
	s.comment(t, 2, "@humagen stop")
	s.seed(t, 24, "Lint", pullHeadSHA, 1, "failure")
	s.seed(t, 25, "Unit", pullHeadSHA, 1, "failure")
	s.comment(t, 3, "@humagen watch")
	await(t, s.p, ciRunID(pullHeadSHA), runs.Completed)
	for _, workflow := range []int{24, 25} {
		s.fails(t, fmt.Sprintf("late-%d", workflow), pullHeadSHA, workflow, 1)
		if s.started(fmt.Sprintf("%s/%d", pullHeadSHA, workflow)) {
			t.Errorf("the run was not given the failure of %d", workflow)
		}
	}
}

// A watch asked for again after a stop goes on where the commit is: the one
// rerun was made, and its failure is reported.
func TestAWatchAskedForAgainRemembersTheRerun(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.seed(t, 21, "CI", pullHeadSHA, 1, "failure")
	s.seed(t, 22, "Lint", pullHeadSHA, 1, "failure")
	s.comment(t, 1, "@humagen watch")
	_, req := s.ciTurn(t, pullHeadSHA)
	if err := s.rerun(t, req, 21); err != nil {
		t.Fatal(err)
	}
	s.comment(t, 2, "@humagen stop")
	s.comment(t, 3, "@humagen watch")
	if err := s.rerun(t, req, 22); !errors.Is(err, operations.ErrDenied) {
		t.Errorf("a second rerun on the commit = %v", err)
	}
	s.fails(t, "again", pullHeadSHA, 21, 2)
	if !s.started(pullHeadSHA + "/rerun") {
		t.Error("the rerun failed too, and nothing reported it")
	}
}

// GitHub may deliver a comment again, long after later ones. A command it
// repeats does not undo what somebody asked since.
func TestARepeatedCommandChangesNothing(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	watched := func() bool {
		_, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7)
		return ok
	}
	s.comment(t, 1, "@humagen watch")
	s.comment(t, 2, "@humagen stop")
	s.comment(t, 1, "@humagen watch")
	if watched() {
		t.Fatalf("a repeated watch undid the stop; said %q", s.says())
	}
	s.comment(t, 3, "@humagen watch")
	s.comment(t, 2, "@humagen stop")
	if !watched() || len(s.says()) != 3 {
		t.Fatalf("a repeated stop ended the watch: %v; said %q", !watched(), s.says())
	}
}

// Whoever asked first keeps the watch while they still may have it. Someone
// who may takes it over from a person who no longer can write, for whom no
// fix would be pushed.
func TestAWriterTakesOverAWatchItsHolderMayNotHave(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	holder := func() string {
		w, _ := s.p.PullWatchOf(tenant, "gh", "acme/site", 7)
		return w.By
	}
	s.comment(t, 1, "@humagen watch")
	s.commentBy(t, 2, "bob", 77, "@humagen watch")
	if got := holder(); got != "ana" {
		t.Fatalf("bob took ana's watch: it is %q's", got)
	}
	s.app.writes = func(id int64) (bool, error) { return id != 583231, nil }
	s.commentBy(t, 3, "bob", 77, "@humagen watch")
	if got := holder(); got != "bob" {
		t.Fatalf("the watch acts for %q, who cannot write", got)
	}
}

// A watch is said to hold only where its work can be filed: in a project the
// repository was linked to, for its people, and where the code agent may
// work.
func TestAWatchIsRefusedWhereItsWorkCannotBeFiled(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	if _, err := s.p.SourceLinks.Put(tenant, sourcelinks.Rule{ID: "site", Provider: "github", Attribute: "repository", Pattern: "acme/site", Project: "site", Mode: sourcelinks.Auto}); err != nil {
		t.Fatal(err)
	}
	s.comment(t, 1, "@humagen watch")
	if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, "this repository is linked to a project") != 1 {
		t.Fatalf("watched for someone the project does not let in: %v; said %q", ok, s.says())
	}
	if _, err := s.p.People.Seen(tenant, people.Sighting{Subject: "ana", Name: "Ana", Source: people.SignIn}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.p.Accounts.Link(tenant, accounts.Account{Surface: accounts.GitHub, ID: "583231", Login: "ana", Subject: "ana"}); err != nil {
		t.Fatal(err)
	}
	ada := auth.Principal{Subject: "ada", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	site, _ := s.p.Projects.Tree(tenant).Get("site")
	if _, err := s.p.SetProjectMembers(t.Context(), ada, "site", site.Version, append(slices.Clone(site.Members), projects.Entry{Who: "ana", Role: projects.Member})); err != nil {
		t.Fatal(err)
	}
	setAgents(t, s.p, "site", platform.AgentsInput{Enable: []string{}, Allow: []string{"lead"}})
	s.comment(t, 2, "@humagen watch")
	if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, "@coder may not work in the project") != 1 {
		t.Fatalf("watched where the code agent may not work: %v; said %q", ok, s.says())
	}
	setAgents(t, s.p, "site", platform.AgentsInput{Enable: []string{}, Allow: []string{"lead", platform.BuiltinCoder}})
	s.comment(t, 3, "@humagen watch")
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	if s.said(t, "I am watching") != 1 || !s.started(pullHeadSHA) {
		t.Fatalf("a member's watch started nothing; said %q", s.says())
	}
}

// A failure the watch can start nothing for is left to the repository's own
// rules, so somebody still hears of it.
func TestARuleAnswersForAFailureTheWatchCannotWorkOn(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, func(c *clients.Client) {
		c.Agents = append(c.Agents, "lead")
		c.GitHub.Automations = []clients.GitHubAutomation{{Name: "ci", Event: "workflow_run", Action: "completed", Conclusion: "failure", Repository: "acme/site", Agent: "lead", Instructions: "Explain the failure."}}
	})
	rule := func(workflow int) bool {
		_, err := s.p.Runs.Get(tenant, runtime.RunID(tenant, fmt.Sprintf("automation/gh/workflow-%d-1/ci", workflow)))
		return err == nil
	}
	ana := `{"login":"ana","id":583231,"type":"User"}`
	s.comment(t, 1, "@humagen watch")
	s.failsFor(t, "f1", pullHeadSHA, 21, 1, ana)
	if !s.started(pullHeadSHA) || rule(21) {
		t.Fatalf("the watch answered: %v, and the rule: %v", s.started(pullHeadSHA), rule(21))
	}
	setAgents(t, s.p, "site", platform.AgentsInput{Enable: []string{}, Allow: []string{"lead"}})
	next := strings.Repeat("4", 40)
	s.failsFor(t, "f2", next, 31, 1, ana)
	if s.started(next) || !rule(31) {
		t.Fatalf("the watch answered: %v, and the rule: %v", s.started(next), rule(31))
	}
}

// A watch needs both events: a workflow's result starts work, and a push by
// a person or a close ends what a watch counts, or the watch.
func TestAWatchNeedsTheEventsItReliesOn(t *testing.T) {
	for missing, want := range map[string]string{"workflow_run": "does not take workflow results", "pull_request": "does not take pull request events"} {
		s := watchStage(t, reposettings.CIFixesFix, func(c *clients.Client) {
			events := slices.DeleteFunc([]string{"issue_comment", "pull_request", "workflow_run"}, func(e string) bool { return e == missing })
			c.Capabilities = &clients.Capabilities{Events: events, Actions: []string{platform.ToolGitHubPushPR}, DeliverOutcomes: true}
		})
		s.comment(t, 1, "@humagen watch")
		if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, want) != 1 {
			t.Errorf("without %s: watched %v; said %q", missing, ok, s.says())
		}
	}
}

// A code agent somebody changed keeps the tools it had. One that cannot read
// what failed is not said to watch, and a run is told only what it can do.
func TestAWatchNeedsACodeAgentThatReadsCI(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	revise := func(tools ...string) {
		t.Helper()
		have, err := s.p.Agents.Get(t.Context(), tenant, platform.BuiltinCoder, 0)
		if err != nil {
			t.Fatal(err)
		}
		spec := have.Spec.Clone()
		spec.Tools = tools
		if _, err := s.p.Agents.Revise(t.Context(), tenant, spec, have.Rev, "ada"); err != nil {
			t.Fatal(err)
		}
	}
	revise("github_workflow_status", platform.ToolGitHubPushPR)
	s.comment(t, 1, "@humagen watch")
	if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, "@coder was changed in this workspace and has no `github_ci_log` tool") != 1 {
		t.Fatalf("watched %v; said %q", ok, s.says())
	}
	revise("github_workflow_status", platform.ToolGitHubCILog)
	s.comment(t, 2, "@humagen watch")
	if s.said(t, "I push nothing here") != 1 {
		t.Fatalf("an agent that cannot push: said %q", s.says())
	}
	s.fails(t, "f1", pullHeadSHA, 21, 1)
	if run, _ := s.ciTurn(t, pullHeadSHA); strings.Contains(run.Text, platform.ToolGitHubPushPR) || strings.Contains(run.Text, platform.ToolGitHubRerunCI) {
		t.Fatalf("the run was told of tools it lacks: %q", run.Text)
	}
}

// A rerun is made for the person who asked for the watch, so GitHub is asked
// whether they can still write. One refused for that is not spent.
func TestARerunNeedsItsWatchersWriteAccess(t *testing.T) {
	s := watchStage(t, reposettings.CIFixesFix, nil)
	s.seed(t, 21, "CI", pullHeadSHA, 1, "failure")
	s.comment(t, 1, "@humagen watch")
	_, req := s.ciTurn(t, pullHeadSHA)
	for name, writes := range map[string]func(int64) (bool, error){
		"no access": func(id int64) (bool, error) { return id != 583231, nil },
		"no answer": func(int64) (bool, error) { return false, errors.New("timeout") },
	} {
		s.app.writes = writes
		if err := s.rerun(t, req, 21); !errors.Is(err, operations.ErrDenied) || !strings.Contains(err.Error(), "@ana") {
			t.Errorf("%s: the rerun = %v", name, err)
		}
	}
	if got, _ := s.app.WorkflowRun(t.Context(), pull7, 21); got.Attempt != 1 {
		t.Fatalf("the workflow was rerun: %+v", got)
	}
	s.app.writes = nil
	if err := s.rerun(t, req, 21); err != nil {
		t.Fatalf("the rerun with access back: %v", err)
	}
}

// A pull request whose failures would start nothing is not said to be
// watched: a fork's, whose repository may be gone, and a closed one.
func TestAWatchThatCouldDoNothingIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		head func(*github.PullHead)
		want string
	}{
		"a fork":     {func(h *github.PullHead) { h.Repository = "mallory/site" }, "it comes from a fork"},
		"a closed":   {func(h *github.PullHead) { h.State = "closed" }, "it is not open"},
		"a gone one": {func(h *github.PullHead) { h.Repository = "" }, "it comes from a fork"},
	} {
		s := watchStage(t, reposettings.CIFixesFix, nil)
		s.app.head = tc.head
		s.comment(t, 1, "@humagen watch")
		if _, ok := s.p.PullWatchOf(tenant, "gh", "acme/site", 7); ok || s.said(t, tc.want) != 1 {
			t.Errorf("%s: watched %v; said %q", name, ok, s.says())
		}
	}
}
