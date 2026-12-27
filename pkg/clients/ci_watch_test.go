package clients

import (
	"fmt"
	"strings"
	"testing"
)

func watchClient() Client {
	return Client{ID: "gh", Surface: GitHub, Enabled: true, Identity: Identity{Owners: []string{"acme"}}, GitHub: &GitHubOptions{Login: "humagen[bot]"}}
}

// A command is the whole message, addressed by the trigger, in a new comment
// a person wrote on a pull request. Anything else asks an agent, or nobody.
func TestAPullCommandIsTheWholeMessage(t *testing.T) {
	c := watchClient()
	comment := func(action, sender, issue, body string) []byte {
		return fmt.Appendf(nil, `{"action":%q,"repository":{"full_name":"acme/site"},"sender":{"type":%q},"issue":%s,"comment":{"id":91,"body":%q}}`, action, sender, issue, body)
	}
	pull := `{"number":7,"pull_request":{"url":"x"}}`
	for name, tc := range map[string]struct {
		body []byte
		want string
	}{
		"watch":           {comment("created", "User", pull, "@humagen watch"), WatchCommand},
		"any case":        {comment("created", "User", pull, "  @Humagen Watch.\n"), WatchCommand},
		"stop":            {comment("created", "User", pull, "@humagen stop"), StopCommand},
		"ready":           {comment("created", "User", pull, "@humagen ready?"), ReadyCommand},
		"ready, more":     {comment("created", "User", pull, "@humagen ready the release notes"), ""},
		"under a quote":   {comment("created", "User", pull, "> CI is red\n\n@humagen watch"), WatchCommand},
		"a sentence":      {comment("created", "User", pull, "@humagen watch out for the cache"), ""},
		"said elsewhere":  {comment("created", "User", pull, "you can say @humagen watch"), ""},
		"in code":         {comment("created", "User", pull, "`@humagen watch`"), ""},
		"quoted":          {comment("created", "User", pull, "> @humagen watch"), ""},
		"edited":          {comment("edited", "User", pull, "@humagen watch"), ""},
		"a bot":           {comment("created", "Bot", pull, "@humagen watch"), ""},
		"on an issue":     {comment("created", "User", `{"number":7}`, "@humagen watch"), ""},
		"another account": {[]byte(strings.Replace(string(comment("created", "User", pull, "@humagen watch")), "acme/site", "other/site", 1)), ""},
	} {
		got, ok := c.PullCommand("issue_comment", tc.body)
		if ok != (tc.want != "") || got.Command != tc.want {
			t.Errorf("%s: %+v, %v", name, got, ok)
		}
		if ok && (got.Repository != "acme/site" || got.Number != 7 || got.Comment != 91) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A failure is a completed GitHub Actions run that failed on the head of one
// pull request of the same repository, whoever pushed it, and whether the
// workflow runs on pull requests or on pushes.
func TestACIFailureIsOnOnePullRequestsHead(t *testing.T) {
	sha := strings.Repeat("a", 40)
	body := `{"action":"completed","repository":{"full_name":"acme/site"},"sender":{"login":"humagen[bot]","type":"Bot"},"workflow_run":{"event":"pull_request","id":21,"run_attempt":2,"head_sha":"` + sha + `","head_repository":{"full_name":"acme/site"},"pull_requests":[{"number":7,"head":{"sha":"` + sha + `"}}],"conclusion":"failure"}}`
	c := watchClient()
	if got, ok := c.MatchCIFailure("workflow_run", []byte(body)); !ok || got != (CIFailure{Repository: "acme/site", Number: 7, SHA: sha, Workflow: 21, Attempt: 2}) {
		t.Fatalf("the app's own commit: %+v, %v", got, ok)
	}
	onPush := strings.Replace(body, `"event":"pull_request"`, `"event":"push"`, 1)
	if got, ok := c.MatchCIFailure("workflow_run", []byte(onPush)); !ok || got.Number != 7 || got.SHA != sha {
		t.Fatalf("a workflow that runs on push: %+v, %v", got, ok)
	}
	for name, bad := range map[string]string{
		"a fork":            strings.Replace(body, `"head_repository":{"full_name":"acme/site"`, `"head_repository":{"full_name":"mallory/site"`, 1),
		"passed":            strings.Replace(body, `"failure"`, `"success"`, 1),
		"an older commit":   strings.Replace(body, `"head":{"sha":"`+sha, `"head":{"sha":"`+strings.Repeat("b", 40), 1),
		"a schedule":        strings.Replace(body, `"event":"pull_request"`, `"event":"schedule"`, 1),
		"a branch of two":   strings.Replace(onPush, `[{"number":7,`, `[{"number":8,"head":{"sha":"`+sha+`"}},{"number":7,`, 1),
		"started":           strings.Replace(body, `"completed"`, `"requested"`, 1),
		"no pull request":   strings.Replace(body, `[{"number":7,"head":{"sha":"`+sha+`"}}]`, `[]`, 1),
		"not this client's": strings.ReplaceAll(body, "acme/site", "other/site"),
	} {
		if got, ok := c.MatchCIFailure("workflow_run", []byte(bad)); ok {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// An event rule still answers for workflows on pull requests alone.
	c.Agents = []string{"lead"}
	c.GitHub.Automations = []GitHubAutomation{{Name: "ci", Repository: "acme/site", Event: "workflow_run", Action: "completed", Conclusion: "failure", Agent: "lead", Instructions: "Explain."}}
	ana := func(body string) []byte { return []byte(strings.Replace(body, "humagen[bot]", "ana", 1)) }
	if onPull, onPush := c.MatchAutomations("workflow_run", ana(body)), c.MatchAutomations("workflow_run", ana(onPush)); len(onPull) != 1 || len(onPush) != 0 {
		t.Errorf("the rule matched %v on a pull request and %v on a push", onPull, onPush)
	}
	c.Capabilities = &Capabilities{Events: []string{"issue_comment"}}
	if _, ok := c.MatchCIFailure("workflow_run", []byte(body)); ok {
		t.Error("a client that does not take the event took it")
	}
}

// Only a person's push starts the count again: not the app's, a bot's, nor
// that of a user account that stands for an agent.
func TestOnlyAPersonsPushCounts(t *testing.T) {
	c := watchClient()
	c.Bots = map[string]string{"acme-reviewer": "reviewer"}
	sha := strings.Repeat("a", 40)
	push := func(action, login, kind string) []byte {
		return fmt.Appendf(nil, `{"action":%q,"number":7,"after":%q,"repository":{"full_name":"acme/site"},"sender":{"login":%q,"type":%q},"pull_request":{"head":{"sha":%q}}}`, action, sha, login, kind, sha)
	}
	if repo, n, ok := c.PersonPushed("pull_request", push("synchronize", "ana", "User")); !ok || repo != "acme/site" || n != 7 {
		t.Fatalf("a person's push: %q #%d %v", repo, n, ok)
	}
	for name, body := range map[string][]byte{
		"the app": push("synchronize", "humagen[bot]", "Bot"), "a bot": push("synchronize", "dependabot[bot]", "Bot"), "opened": push("opened", "ana", "User"),
		"an agent's account": push("synchronize", "Acme-Reviewer", "User"),
	} {
		if _, _, ok := c.PersonPushed("pull_request", body); ok {
			t.Errorf("%s counted as a person's push", name)
		}
	}
	if repo, n, ok := c.PullClosed("pull_request", push("closed", "ana", "User")); !ok || repo != "acme/site" || n != 7 {
		t.Fatalf("closed: %q #%d %v", repo, n, ok)
	}
	if _, _, ok := c.PullClosed("pull_request", push("synchronize", "ana", "User")); ok {
		t.Error("a push closed it")
	}
}
