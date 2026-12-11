package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
)

// A repository reader is the client's GitHub App acting for one repository
// only, read only: an installation token minted with that one repository
// and the contents and metadata read permissions, and nothing else. A
// checkout of a session's repository (internal/platform/repo_checkout.go)
// reads through one, so the token it holds could not write, and could not
// read any other repository the installation covers.

// ErrNotApp reports a client that authenticates with a token of its own,
// not as a GitHub App: GitHub mints no token narrowed to one repository for
// it.
var ErrNotApp = errors.New("github: the client is not a GitHub App, so no token can be limited to one repository")

// ErrNotCovered reports a repository the App's installation does not
// cover: GitHub mints no token for it.
var ErrNotCovered = errors.New("github: the App's installation does not cover the repository")

// RepoTokenPermissions are the only permissions a repository reader's
// token is asked for and accepted with.
var RepoTokenPermissions = map[string]string{"contents": "read", "metadata": "read"}

// RepoToken mints an installation token for owner/repo alone, with
// RepoTokenPermissions alone. It is never cached: each checkout asks for its
// own. A token GitHub answers with wider permissions, or for any other
// repository, is refused, so a reader never holds more than it asked for.
func (s *AppTokenSource) RepoToken(ctx context.Context, repo string) (string, error) {
	return s.repoToken(ctx, "", repo, RepoTokenPermissions)
}

// repoToken mints an installation token for one repository with perms
// alone. A token GitHub answers with any other permission, or for any other
// repository, is refused. owner, when set, must own the repository GitHub
// names in its answer: the installation's account names repositories by
// name alone, so a name is checked against its owner too.
func (s *AppTokenSource) repoToken(ctx context.Context, owner, repo string, perms map[string]string) (string, error) {
	if repo == "" || strings.ContainsAny(repo, "/\r\n") {
		return "", fmt.Errorf("github: a repository token needs a repository name")
	}
	now := time.Now().UTC()
	if s.clock != nil {
		now = s.clock().UTC()
	}
	jwtToken, err := SignAppJWT(s.appID, s.key, now)
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]any{"repositories": []string{repo}, "permissions": perms})
	endpoint := fmt.Sprintf("%s/app/installations/%s/access_tokens", s.base, url.PathEscape(s.installationID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("github: repository token request failed")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusNotFound:
		// GitHub answers 422 for a repository the installation does not
		// cover.
		return "", fmt.Errorf("%w: %s", ErrNotCovered, repo)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return "", fmt.Errorf("github: repository token request returned status %d", resp.StatusCode)
	}
	var out struct {
		Token        string            `json:"token"`
		ExpiresAt    time.Time         `json:"expires_at"`
		Permissions  map[string]string `json:"permissions"`
		Repositories []struct {
			Name     string `json:"name"`
			FullName string `json:"full_name"`
		} `json:"repositories"`
		RepositorySelection string `json:"repository_selection"`
	}
	const maxResponse = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, &out) != nil {
		return "", fmt.Errorf("github: repository token response was invalid")
	}
	if out.Token == "" || len(out.Token) > 4096 || strings.ContainsAny(out.Token, "\r\n\t ") {
		return "", fmt.Errorf("github: repository token response carried no valid token")
	}
	if !out.ExpiresAt.IsZero() && !out.ExpiresAt.After(now) {
		return "", fmt.Errorf("github: repository token response was already expired")
	}
	// GitHub never widens what it was asked for; if it ever did, the token
	// is not used.
	for perm, level := range out.Permissions {
		if perms[perm] != level {
			return "", fmt.Errorf("github: repository token carried permission %s:%s it was not asked for; it was not used", perm, level)
		}
	}
	names := make([]string, 0, len(out.Repositories))
	for _, r := range out.Repositories {
		if owner != "" && !strings.EqualFold(r.FullName, owner+"/"+repo) {
			return "", fmt.Errorf("%w: %s/%s", ErrNotCovered, owner, repo)
		}
		names = append(names, strings.ToLower(r.Name))
	}
	if out.RepositorySelection == "all" || len(names) != 1 || !slices.Contains(names, strings.ToLower(repo)) {
		return "", fmt.Errorf("github: repository token was not limited to %s; it was not used", repo)
	}
	return out.Token, nil
}

// RepoReader returns a reader of owner/repo alone, through a token
// RepoToken minted for it. A client that is no App has none (ErrNotApp).
// The reader's requests go through the client's egress guard, as every
// other request of the client does.
func (a *HTTPAPI) RepoReader(ctx context.Context, owner, repo string) (transport.CheckoutAPI, error) {
	if a.app == nil {
		return nil, ErrNotApp
	}
	token, err := a.app.RepoToken(ctx, repo)
	if err != nil {
		return nil, err
	}
	next := a.narrow
	if next == nil {
		next = http.DefaultTransport
	}
	return transport.NewHTTPAPIAt(a.base, token, &http.Client{Transport: next}), nil
}
