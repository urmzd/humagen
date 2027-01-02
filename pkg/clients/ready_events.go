package clients

import (
	"encoding/json"
	"strings"
)

// PullChange is what a delivery says may have changed about how close to its
// merge a pull request is. It holds only bounded identifiers.
type PullChange struct {
	// Repository is "owner/repo" as GitHub spells it.
	Repository string
	// Numbers are the pull requests it names, and Head the commit a workflow
	// run was for: a fork's run names no pull request.
	Numbers []int
	Head    string
	// Merged says a pull request was merged, so its base moved under every
	// other one.
	Merged bool
}

// PullChanged reads a signature-verified payload and reports what it may
// have changed, whoever caused it.
func (c Client) PullChanged(kind string, body []byte) (PullChange, bool) {
	if c.Surface != GitHub || !c.Enabled || c.GitHub == nil {
		return PullChange{}, false
	}
	switch kind {
	case "pull_request", "pull_request_review", "pull_request_review_thread", "pull_request_review_comment", "workflow_run":
	default:
		return PullChange{}, false
	}
	type numbered struct {
		Number int  `json:"number"`
		Merged bool `json:"merged"`
	}
	var p struct {
		Action     string `json:"action"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		PullRequest *numbered `json:"pull_request"`
		Workflow    struct {
			HeadSHA string     `json:"head_sha"`
			Pulls   []numbered `json:"pull_requests"`
		} `json:"workflow_run"`
	}
	if json.Unmarshal(body, &p) != nil || !repoPattern.MatchString(p.Repository.FullName) {
		return PullChange{}, false
	}
	if owner, _, _ := strings.Cut(p.Repository.FullName, "/"); !c.Serves(owner) {
		return PullChange{}, false
	}
	out := PullChange{Repository: p.Repository.FullName}
	if kind == "workflow_run" {
		if !fullSHA(p.Workflow.HeadSHA) {
			return PullChange{}, false
		}
		out.Head = strings.ToLower(p.Workflow.HeadSHA)
		for _, pull := range p.Workflow.Pulls {
			if pull.Number > 0 {
				out.Numbers = append(out.Numbers, pull.Number)
			}
		}
		return out, true
	}
	if p.PullRequest == nil || p.PullRequest.Number <= 0 {
		return PullChange{}, false
	}
	out.Numbers = []int{p.PullRequest.Number}
	out.Merged = kind == "pull_request" && p.Action == "closed" && p.PullRequest.Merged
	return out, true
}
