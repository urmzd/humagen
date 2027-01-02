package clients

import (
	"encoding/json"
	"strings"

	"github.com/urmzd/humagen/pkg/trigger"
)

// The commands for one pull request, said to the trigger and nothing else:
// "@humagen watch" has its CI watched, "@humagen ready" has a report kept of
// what is left before it can be merged, and "@humagen stop" ends both.
const (
	WatchCommand = "watch"
	ReadyCommand = "ready"
	StopCommand  = "stop"
)

// PullCommand is one of those commands, as a signature-verified comment on
// a pull request gave it. It holds only bounded identifiers.
type PullCommand struct {
	// Repository is "owner/repo" as GitHub spells it.
	Repository string
	Number     int
	// Comment is the comment's id, so a redelivery is known.
	Comment int64
	// Command is WatchCommand, ReadyCommand or StopCommand.
	Command string
}

// PullCommand reads a new comment on a pull request that is one of the
// commands: the whole message, addressed by a trigger that opens it.
// "@humagen watch out for the cache" is a request for an agent, and so is a
// command the message only shows or quotes.
func (c Client) PullCommand(kind string, body []byte) (PullCommand, bool) {
	if kind != "issue_comment" && kind != "pull_request_review_comment" {
		return PullCommand{}, false
	}
	repo, number, ok := c.MentionOnPullRequest(kind, body)
	if !ok {
		return PullCommand{}, false
	}
	var p struct {
		Action  string `json:"action"`
		Comment struct {
			ID   int64  `json:"id"`
			Body string `json:"body"`
		} `json:"comment"`
	}
	if json.Unmarshal(body, &p) != nil || p.Action != "created" || p.Comment.ID <= 0 {
		return PullCommand{}, false
	}
	said, plain := trigger.Said(p.Comment.Body)
	if !plain {
		return PullCommand{}, false
	}
	ask, ok := trigger.Read(said, c.Triggers(), nil)
	if !ok {
		return PullCommand{}, false
	}
	switch word := strings.ToLower(strings.TrimRight(strings.TrimSpace(ask.Text), ".!?")); word {
	case WatchCommand, ReadyCommand, StopCommand:
		return PullCommand{Repository: repo, Number: number, Comment: p.Comment.ID, Command: word}, true
	}
	return PullCommand{}, false
}

// CIFailure is a GitHub Actions run that failed on a pull request's head.
// It holds only bounded identifiers, never a title, a branch or a log.
type CIFailure struct {
	// Repository is "owner/repo" as GitHub spells it.
	Repository string
	Number     int
	SHA        string
	// Workflow is the workflow run's id, and Attempt which try of it failed.
	Workflow int64
	Attempt  int
}

// MatchCIFailure reads a signature-verified workflow_run payload and reports
// a failure on the head of one pull request whose branch is in the same
// repository, so never a fork's. Unlike an event rule it also takes one of a
// workflow that runs on push, which GitHub names the branch's open pull
// requests on, and a failure the app's own commit caused: who may act on it is decided by the
// pull request's watch, which counts the app's commits, and not by who
// pushed.
func (c Client) MatchCIFailure(kind string, body []byte) (CIFailure, bool) {
	if kind != "workflow_run" || c.Surface != GitHub || !c.Enabled || c.GitHub == nil || !c.AllowsEvent(kind) {
		return CIFailure{}, false
	}
	var p struct {
		Action     string `json:"action"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Workflow workflowEvent `json:"workflow_run"`
	}
	if json.Unmarshal(body, &p) != nil || p.Action != "completed" || !p.Workflow.eligible(p.Repository.FullName, "pull_request", "push") {
		return CIFailure{}, false
	}
	owner, _, _ := strings.Cut(p.Repository.FullName, "/")
	if !repoPattern.MatchString(p.Repository.FullName) || !c.Serves(owner) {
		return CIFailure{}, false
	}
	w := p.Workflow
	return CIFailure{Repository: p.Repository.FullName, Number: w.PullRequests[0].Number, SHA: strings.ToLower(w.HeadSHA), Workflow: w.ID, Attempt: w.RunAttempt}, true
}

// PersonPushed reads a signature-verified pull_request payload and reports
// a push a person made to an open pull request. A push of the app's, any
// other bot's, or an account that stands for an agent (Bots) is none.
func (c Client) PersonPushed(kind string, body []byte) (repo string, number int, ok bool) {
	repo, number, _, ok = c.PullPushed(kind, body)
	if !ok {
		return "", 0, false
	}
	var p struct {
		Sender struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"sender"`
	}
	if json.Unmarshal(body, &p) != nil || p.Sender.Type != "User" || p.Sender.Login == "" || strings.EqualFold(p.Sender.Login, c.GitHub.Login) {
		return "", 0, false
	}
	for bot := range c.Bots {
		if strings.EqualFold(p.Sender.Login, bot) {
			return "", 0, false
		}
	}
	return repo, number, true
}

// PullClosed reads a signature-verified pull_request payload and reports a
// pull request that was merged or closed.
func (c Client) PullClosed(kind string, body []byte) (repo string, number int, ok bool) {
	if c.Surface != GitHub || !c.Enabled || c.GitHub == nil || kind != "pull_request" {
		return "", 0, false
	}
	var p struct {
		Action     string `json:"action"`
		Number     int    `json:"number"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &p) != nil || p.Action != "closed" || p.Number <= 0 || !repoPattern.MatchString(p.Repository.FullName) {
		return "", 0, false
	}
	owner, _, _ := strings.Cut(p.Repository.FullName, "/")
	return p.Repository.FullName, p.Number, c.Serves(owner)
}
