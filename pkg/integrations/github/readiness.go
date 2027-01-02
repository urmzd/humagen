package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
)

// What stands between a pull request and its merge, as GitHub says now
// (docs/reference/github.md, "The ready report"). It is one GraphQL read of
// GitHub's own verdicts: nothing here is worked out from comments, and no
// text people wrote is read.

// The states GitHub names, as GraphQL spells them.
const (
	PullOpen   = "OPEN"
	PullMerged = "MERGED"

	MergeConflicting = "CONFLICTING"
	MergeUnknown     = "UNKNOWN"

	MergeStateBehind  = "BEHIND"
	MergeStateBlocked = "BLOCKED"

	ReviewsRequired = "REVIEW_REQUIRED"
)

// Bounds on what one read lists.
const (
	readinessThreads   = 100
	readinessReviewers = 10
	readinessReviews   = 20
	readinessTimeout   = 15 * time.Second
)

// PullReadiness is a pull request's own part of what is left before it can
// be merged. Its CI is read apart (WorkflowAPI).
type PullReadiness struct {
	// State is PullOpen, PullMerged or closed.
	State string
	Draft bool
	SHA   string
	Base  string
	// Author is the login of whoever opened it, "" when the account is gone.
	Author string
	// Mergeable is whether it conflicts, and MergeState GitHub's whole
	// verdict. Both are UNKNOWN while GitHub works them out.
	Mergeable, MergeState string
	// Decision is what the base branch's review rules say, "" for no rule.
	Decision string
	// ChangesBy are the reviewers whose last review asks for changes.
	ChangesBy []string
	// Reviewers are the people and teams asked for a review, and
	// UnnamedReviewers how many more GitHub does not name to the App, such as
	// a team it may not see.
	Reviewers        []string
	UnnamedReviewers int
	// OpenThreads are the first comments of unresolved review threads, by
	// address, and MoreThreads says the pull request has more threads than
	// one read lists.
	OpenThreads []string
	MoreThreads bool
}

// ErrCommentGone is an edit of a comment somebody deleted.
var ErrCommentGone = errors.New("github: that comment is gone")

// ReadinessAPI reads what blocks a merge, and keeps the comment that says so.
type ReadinessAPI interface {
	PullReadiness(context.Context, Ref) (PullReadiness, error)
	// EditComment replaces a comment's body, or reports ErrCommentGone.
	EditComment(ctx context.Context, ref Ref, id int64, body string) error
}

var _ ReadinessAPI = (*HTTPAPI)(nil)

const readinessQuery = `query($owner: String!, $name: String!, $number: Int!, $threads: Int!, $reviewers: Int!, $reviews: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      state isDraft mergeable mergeStateStatus reviewDecision headRefOid baseRefName
      author { login }
      reviewRequests(first: $reviewers) { nodes { requestedReviewer { ... on User { login } ... on Team { slug } } } }
      latestOpinionatedReviews(first: $reviews) { nodes { state author { login } } }
      reviewThreads(first: $threads) { totalCount nodes { isResolved comments(first: 1) { nodes { url } } } }
    }
  }
}`

// PullReadiness reads what is left before a pull request can be merged. It
// needs the App's Pull requests permission.
func (a *HTTPAPI) PullReadiness(ctx context.Context, ref Ref) (PullReadiness, error) {
	if !validPushRepo(ref.Owner, ref.Repo) || ref.Number <= 0 {
		return PullReadiness{}, fmt.Errorf("github: a pull request is owner/name and a number")
	}
	type login struct {
		Login string `json:"login"`
	}
	var answer struct {
		Data struct {
			Repository *struct {
				Pull *struct {
					State      string `json:"state"`
					Draft      bool   `json:"isDraft"`
					Mergeable  string `json:"mergeable"`
					MergeState string `json:"mergeStateStatus"`
					Decision   string `json:"reviewDecision"`
					SHA        string `json:"headRefOid"`
					Base       string `json:"baseRefName"`
					Author     *login `json:"author"`
					Requests   struct {
						Nodes []struct {
							Reviewer *struct {
								Login string `json:"login"`
								Slug  string `json:"slug"`
							} `json:"requestedReviewer"`
						} `json:"nodes"`
					} `json:"reviewRequests"`
					Reviews struct {
						Nodes []struct {
							State  string `json:"state"`
							Author *login `json:"author"`
						} `json:"nodes"`
					} `json:"latestOpinionatedReviews"`
					Threads struct {
						Total int `json:"totalCount"`
						Nodes []struct {
							Resolved bool `json:"isResolved"`
							Comments struct {
								Nodes []struct {
									URL string `json:"url"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
			Path    []any  `json:"path"`
		} `json:"errors"`
	}
	base := ref.Owner + "/" + ref.Repo
	request := map[string]any{"query": readinessQuery, "variables": map[string]any{
		"owner": ref.Owner, "name": ref.Repo, "number": ref.Number,
		"threads": readinessThreads, "reviewers": readinessReviewers, "reviews": readinessReviews,
	}}
	client, token := a.http, a.token
	if a.app != nil {
		// The App's client sends its token only under the REST address, which
		// GraphQL is not on GitHub Enterprise Server. The endpoint is on the
		// same host, so the token is given to this one request.
		var err error
		if token, err = a.app.Token(ctx); err != nil {
			return PullReadiness{}, err
		}
		client = &http.Client{Transport: a.pushTransport(), Timeout: readinessTimeout}
	}
	if err := a.pushRequest(ctx, client, token, http.MethodPost, a.graphqlEndpoint(), request, &answer); err != nil {
		return PullReadiness{}, forbidden(err, base, Permission{"pull_requests", "read"})
	}
	for _, e := range answer.Errors {
		// A reviewer the App may not see is null with an error of its own,
		// and the rest of the answer holds. It is counted below.
		if slices.Contains(e.Path, any("requestedReviewer")) {
			continue
		}
		return PullReadiness{}, fmt.Errorf("github: the pull request's merge state could not be read: %s", safeText(e.Message, maxMessage, token))
	}
	if answer.Data.Repository == nil || answer.Data.Repository.Pull == nil || !transport.ValidSHA(answer.Data.Repository.Pull.SHA) {
		return PullReadiness{}, fmt.Errorf("github: the pull request's merge state could not be read")
	}
	p := answer.Data.Repository.Pull
	out := PullReadiness{
		State: p.State, Draft: p.Draft, SHA: strings.ToLower(p.SHA), Base: p.Base,
		Mergeable: p.Mergeable, MergeState: p.MergeState, Decision: p.Decision, MoreThreads: p.Threads.Total > len(p.Threads.Nodes),
	}
	if p.Author != nil {
		out.Author = p.Author.Login
	}
	for _, r := range p.Requests.Nodes {
		if r.Reviewer == nil || r.Reviewer.Login+r.Reviewer.Slug == "" {
			out.UnnamedReviewers++
			continue
		}
		out.Reviewers = append(out.Reviewers, r.Reviewer.Login+r.Reviewer.Slug)
	}
	for _, r := range p.Reviews.Nodes {
		if r.State == "CHANGES_REQUESTED" && r.Author != nil && address.ValidWorkspace(strings.TrimSuffix(r.Author.Login, "[bot]")) == nil {
			out.ChangesBy = append(out.ChangesBy, r.Author.Login)
		}
	}
	for _, t := range p.Threads.Nodes {
		if t.Resolved {
			continue
		}
		at := ""
		if len(t.Comments.Nodes) > 0 {
			at = t.Comments.Nodes[0].URL
		}
		out.OpenThreads = append(out.OpenThreads, at)
	}
	return out, nil
}

// EditComment replaces the body of a comment on an issue or pull request.
func (a *HTTPAPI) EditComment(ctx context.Context, ref Ref, id int64, body string) error {
	if !validPushRepo(ref.Owner, ref.Repo) || id <= 0 || strings.TrimSpace(body) == "" || len(body) > transport.MaxBodyChars {
		return fmt.Errorf("github: an edit needs the repository, the comment and its text")
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues/comments/%d", a.base, url.PathEscape(ref.Owner), url.PathEscape(ref.Repo), id)
	err := a.pushRequest(ctx, a.http, a.token, http.MethodPatch, endpoint, map[string]string{"body": body}, nil)
	var refused *pushStatus
	if errors.As(err, &refused) && (refused.status == http.StatusNotFound || refused.status == http.StatusGone) {
		return ErrCommentGone
	}
	return err
}
