package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// What GitHub answers becomes what is left: only open threads, only reviews
// that ask for changes, and people and teams alike.
func TestPullReadinessReadsGitHubsVerdicts(t *testing.T) {
	answer := `{"data":{"repository":{"pullRequest":{"state":"OPEN","isDraft":true,"mergeable":"CONFLICTING","mergeStateStatus":"DIRTY","reviewDecision":"CHANGES_REQUESTED",
"headRefOid":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","baseRefName":"main","author":null,
"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"bo"}},{"requestedReviewer":{"slug":"platform"}},{"requestedReviewer":null}]},
"latestOpinionatedReviews":{"nodes":[{"state":"CHANGES_REQUESTED","author":{"login":"rex"}},{"state":"APPROVED","author":{"login":"cy"}}]},
"reviewThreads":{"totalCount":3,"nodes":[{"isResolved":true,"comments":{"nodes":[{"url":"https://github.com/x"}]}},{"isResolved":false,"comments":{"nodes":[{"url":"https://github.com/y"}]}}]}}}}}`
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer token-gh" {
			t.Errorf("asked %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	api := &HTTPAPI{base: srv.URL, token: "token-gh", http: srv.Client()}
	got, err := api.PullReadiness(context.Background(), Ref{Owner: "acme", Repo: "site", Number: 7})
	want := PullReadiness{State: PullOpen, Draft: true, SHA: strings.Repeat("a", 40), Base: "main", Mergeable: MergeConflicting, MergeState: "DIRTY",
		Decision: "CHANGES_REQUESTED", ChangesBy: []string{"rex"}, Reviewers: []string{"bo", "platform"}, OpenThreads: []string{"https://github.com/y"}, MoreThreads: true}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read %+v, %v", got, err)
	}
	if v, _ := asked["variables"].(map[string]any); v["owner"] != "acme" || v["name"] != "site" || v["number"] != 7.0 {
		t.Fatalf("asked %v", asked)
	}
	for name, bad := range map[string]string{"an error": `{"data":{"repository":null},"errors":[{"message":"no token-gh here"}]}`, "nothing": `{"data":{"repository":{"pullRequest":null}}}`} {
		answer = bad
		if _, err := api.PullReadiness(context.Background(), Ref{Owner: "acme", Repo: "site", Number: 7}); err == nil || strings.Contains(err.Error(), "token-gh") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An edit reaches one comment, and a deleted one is told from a failure.
func TestEditCommentTellsADeletedOne(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/repos/acme/site/issues/comments/91" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	api := &HTTPAPI{base: srv.URL, http: srv.Client()}
	ref := Ref{Owner: "acme", Repo: "site", Number: 7}
	if err := api.EditComment(context.Background(), ref, 91, "text"); err != nil {
		t.Fatal(err)
	}
	status = http.StatusNotFound
	if err := api.EditComment(context.Background(), ref, 91, "text"); !errors.Is(err, ErrCommentGone) {
		t.Fatalf("a deleted comment: %v", err)
	}
	status = http.StatusBadGateway
	if err := api.EditComment(context.Background(), ref, 91, "text"); err == nil || errors.Is(err, ErrCommentGone) {
		t.Fatalf("a failure: %v", err)
	}
}
