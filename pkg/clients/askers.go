package clients

import (
	"encoding/json"
	"slices"
	"strings"
)

// writeAccess are the author associations GitHub gives people who may write
// to a repository: its owner, a member of its organization, and an outside
// collaborator.
var writeAccess = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// GitHubAsker reads who asks through a signature-verified GitHub delivery,
// and whether they may: a comment's or a review's author, a pull request's
// or an issue's author, or who requested a review. They may when GitHub says
// they can write to the repository (owner, member or collaborator) or the
// client maps them to a person, and, when the client names askers, they are
// one of them. A delivery nobody asks through (a push, a check run) is
// allowed. why says why someone may not.
func (c Client) GitHubAsker(kind string, body []byte) (login string, allowed bool, why string) {
	return c.GitHubAskerLinked(kind, body, nil)
}

// GitHubAskerLinked is GitHubAsker where linked also reports whether a
// GitHub user id is a person in the client's workspace, as the people map
// does for a login: a linked account. Nil links nobody.
func (c Client) GitHubAskerLinked(kind string, body []byte, linked func(id int64) bool) (login string, allowed bool, why string) {
	if c.Surface != GitHub || c.GitHub == nil {
		return "", true, ""
	}
	type author struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Association string `json:"author_association"`
	}
	var p struct {
		Action string `json:"action"`
		Sender struct {
			Login string `json:"login"`
		} `json:"sender"`
		Comment     author `json:"comment"`
		Review      author `json:"review"`
		Issue       author `json:"issue"`
		PullRequest author `json:"pull_request"`
	}
	if json.Unmarshal(body, &p) != nil {
		return "", false, "the payload could not be read"
	}
	var who author
	switch kind {
	case "issue_comment", "pull_request_review_comment":
		who = p.Comment
	case "pull_request_review":
		who = p.Review
	case "issues":
		who = p.Issue
	case "pull_request":
		if p.Action == "review_requested" {
			// Only people with write access may request a review.
			who.User.Login, who.Association = p.Sender.Login, "COLLABORATOR"
			break
		}
		who = p.PullRequest
	default:
		return "", true, ""
	}
	login = who.User.Login
	if login == "" {
		return "", false, "it names nobody who asks"
	}
	mapped := c.GitHub.People[login] != "" || linked != nil && linked(GitHubAskerID(kind, body))
	if !mapped && !slices.Contains(writeAccess, who.Association) {
		return login, false, login + " has no write access to the repository (" + strings.ToLower(cmpOr(who.Association, "none")) + ")"
	}
	if len(c.GitHub.Askers) > 0 && !slices.ContainsFunc(c.GitHub.Askers, func(a string) bool { return strings.EqualFold(a, login) }) {
		return login, false, login + " is not one of the client's askers"
	}
	return login, true, ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// GitHubAskerID is the GitHub user ID of who asks through a
// signature-verified payload, as GitHubAsker reads their login: a comment's
// or a review's author, a pull request's or an issue's author, or who
// requested a review. It is 0 for any other payload, or one that names no
// ID.
func GitHubAskerID(kind string, body []byte) int64 {
	type user struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	var p struct {
		Action string `json:"action"`
		Sender struct {
			ID int64 `json:"id"`
		} `json:"sender"`
		Comment     user `json:"comment"`
		Review      user `json:"review"`
		Issue       user `json:"issue"`
		PullRequest user `json:"pull_request"`
	}
	if json.Unmarshal(body, &p) != nil {
		return 0
	}
	switch kind {
	case "issue_comment", "pull_request_review_comment":
		return p.Comment.User.ID
	case "pull_request_review":
		return p.Review.User.ID
	case "issues":
		return p.Issue.User.ID
	case "pull_request":
		if p.Action == "review_requested" {
			return p.Sender.ID
		}
		return p.PullRequest.User.ID
	}
	return 0
}
