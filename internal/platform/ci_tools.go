package platform

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/state"
)

// The tools of a run a failing check started (ci_watch.go), offered to no
// other run: why a job failed, and one rerun of a failure the pull request
// did not cause. A fix is pushed with github_push_pr_branch, which holds
// such a run to the rules below as well as its own.

const (
	// ToolGitHubCILog reads the end of a failed job's log.
	ToolGitHubCILog = "github_ci_log"
	// ToolGitHubRerunCI reruns the failed workflow once.
	ToolGitHubRerunCI = "github_rerun_ci"
)

// What a fix nobody asked for by hand may be. A larger one is proposed, for
// a person to ask for.
const (
	// MaxCIFixFiles is how many files it changes.
	MaxCIFixFiles = 5
	// MaxCIFixLines is how many lines it adds and removes together.
	MaxCIFixLines = 200
)

// errNoCIRun refuses the tools to any other run.
var errNoCIRun = fmt.Errorf("%w: only a run a failing check started on a watched pull request does this", operations.ErrDenied)

// ciSessionOf is the watched pull request a run works on the CI of, read
// now, or why there is none. The commit is the one that failed.
func (p *Platform) ciSessionOf(tenant, runID, agent string) (pullSession, error) {
	s, err := p.pullPlaceOf(tenant, runID, agent)
	if err != nil {
		return pullSession{}, err
	}
	if s.watched == "" {
		return pullSession{}, errNoCIRun
	}
	return s, nil
}

// ciToolOffered offers the tools to a run a failing check started. The
// platform's agents are not told of them in any other (withCITools).
func (p *Platform) ciToolOffered(turn *ToolTurn) error {
	if _, err := p.ciSessionOf(turn.Request.Tenant, turn.Request.RunID, turn.Request.Agent()); err != nil {
		return &notOffered{err: err, note: "Only a run a failing check started on a watched pull request has it."}
	}
	return nil
}

// errNoRerun refuses a rerun through a connection that does not rerun.
var errNoRerun = pushDenied("this GitHub connection does not rerun workflows")

// rerunsCI reports whether a watched pull request's failed workflow may be
// rerun through c: its actions allow it, and api can.
func rerunsCI(c clients.Client, api github.WorkflowAPI) bool {
	return api != nil && c.AllowsAction(ToolGitHubRerunCI)
}

// rerunCIOffered offers the rerun to such a run while its connection reruns.
func (p *Platform) rerunCIOffered(turn *ToolTurn) error {
	if err := p.ciToolOffered(turn); err != nil {
		return err
	}
	s, err := p.ciSessionOf(turn.Request.Tenant, turn.Request.RunID, turn.Request.Agent())
	if err == nil && !rerunsCI(s.client, s.workflows) {
		return &notOffered{err: errNoRerun, note: "Do not rerun CI. Say in your reply when a rerun may pass, so a person can."}
	}
	return nil
}

// ciLogTool reads why a job of the failed commit failed.
func (p *Platform) ciLogTool(req runtime.Request) sdktypes.Tool {
	params := schema([]string{"job_id"}, nil)
	params.Properties["job_id"] = sdktypes.PropertyDef{Type: sdktypes.SchemaInteger, Description: "A failed job's id, from github_workflow_status with jobs"}
	return &sdktypes.ToolFunc{Def: sdktypes.ToolDef{
		Name:        ToolGitHubCILog,
		Description: "Read the end of a failed GitHub Actions job's log on the commit this run works on, up to just after its last error.",
		Parameters:  params,
	}, Fn: func(ctx context.Context, args map[string]any) (string, error) {
		s, err := p.ciSessionOf(req.Tenant, req.RunID, req.Agent())
		if err != nil {
			return "", err
		}
		if s.logs == nil {
			return "", errors.New("this GitHub connection does not read job logs")
		}
		job, err := positiveArg(args, "job_id")
		if err != nil {
			return "", err
		}
		log, err := s.logs.JobLog(ctx, s.ref, job, s.watched)
		if err != nil {
			return "", err
		}
		b := newReadBlock(utf8.RuneCountInString(log.Log) + 1000)
		b.write("Job: " + strings.Join(strings.Fields(log.Name), " ") + "\n")
		if log.Cut {
			b.write("(earlier lines left out)\n")
		}
		b.fenced("text", log.Log)
		return b.wrap(fmt.Sprintf("The log of job %d on commit %s.", job, short(s.watched)), readNonce()), nil
	}}
}

// rerunCITool reruns a failed workflow of the failed commit, once.
func (p *Platform) rerunCITool(req runtime.Request, action func(event.Action) error) sdktypes.Tool {
	params := schema([]string{"run_id"}, nil)
	params.Properties["run_id"] = sdktypes.PropertyDef{Type: sdktypes.SchemaInteger, Description: "The failed workflow run's id"}
	return &sdktypes.ToolFunc{Def: sdktypes.ToolDef{
		Name:        ToolGitHubRerunCI,
		Description: "Rerun a failed GitHub Actions run on the commit this run works on, when the pull request's change did not cause the failure. It works once for each commit. If it fails again you are started again to report it.",
		Parameters:  params,
	}, Fn: func(ctx context.Context, args map[string]any) (string, error) {
		s, err := p.ciSessionOf(req.Tenant, req.RunID, req.Agent())
		if err != nil {
			return "", err
		}
		if !rerunsCI(s.client, s.workflows) {
			return "", errNoRerun
		}
		id, err := positiveArg(args, "run_id")
		if err != nil {
			return "", err
		}
		run, err := s.workflows.WorkflowRun(ctx, s.ref, id)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(run.HeadSHA, s.watched) {
			return "", fmt.Errorf("%w: that workflow run is for another commit", operations.ErrDenied)
		}
		if run.Status != "completed" || run.Conclusion != "failure" {
			return "", fmt.Errorf("%w: that workflow run has not failed", operations.ErrDenied)
		}
		// The rerun is made for whoever asked for the watch, as a push is.
		may, err := writesNow(ctx, s.api, s.ref, s.askerID)
		if err != nil {
			return "", fmt.Errorf("%w: GitHub did not say whether @%s can still write to %s, so CI was not rerun: %w", operations.ErrDenied, s.asker, s.repo(), err)
		}
		if !may {
			return "", pushDenied(fmt.Sprintf("@%s, who asked for the watch, cannot write to %s now, so CI was not rerun", s.asker, s.repo()))
		}
		// Claimed before GitHub is asked for it, so two calls rerun once.
		err = p.updateWatch(req.Tenant, s.client.ID, s.repo(), s.ref.Number, func(w *PullWatch) error {
			switch {
			case w.Head != s.watched:
				return fmt.Errorf("%w: the pull request has a newer commit", operations.ErrDenied)
			case w.Rerun != 0 || run.Attempt > 1:
				return fmt.Errorf("%w: CI was already rerun on this commit. Report the failure instead", operations.ErrDenied)
			}
			w.Rerun, w.Attempt = run.ID, run.Attempt
			return nil
		})
		if errors.Is(err, state.ErrNotFound) {
			return "", pushDenied("this pull request is no longer watched")
		}
		if err != nil {
			return "", err
		}
		project, person := p.operationPlace(req)
		if person == "" {
			person = "agent:" + req.Agent()
		}
		attempt, err := p.BeginAudit(auth.Principal{Tenant: req.Tenant, Subject: person}, audit.Change{
			Action: "client.action", Resource: "client", ID: s.client.ID, Scope: "project", Project: project, Agent: req.Agent(), Thread: s.run.Thread,
			After: map[string]string{"action": ToolGitHubRerunCI, "repository": s.repo(), "pull_request": strconv.Itoa(s.ref.Number), "asker": s.asker, "head": s.watched, "workflow_run": strconv.FormatInt(run.ID, 10)},
		})
		if err != nil {
			return "", err
		}
		// The claim stays when GitHub's answer is lost: the rerun may have
		// started.
		again, err := s.workflows.RerunWorkflow(ctx, s.ref, run.ID, s.watched, run.Attempt)
		if done := attempt.Finish(err); done != nil {
			p.LogAuditCompletionFailure(done)
		}
		if err != nil {
			return "", fmt.Errorf("the rerun was not confirmed, and is not tried again: %w", err)
		}
		if action != nil {
			_ = action(event.Action{Name: ToolGitHubRerunCI, Summary: fmt.Sprintf("Reran workflow run %d on %s", run.ID, s.repo())})
		}
		return fmt.Sprintf("GitHub took the rerun of workflow run %d after attempt %d: %s. Its result is not known yet. Do not wait for it.", run.ID, run.Attempt, again.URL), nil
	}}
}

// positiveArg reads a whole number above zero, as JSON or as text.
func positiveArg(args map[string]any, name string) (int64, error) {
	var n int64
	switch v := args[name].(type) {
	case float64:
		if v == float64(int64(v)) {
			n = int64(v)
		}
	case int:
		n = int64(v)
	case int64:
		n = v
	case string:
		n, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	}
	if n <= 0 {
		return 0, fmt.Errorf("%w: %s is a number above zero", ErrSandbox, name)
	}
	return n, nil
}

// ciFixAllowed holds a fix nobody asked for by hand to what one may be:
// small, with nothing deleted and no change to how CI itself runs.
func ciFixAllowed(c pullChange) error {
	if len(c.changes.Files) > MaxCIFixFiles || c.lines > MaxCIFixLines {
		lines := strconv.Itoa(c.lines)
		if c.lines > MaxCIFixLines {
			lines = "more than " + strconv.Itoa(MaxCIFixLines)
		}
		return pushDenied(fmt.Sprintf("it changes %d files and %s lines, and a fix nobody asked for by hand changes at most %d files and %d lines", len(c.changes.Files), lines, MaxCIFixFiles, MaxCIFixLines))
	}
	for _, f := range c.changes.Files {
		if f.Delete {
			return pushDenied("it deletes " + f.Path + ", which only a person may ask for")
		}
		if strings.HasPrefix(strings.ToLower(f.Path), ".github/") {
			return pushDenied("it changes " + f.Path + ", which decides how CI runs, so only a person may ask for it")
		}
	}
	return nil
}

// ciCheck runs the command that proves a fix in the run's sandbox, from the
// working directory, and refuses the push unless it exits 0.
func (p *Platform) ciCheck(ctx context.Context, req runtime.Request, command string) error {
	if command == "" {
		return pushDenied("a fix nobody asked for by hand names check, the command that proves it")
	}
	claim, ok := isolation.RunFrom(ctx)
	if !ok || !claim.Isolated() {
		return fmt.Errorf("%w: a check runs only in an isolated sandbox", ErrUnisolated)
	}
	inst, files, unlock, err := p.workingInstance(ctx, req, claim)
	if err != nil {
		return fmt.Errorf("%w: the run's sandbox could not start: %w", ErrSandbox, err)
	}
	defer unlock()
	out := &tail{max: 4 << 10}
	st, err := inst.Exec(ctx, isolation.Command{Argv: []string{"sh", "-c", command}, Timeout: ShellTimeout, In: isolation.Workload}, isolation.Stdio{Stdout: out, Stderr: out})
	if err != nil {
		return pushDenied("its check did not finish: " + err.Error())
	}
	if files != nil {
		if err := files.checkpoint(ctx, inst, false, p.now()); err != nil {
			return fmt.Errorf("%w: the check exited %d but checkpointing failed: %w", ErrSandbox, st.Code, err)
		}
	}
	if st.Code != 0 {
		return pushDenied(fmt.Sprintf("its check failed (exit %d):\n%s", st.Code, out.String()))
	}
	return nil
}
