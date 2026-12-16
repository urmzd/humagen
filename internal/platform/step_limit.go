package platform

import (
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
)

// Step limits. A step is one model call of a turn that calls tools, so an
// agent that reads ten files and answers takes eleven. Each step sends the
// turn's whole context again, so the limit bounds a turn's cost as well as
// its time; a budget still bounds what a workspace spends across runs.
const (
	// DefaultMaxSteps is the limit of an agent that sets no max_steps.
	// The Humagen SDK's own default of 10 stopped reviewers that read their context,
	// the checks and five files before they could answer.
	DefaultMaxSteps = 16
	// ReviewerMaxSteps is the limit the reviewers ship with. A review reads
	// its context and checks (two steps) and one file per step, then
	// answers: the median pull request here changes 10 files and the
	// 75th percentile 21, so 32 covers most reviews with room for a
	// specialist or two.
	ReviewerMaxSteps = 32
	// AnalystMaxSteps is the limit the analyst ships with: a report reads
	// several summaries and failures before it answers.
	AnalystMaxSteps = 20
)

// stepLimitPrompt is what an agent at its step limit is told when it is
// asked for its answer with its tools withheld. The host also marks the
// answer, so a model that ignores the words still cannot pass it off as
// finished work.
const stepLimitPrompt = "You have reached the step limit for this request, so your tools are off. " +
	"Answer now from what you have already found. Say plainly that you stopped at your step limit " +
	"and that the work may be incomplete, and name what you did not get to. " +
	"Do not claim anything you did not check."

// wrapUpPrompt is what an agent is told at its last step before the step
// limit. That step offers only submit_review, when the run has it, so a
// review run can still submit what it found; any other agent is offered no
// tools and answers. The host marks the answer, and a review submitted at
// that step never approves, so a model that ignores the words still cannot
// pass the work off as finished.
const wrapUpPrompt = "This is your last step before your step limit. " +
	"If you were asked for a review, call submit_review now with what you have found, " +
	"and say in the summary what you did not get to read. " +
	"Otherwise answer now from what you have already found: say plainly that you stopped at your step limit, " +
	"and name what you did not get to. Do not claim anything you did not check."

// stepLimitOptions are the options every native turn runner is built with
// for its step limit: the platform's default, a wrap-up step before the
// limit that offers only submit_review, and a forced answer at the limit
// instead of a failure.
func stepLimitOptions() []native.Option {
	return []native.Option{
		native.WithMaxIter(DefaultMaxSteps),
		native.WithWrapUp(wrapUpPrompt, ToolSubmitReview),
		native.WithForceFinal(stepLimitPrompt),
	}
}

// failsAtStepLimit reports whether an agent's run fails at its step limit
// instead of answering. The approval agent's answer decides a tool call; a
// decision made without finishing its checks is not one, so the call waits
// for a person instead.
func failsAtStepLimit(s wire.AgentSpec) bool {
	return wire.NormalizeName(s.Name) == BuiltinApprover
}
