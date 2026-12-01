package clients

import (
	"encoding/json"
	"testing"
)

func asking(kind, action, login, association string) []byte {
	who := map[string]any{"user": map[string]string{"login": login}, "author_association": association}
	body := map[string]any{"action": action, "sender": map[string]string{"login": login}}
	switch kind {
	case "issue_comment", "pull_request_review_comment":
		body["comment"] = who
	case "pull_request_review":
		body["review"] = who
	case "issues":
		body["issue"] = who
	case "pull_request":
		body["pull_request"] = who
	}
	b, _ := json.Marshal(body)
	return b
}

// On a public repository anyone can comment: only people with write access,
// or people the client maps, ask, and named askers narrow that further.
func TestOnlyPeopleWhoMayWriteAsk(t *testing.T) {
	gh := githubOf("gh", "acme")
	gh.GitHub = &GitHubOptions{People: map[string]string{"guest": "ana"}}
	for _, tc := range []struct {
		name, kind, action, login, association string
		want                                   bool
	}{
		{"an owner's comment", "issue_comment", "created", "ada", "OWNER", true},
		{"a member's review", "pull_request_review", "submitted", "ada", "MEMBER", true},
		{"a collaborator's diff comment", "pull_request_review_comment", "created", "ada", "COLLABORATOR", true},
		{"a stranger's comment", "issue_comment", "created", "mallory", "NONE", false},
		{"a contributor's comment", "issue_comment", "created", "mallory", "CONTRIBUTOR", false},
		{"a stranger's fork pull request", "pull_request", "opened", "mallory", "FIRST_TIME_CONTRIBUTOR", false},
		{"a mapped guest", "issue_comment", "created", "guest", "NONE", true},
		{"a review request", "pull_request", "review_requested", "ada", "", true},
		{"a push", "push", "", "", "", true},
	} {
		_, ok, why := gh.GitHubAsker(tc.kind, asking(tc.kind, tc.action, tc.login, tc.association))
		if ok != tc.want {
			t.Errorf("%s: allowed = %v (%s)", tc.name, ok, why)
		}
	}
	gh.GitHub.Askers = []string{"Ada"}
	if _, ok, _ := gh.GitHubAsker("issue_comment", asking("issue_comment", "created", "ada", "OWNER")); !ok {
		t.Error("a named asker was refused")
	}
	if _, ok, why := gh.GitHubAsker("issue_comment", asking("issue_comment", "created", "bob", "COLLABORATOR")); ok || why != "bob is not one of the client's askers" {
		t.Errorf("a collaborator who is not a named asker: %v (%s)", ok, why)
	}
	if _, _, why := gh.GitHubAsker("issue_comment", asking("issue_comment", "created", "mallory", "NONE")); why != "mallory has no write access to the repository (none)" {
		t.Errorf("why = %q", why)
	}
}

// Someone who linked their GitHub account in the workspace asks as a mapped
// person does, without write access, by user id, whatever their login is
// now. Named askers still narrow it.
func TestALinkedGitHubUserAsks(t *testing.T) {
	gh := githubOf("gh", "acme")
	gh.GitHub = &GitHubOptions{}
	body := []byte(`{"action":"created","sender":{"login":"renamed","id":42},"comment":{"user":{"login":"renamed","id":42},"author_association":"NONE"}}`)
	linked := func(_ string, id int64) (string, bool) { return "ana", id == 42 }
	if _, ok, why := gh.GitHubAskerResolved("issue_comment", body, linked); !ok {
		t.Fatalf("a linked user was refused: %s", why)
	}
	if _, ok, _ := gh.GitHubAskerResolved("issue_comment", body, func(string, int64) (string, bool) { return "", false }); ok {
		t.Fatal("a user nobody linked asked without write access")
	}
	// A link that fails is not read past to the map, nor to write access.
	gh.GitHub.People = map[string]string{"renamed": "mona"}
	member := []byte(`{"action":"created","comment":{"user":{"login":"renamed","id":42},"author_association":"MEMBER"}}`)
	if _, ok, _ := gh.GitHubAskerResolved("issue_comment", member, func(string, int64) (string, bool) { return "", true }); ok {
		t.Fatal("a failed link asked through the map or write access")
	}
	gh.GitHub.People = nil
	if _, ok, _ := gh.GitHubAsker("issue_comment", body); ok {
		t.Fatal("GitHubAsker read a link")
	}
	gh.GitHub.Askers = []string{"someone-else"}
	if _, ok, _ := gh.GitHubAskerResolved("issue_comment", body, linked); ok {
		t.Fatal("a linked user who is not a named asker asked")
	}
}

func TestAskersAreLogins(t *testing.T) {
	gh := githubOf("gh", "acme")
	gh.GitHub = &GitHubOptions{Askers: []string{"not a login"}}
	if err := gh.Validate(); err == nil {
		t.Fatal("an asker that is not a login was accepted")
	}
}

// The asker's GitHub user ID is read from the same part of the payload as
// their login: the requester of a review is its sender, not the pull
// request's author.
func TestGitHubAskerIDReadsWhoAsks(t *testing.T) {
	user := func(id int64) map[string]any { return map[string]any{"user": map[string]any{"id": id}} }
	for name, c := range map[string]struct {
		kind string
		body map[string]any
		want int64
	}{
		"a comment":          {"issue_comment", map[string]any{"comment": user(11), "sender": map[string]any{"id": 99}}, 11},
		"a line comment":     {"pull_request_review_comment", map[string]any{"comment": user(12)}, 12},
		"a review":           {"pull_request_review", map[string]any{"review": user(13)}, 13},
		"an issue":           {"issues", map[string]any{"issue": user(14)}, 14},
		"a pull request":     {"pull_request", map[string]any{"action": "opened", "pull_request": user(15), "sender": map[string]any{"id": 99}}, 15},
		"a review request":   {"pull_request", map[string]any{"action": "review_requested", "pull_request": user(15), "sender": map[string]any{"id": 16}}, 16},
		"a push":             {"push", map[string]any{"sender": map[string]any{"id": 17}}, 0},
		"a comment, no user": {"issue_comment", map[string]any{"comment": map[string]any{}}, 0},
	} {
		body, err := json.Marshal(c.body)
		if err != nil {
			t.Fatal(err)
		}
		if got := GitHubAskerID(c.kind, body); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
	if got := GitHubAskerID("issue_comment", []byte("{")); got != 0 {
		t.Errorf("an unreadable payload: %d", got)
	}
}
