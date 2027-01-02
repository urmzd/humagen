package platform

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
)

// A command outside the sandbox (RFC 0024). The host sandbox refuses some of
// what a person's work needs, such as a commit or a download. An agent may
// then ask for one command to run on the machine itself. A person approves
// the exact command and directory, every time: no policy, standing answer or
// approval agent answers for them.

const (
	outsideAsk = "Run this command outside the sandbox, on your machine, in "

	outsideNote      = " The sandbox cannot write .git, HEAD or editor and agent settings, so git add, commit, checkout and clone fail in it. When a command needs what the sandbox refuses, call shell again with outside set to \"true\": the person is asked to allow that exact command."
	outsideParameter = "Set to \"true\" to run the command outside the sandbox, after the person allows it. Use it only with command, and only when the sandbox refused what the command needs."
)

// outsideEnv are the server's variables a command outside the sandbox gets:
// what a person's own shell needs to find and sign its work. The server's
// keys are not among them.
var outsideEnv = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "LANG", "LC_ALL", "TMPDIR", "SSH_AUTH_SOCK"}

type outsideCommand struct{ person, dir, command, prompt string }

// asksOutside reports whether a call asks to leave the sandbox. A model that
// fills in every parameter says no with "false" or nothing; anything else asks.
func asksOutside(args map[string]any) bool {
	said, ok := args["outside"]
	if !ok || said == nil {
		return false
	}
	switch s := strings.ToLower(strings.TrimSpace(fmt.Sprint(said))); s {
	case "", "false":
		return false
	default:
		return true
	}
}

// systemPath is where the system keeps its own programs.
const systemPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// outsidePath is path without what a sandboxed command in dir could have put
// a program in: relative entries, and directories in or leading into dir. A
// person approves "git", not a git the agent wrote. With nothing left it is
// the system's own: a shell with an empty PATH looks in the directory it is
// in, and one with none may.
func outsidePath(path, dir string) string {
	in := strings.ToLower(dir) + string(filepath.Separator)
	var kept []string
	for _, entry := range filepath.SplitList(path) {
		if !filepath.IsAbs(entry) {
			continue
		}
		real, err := filepath.EvalSymlinks(entry)
		if err != nil || strings.HasPrefix(strings.ToLower(real)+string(filepath.Separator), in) {
			continue
		}
		kept = append(kept, entry)
	}
	if len(kept) == 0 {
		return systemPath
	}
	return strings.Join(kept, string(os.PathListSeparator))
}

// outsideCommand is what a call asks to run outside the sandbox, when this
// run may ask: a confined server, a session with a directory, and a person
// at the console who asked for the run.
func (p *Platform) outsideCommand(req runtime.Request, args map[string]any) (outsideCommand, bool) {
	command := arg(args, "command")
	if !p.cfg.SandboxConfined || !req.Park || len(args) != 2 || arg(args, "outside") != "true" || strings.TrimSpace(command) == "" || len(command) > MaxPersonCommand || !slices.Contains(req.Definition.Spec.Tools, ToolShell) {
		return outsideCommand{}, false
	}
	run, err := p.runRecordOf(req.Tenant, req.RunID)
	if err != nil || run.Client != "" || run.Schedule != "" || IsEvaluation(run) || p.foreign(req.Tenant, req.RunID) {
		return outsideCommand{}, false
	}
	person := runs.AskedBy(run)
	dir, err := p.runWorkdir(req.Tenant, req.RunID)
	if err != nil || dir == "" || person == "" {
		return outsideCommand{}, false
	}
	if hidesText(command) || hidesText(dir) {
		return outsideCommand{}, false
	}
	prompt := fmt.Sprintf("%s%s? It can reach the network and everything you can: %s", outsideAsk, asCode(dir), asCode(command))
	if len(prompt) > native.MaxQuestionText {
		return outsideCommand{}, false
	}
	return outsideCommand{person: person, dir: dir, command: command, prompt: prompt}, true
}

// shellApproval holds the shell calls that always wait for a person.
func (p *Platform) shellApproval(call ApprovalCall) (ToolApproval, bool) {
	if !asksOutside(call.Call.Arguments) {
		return p.computerApproval(call)
	}
	target, ok := p.outsideCommand(call.Request, call.Call.Arguments)
	if !ok {
		return ToolApproval{}, false
	}
	return ToolApproval{Mode: ApprovalAlways, Approvers: []string{target.person}, SelfApproval: true, Expires: policyApprovalWait, Prompt: func(ApprovalCall) string { return target.prompt }}, true
}

func (p *Platform) runOutsideCommand(ctx context.Context, req runtime.Request, args map[string]any, action func(event.Action) error) (string, error) {
	target, ok := p.outsideCommand(req, args)
	if !ok {
		return "", fmt.Errorf("%w: a command runs outside the sandbox only from a person's own session with a directory, with command and outside alone, written without invisible characters", operations.ErrDenied)
	}
	info, _ := sdktypes.ToolCallInfoFromContext(ctx)
	if !approvedExactToolCall(req, info.ID, ToolShell, target.person, target.prompt) {
		return "", fmt.Errorf("%w: the person must approve this exact command", operations.ErrDenied)
	}
	inst, err := local.Driver{Log: io.Discard}.Start(ctx, isolate.Spec{Image: "local"})
	if err != nil {
		return "", fmt.Errorf("%w: the command could not start: %w", ErrSandbox, err)
	}
	defer func() { _ = inst.Close(context.WithoutCancel(ctx)) }()
	env := map[string]string{workdirEnv: target.dir}
	for _, name := range outsideEnv {
		if v, ok := os.LookupEnv(name); ok {
			env[name] = v
		}
	}
	env["PATH"] = outsidePath(env["PATH"], target.dir)
	defer p.dirLock(target.dir)()
	out := &tail{max: MaxShellOutput}
	st, err := inst.Exec(ctx, isolate.Command{Argv: []string{"/bin/sh", "-c", workdirCommand(target.command)}, Env: env, Timeout: ShellTimeout}, isolate.Stdio{Stdout: out, Stderr: out})
	if err != nil {
		return "", fmt.Errorf("%w: the command did not finish: %w", ErrSandbox, err)
	}
	if action != nil {
		_ = action(event.Action{Name: ToolShell, Summary: fmt.Sprintf("Ran a command outside the sandbox (exit %d)", st.Code)})
	}
	return fmt.Sprintf("exit %d\n%s", st.Code, out.String()), nil
}
