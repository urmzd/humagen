package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
)

const (
	pushHead     = "1111111111111111111111111111111111111111"
	pushCommit   = "2222222222222222222222222222222222222222"
	pushToken    = "ghs_one_repository_contents_write"
	pushInstall  = "424242"
	pushAppToken = "ghs_installation_wide_token"
)

// pullHost is a GitHub with one App installation and one pull request,
// acme/site#7, whose head is a branch the test sets. It records every
// request, so a test can say what was written.
type pullHost struct {
	*httptest.Server
	mu sync.Mutex
	// account and perms are the installation's.
	account string
	perms   map[string]string
	// covered are the installation's repositories, by name.
	covered []string
	// access is each login's permission on acme/site.
	access map[string]string
	// The pull request.
	state, branch, headRepo, defaultBranch string
	maintainerEdits                        bool
	// head is the head branch's commit; protected says it is protected.
	head                                           string
	protected                                      bool
	omitProtection, loseReceipt, unavailableCommit bool
	permissionUserID                               map[string]int64
	// moveBeforeCommit moves the branch between the push's checks and its
	// commit, as another push racing it would.
	moveBeforeCommit string
	// commitError is what GitHub's GraphQL API answers the commit with,
	// of the type commitErrorType, FORBIDDEN when empty.
	commitError, commitErrorType string
	// parent and message describe the head commit, for recovery.
	parent, message string

	requests []pushRequestLog
	inputs   []map[string]any
	minted   []map[string]any
}

type pushRequestLog struct{ method, path, auth string }

func newPullHost(t *testing.T) *pullHost {
	h := &pullHost{
		account: "acme", perms: map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read", "issues": "write"},
		covered: []string{"site"}, access: map[string]string{"ana": "write", "rex": "read"},
		permissionUserID: map[string]int64{"ana": 101, "rex": 102},
		state:            "open", branch: "fix-ci", headRepo: "acme/site", defaultBranch: "main", head: pushHead,
	}
	h.Server = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.Close)
	return h
}

func (h *pullHost) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.requests = append(h.requests, pushRequestLog{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization")})
	w.Header().Set("Content-Type", "application/json")
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	headOwner, headName, _ := strings.Cut(h.headRepo, "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/app/installations/"+pushInstall:
		write(map[string]any{"account": map[string]string{"login": h.account}, "permissions": h.perms})
	case r.Method == http.MethodPost && r.URL.Path == "/app/installations/"+pushInstall+"/access_tokens":
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if body["repositories"] == nil {
			write(map[string]any{"token": pushAppToken, "expires_at": "2099-01-01T00:00:00Z"})
			return
		}
		h.minted = append(h.minted, body)
		name := body["repositories"].([]any)[0].(string)
		covered := false
		for _, c := range h.covered {
			covered = covered || c == name
		}
		if !covered {
			w.WriteHeader(http.StatusUnprocessableEntity)
			write(map[string]string{"message": "There is at least one repository that does not exist or is not accessible to the parent installation."})
			return
		}
		write(map[string]any{"token": pushToken, "expires_at": "2099-01-01T00:00:00Z", "permissions": body["permissions"], "repository_selection": "selected",
			"repositories": []map[string]string{{"name": name, "full_name": h.account + "/" + name}}})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/user/"):
		for login, id := range map[string]int64{"ana": 101, "rex": 102, "stranger": 103} {
			if r.URL.Path == fmt.Sprintf("/user/%d", id) {
				write(map[string]any{"login": login, "id": id})
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/site/collaborators/"):
		login := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/acme/site/collaborators/"), "/permission")
		level, ok := h.access[login]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			write(map[string]string{"message": "Not Found"})
			return
		}
		write(map[string]any{"permission": level, "user": map[string]any{"login": login, "id": h.permissionUserID[login]}})
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/site/pulls/7":
		pull := map[string]any{"number": 7, "state": h.state, "maintainer_can_modify": h.maintainerEdits,
			"head": map[string]any{"sha": h.head, "ref": h.branch, "repo": map[string]string{"full_name": h.headRepo, "default_branch": h.defaultBranch}},
			"base": map[string]any{"ref": "main", "repo": map[string]string{"full_name": "acme/site"}}}
		write(pull)
	case r.Method == http.MethodGet && r.URL.Path == "/repos/"+headOwner+"/"+headName+"/branches/"+h.branch:
		if r.Header.Get("Authorization") != "Bearer "+pushToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		branch := map[string]any{"name": h.branch, "commit": map[string]string{"sha": h.head}}
		if !h.omitProtection {
			branch["protected"] = h.protected
		}
		write(branch)
	case r.Method == http.MethodGet && r.URL.Path == "/repos/"+headOwner+"/"+headName+"/commits/"+h.head:
		if h.unavailableCommit {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		write(map[string]any{"sha": h.head, "html_url": "https://github.com/" + h.headRepo + "/commit/" + h.head,
			"parents": []map[string]string{{"sha": h.parent}}, "commit": map[string]string{"message": h.message}})
	case r.Method == http.MethodPost && r.URL.Path == "/graphql":
		if r.Header.Get("Authorization") != "Bearer "+pushToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Query     string `json:"query"`
			Variables struct {
				Input map[string]any `json:"input"`
			} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		h.inputs = append(h.inputs, req.Variables.Input)
		if h.moveBeforeCommit != "" {
			h.head = h.moveBeforeCommit
		}
		if h.commitError != "" {
			kind := h.commitErrorType
			if kind == "" {
				kind = "FORBIDDEN"
			}
			write(map[string]any{"data": map[string]any{"createCommitOnBranch": nil}, "errors": []map[string]string{{"type": kind, "message": h.commitError}}})
			return
		}
		if req.Variables.Input["expectedHeadOid"] != h.head {
			write(map[string]any{"data": map[string]any{"createCommitOnBranch": nil}, "errors": []map[string]string{{"type": "STALE_DATA", "message": `Expected branch to point to "` + fmt.Sprint(req.Variables.Input["expectedHeadOid"]) + `" but it did not. Pull and try again.`}}})
			return
		}
		h.parent, h.head = h.head, pushCommit
		h.message = req.Variables.Input["message"].(map[string]any)["body"].(string)
		if h.loseReceipt {
			_, _ = io.WriteString(w, "{")
			return
		}
		write(map[string]any{"data": map[string]any{"createCommitOnBranch": map[string]any{"commit": map[string]string{"oid": pushCommit, "url": "https://github.com/" + h.headRepo + "/commit/" + pushCommit}}}})
	default:
		w.WriteHeader(http.StatusNotFound)
		write(map[string]string{"message": "Not Found"})
	}
}

// writes are the requests that could change a repository: anything but a
// read, a token mint and the installation's own description.
func (h *pullHost) writes() []pushRequestLog {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []pushRequestLog
	for _, r := range h.requests {
		if r.method != http.MethodGet && !strings.HasPrefix(r.path, "/app/installations/") {
			out = append(out, r)
		}
	}
	return out
}

func (h *pullHost) api(t *testing.T) *HTTPAPI {
	t.Helper()
	_, key := generateTestRSAKeyPEM(t, false)
	api, err := NewAppHTTPAPIAt(h.URL, AppConfig{AppID: "42", InstallationID: pushInstall, PrivateKey: key, HTTPClient: h.Client(), Clock: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return api
}

var sitePull = Ref{Owner: "acme", Repo: "site", Number: 7}

func aPush(asker string, files ...transport.FileEdit) PullPush {
	if len(files) == 0 {
		files = []transport.FileEdit{{Path: "ci/check.sh", Content: "exit 0\n"}}
	}
	return PullPush{Asker: asker, AskerID: map[string]int64{"ana": 101, "rex": 102, "stranger": 103}[asker], Expected: pushHead, Changes: ChangeRequest{Message: "fix: make the check pass", Files: files},
		Body: "Asked by @" + asker + " on acme/site#7.", Operation: "run-1/call-1"}
}

func refusedBy(t *testing.T, err error, rule string) *PushRefusal {
	t.Helper()
	var refused *PushRefusal
	if !errors.As(err, &refused) || refused.Rule != rule || !errors.Is(err, ErrPushRefused) {
		t.Fatalf("err = %v, want the %s rule's refusal", err, rule)
	}
	return refused
}

// A person who can write to the repository has their fix pushed to the
// pull request's own branch: one commit on top of the head the turn
// checked out, sent with a token minted for that repository alone, with
// Contents write and nothing it does not need.
func TestAWritersFixIsPushedAsOneCommitOnTopOfTheCheckedOutHead(t *testing.T) {
	h := newPullHost(t)
	got, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if err != nil {
		t.Fatal(err)
	}
	if got.SHA != pushCommit || got.Repository != "acme/site" || got.Branch != "fix-ci" || got.Recovered || !strings.HasSuffix(got.URL, pushCommit) {
		t.Fatalf("pushed %+v", got)
	}
	if len(h.inputs) != 1 {
		t.Fatalf("sent %d commits", len(h.inputs))
	}
	in, _ := json.Marshal(h.inputs[0])
	for _, want := range []string{`"expectedHeadOid":"` + pushHead + `"`, `"branchName":"fix-ci"`, `"repositoryNameWithOwner":"acme/site"`, `"headline":"fix: make the check pass"`, `Asked by @ana on acme/site#7.`, `Humagen-Push: `} {
		if !strings.Contains(string(in), want) {
			t.Fatalf("the commit lacks %s: %s", want, in)
		}
	}
	if strings.Contains(string(in), "run-1") || strings.Contains(string(in), "call-1") {
		t.Fatal("the commit names the call's id")
	}
	minted, _ := json.Marshal(h.minted)
	if string(minted) != `[{"permissions":{"contents":"write","metadata":"read"},"repositories":["site"]}]` {
		t.Fatalf("minted %s", minted)
	}
	for _, r := range h.writes() {
		if r.path == "/graphql" && r.auth != "Bearer "+pushToken {
			t.Fatalf("the commit was sent with %q, not the repository's own token", r.auth)
		}
	}
}

// Someone GitHub says cannot write to the repository is never pushed for,
// whatever the webhook said of them.
func TestAnAskerWhoCannotWriteIsNotPushedFor(t *testing.T) {
	h := newPullHost(t)
	for _, asker := range []string{"rex", "stranger"} {
		_, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush(asker))
		refused := refusedBy(t, err, PushWriteAccess)
		if !strings.Contains(refused.Reason, "@"+asker+" cannot write to acme/site") {
			t.Fatalf("reason = %q", refused.Reason)
		}
	}
	if len(h.writes()) != 0 || len(h.minted) != 0 {
		t.Fatalf("a push for someone who cannot write wrote %v and minted %v", h.writes(), h.minted)
	}
}

// A head that moved since the turn checked it out is refused, before the
// commit or by GitHub at it, and nothing lands.
func TestAMovedHeadIsRefused(t *testing.T) {
	h := newPullHost(t)
	h.head = strings.Repeat("3", 40)
	_, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if refused := refusedBy(t, err, PushHeadMoved); refused.Head != h.head || !strings.Contains(refused.Reason, "Ask again") {
		t.Fatalf("refused %+v", refused)
	}
	if len(h.inputs) != 0 {
		t.Fatal("a commit was sent on a moved head")
	}

	raced := newPullHost(t)
	raced.moveBeforeCommit = strings.Repeat("4", 40)
	_, err = raced.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	_ = refusedBy(t, err, PushHeadMoved)
	if raced.head != raced.moveBeforeCommit {
		t.Fatal("a racing push was overwritten")
	}
}

// The default branch and a protected branch are never pushed to.
func TestTheDefaultBranchAndAProtectedBranchAreRefused(t *testing.T) {
	h := newPullHost(t)
	h.branch = "main"
	_, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	_ = refusedBy(t, err, PushDefaultBranch)

	p := newPullHost(t)
	p.protected = true
	_, err = p.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if refused := refusedBy(t, err, PushProtectedBranch); !strings.Contains(refused.Reason, "fix-ci is a protected branch of acme/site") {
		t.Fatalf("reason = %q", refused.Reason)
	}

	rule := newPullHost(t)
	rule.commitError, rule.commitErrorType = "Repository rule violations found: Changes must be made through a pull request.", "UNPROCESSABLE"
	_, err = rule.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	_ = refusedBy(t, err, PushProtectedBranch)
	for _, h := range []*pullHost{h, p} {
		if len(h.inputs) != 0 {
			t.Fatal("a commit was sent to a default or protected branch")
		}
	}
}

// A fork's head is pushed to only when its author allows edits from
// maintainers and the App's installation reaches the fork.
func TestAForkIsPushedToOnlyWithMaintainerEditsAndReach(t *testing.T) {
	locked := newPullHost(t)
	locked.headRepo = "alice/site"
	_, err := locked.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if refused := refusedBy(t, err, PushFork); !strings.Contains(refused.Reason, "does not allow edits from maintainers") {
		t.Fatalf("reason = %q", refused.Reason)
	}

	unreached := newPullHost(t)
	unreached.headRepo, unreached.maintainerEdits = "alice/site", true
	_, err = unreached.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if refused := refusedBy(t, err, PushFork); !strings.Contains(refused.Reason, "does not reach") {
		t.Fatalf("reason = %q", refused.Reason)
	}
	for _, h := range []*pullHost{locked, unreached} {
		if len(h.writes()) != 0 || len(h.minted) != 0 {
			t.Fatalf("a fork that may not be pushed to was written %v", h.writes())
		}
	}

	// A fork named like a repository of the installation's own account is
	// not reached through that repository's token.
	sameName := newPullHost(t)
	sameName.headRepo, sameName.maintainerEdits, sameName.account = "alice/site", true, "alice"
	sameName.covered = nil
	_, err = sameName.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	_ = refusedBy(t, err, PushFork)

	open := newPullHost(t)
	open.headRepo, open.maintainerEdits, open.account = "alice/site", true, "alice"
	got, err := open.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if err != nil || got.Repository != "alice/site" {
		t.Fatalf("a fork open to maintainers = %+v, %v", got, err)
	}
}

// When the App's installation lacks a permission the push needs, the
// refusal names each one, as the App's settings do, and the repository.
func TestAMissingAppPermissionIsNamedInPlainWords(t *testing.T) {
	h := newPullHost(t)
	h.perms = map[string]string{"contents": "read", "pull_requests": "write", "metadata": "read"}
	_, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	refused := refusedBy(t, err, PushPermission)
	want := `The GitHub App needs the "Contents" repository permission set to "Read and write" on acme/site to push this fix.`
	if !strings.HasPrefix(refused.Reason, want) || !reflect.DeepEqual(refused.Missing, []Permission{{"contents", "write"}}) {
		t.Fatalf("reason = %q, missing %v", refused.Reason, refused.Missing)
	}

	workflow := newPullHost(t)
	_, err = workflow.api(t).PushPullHead(t.Context(), sitePull, aPush("ana", transport.FileEdit{Path: ".github/workflows/ci.yml", Content: "on: push\n"}))
	if refused := refusedBy(t, err, PushPermission); !strings.Contains(refused.Reason, `the "Workflows" repository permission set to "Read and write" on acme/site`) {
		t.Fatalf("reason = %q", refused.Reason)
	}

	// GitHub's own refusal of the commit names it too.
	late := newPullHost(t)
	late.commitError = "Resource not accessible by integration"
	_, err = late.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	if refused := refusedBy(t, err, PushPermission); !strings.Contains(refused.Reason, `the "Contents" repository permission set to "Read and write" on acme/site`) {
		t.Fatalf("reason = %q", refused.Reason)
	}
	for _, h := range []*pullHost{h, workflow} {
		if len(h.writes()) != 0 {
			t.Fatal("a push the installation may not make was sent")
		}
	}
}

// Nothing a push sends can move a branch anywhere but forward from the
// head the turn checked out: its one write is createCommitOnBranch with
// that head as expectedHeadOid. No ref is updated, forced or deleted, and
// a push has no way to ask for one.
func TestAPushCannotForceABranch(t *testing.T) {
	for name, set := range map[string]func(*pullHost){
		"pushed":    func(*pullHost) {},
		"moved":     func(h *pullHost) { h.head = strings.Repeat("5", 40) },
		"raced":     func(h *pullHost) { h.moveBeforeCommit = strings.Repeat("6", 40) },
		"protected": func(h *pullHost) { h.protected = true },
	} {
		t.Run(name, func(t *testing.T) {
			h := newPullHost(t)
			set(h)
			_, _ = h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
			for _, r := range h.writes() {
				if r.method != http.MethodPost || r.path != "/graphql" {
					t.Fatalf("a push sent %s %s", r.method, r.path)
				}
			}
			for _, in := range h.inputs {
				if in["expectedHeadOid"] != pushHead {
					t.Fatalf("a commit expected %v", in["expectedHeadOid"])
				}
				for key := range in {
					if strings.Contains(strings.ToLower(key), "force") {
						t.Fatalf("a commit asked for %s", key)
					}
				}
			}
			for _, r := range h.requests {
				if strings.Contains(r.path, "/git/refs") {
					t.Fatalf("a push touched a ref: %s %s", r.method, r.path)
				}
			}
		})
	}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[PullPush]()) {
		if strings.Contains(strings.ToLower(f.Name), "force") {
			t.Fatalf("PullPush has %s", f.Name)
		}
	}
}

// A retry of a call whose answer was lost finds the commit it made instead
// of refusing the head it moved, or pushing again.
func TestARetriedPushFindsItsCommit(t *testing.T) {
	h := newPullHost(t)
	push := aPush("ana")
	h.head, h.parent, h.message = pushCommit, pushHead, "fix: make the check pass\n\nAsked by @ana.\n\n"+pushMarker(push.Operation)
	got, err := h.api(t).PushPullHead(t.Context(), sitePull, push)
	if err != nil || !got.Recovered || got.SHA != pushCommit {
		t.Fatalf("retry = %+v, %v", got, err)
	}
	if len(h.inputs) != 0 {
		t.Fatal("a retry pushed again")
	}
	push.Operation = "run-1/call-2"
	_, err = h.api(t).PushPullHead(t.Context(), sitePull, push)
	_ = refusedBy(t, err, PushHeadMoved)
}

// A client that is no App, and a closed pull request, push nothing.
func TestAPushNeedsAnAppAndAnOpenPullRequest(t *testing.T) {
	if _, err := NewHTTPAPI("ghp_person", nil).PushPullHead(t.Context(), sitePull, aPush("ana")); !errors.Is(err, ErrPushRefused) {
		t.Fatalf("a token client = %v", err)
	}
	h := newPullHost(t)
	h.state = "closed"
	_, err := h.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
	_ = refusedBy(t, err, PushClosed)
}

func TestAcceptedPermissionsAreReadFromGitHubsHeader(t *testing.T) {
	got := acceptedPermissions("contents=write; pull_requests=read, issues=write; bogus")
	if !reflect.DeepEqual(got, []Permission{{"contents", "write"}, {"pull_requests", "read"}}) {
		t.Fatalf("got %v", got)
	}
	if acceptedPermissions("Contents=WRITE") != nil {
		t.Fatal("a malformed header was read")
	}
}

func TestPushRequiresTheAdmittedAccountAndExplicitProtection(t *testing.T) {
	for name, change := range map[string]func(*pullHost, *PullPush){
		"admission has no user id":              func(_ *pullHost, push *PullPush) { push.AskerID = 0 },
		"permission belongs to another account": func(host *pullHost, _ *PullPush) { host.permissionUserID["ana"] = 999 },
		"protection unknown":                    func(host *pullHost, _ *PullPush) { host.omitProtection = true },
	} {
		t.Run(name, func(t *testing.T) {
			host := newPullHost(t)
			push := aPush("ana")
			change(host, &push)
			_, err := host.api(t).PushPullHead(t.Context(), sitePull, push)
			if err == nil || len(host.writes()) != 0 {
				t.Fatalf("push returned %v with writes %v", err, host.writes())
			}
		})
	}
}

func TestPushReconcilesALostMutationResponse(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		host := newPullHost(t)
		host.loseReceipt, host.unavailableCommit = true, hidden
		result, err := host.api(t).PushPullHead(t.Context(), sitePull, aPush("ana"))
		if hidden {
			if !errors.Is(err, ErrPushUnconfirmed) {
				t.Fatalf("unverified commit: %v", err)
			}
		} else if err != nil || !result.Recovered || result.SHA != pushCommit {
			t.Fatalf("recovered commit: %+v, %v", result, err)
		}
		if len(host.writes()) != 1 {
			t.Fatalf("writes = %v", host.writes())
		}
	}
}
