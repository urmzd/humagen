package platform

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/background"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/sourcelinks"
)

func recordFixture(t *testing.T, opts ...native.Option) (*Platform, auth.Principal, func(string, map[string]any) string) {
	t.Helper()
	pol, err := auth.ParsePolicy("event-test", `
role viewer { allow read on * }
role operator extends viewer { allow write on runs allow write on projects }
grant operator to subject "ada"
grant viewer to subject "bob"
grant viewer to subject "other"
`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Workspace: t.TempDir(), Policy: pol, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline", AgentOptions: opts})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	ctx := t.Context()
	if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(ctx, "acme", projects.Writer{By: "ada"}, ProjectInput{Name: "Field"}); err != nil {
		t.Fatal(err)
	}
	who := p.byPolicy("acme", "ada")
	call := func(name string, a map[string]any) string {
		t.Helper()
		tool, ok := p.SystemTool(name)
		if !ok {
			t.Fatal(name)
		}
		args, _ := json.Marshal(a)
		res, err := tool.Call(ctx, SystemCall{Who: who}, args)
		if err != nil || res.IsError {
			t.Fatalf("%s: %s %v", name, res.Text, err)
		}
		return res.Text
	}
	call("define_database", map[string]any{"path": "Field/work", "version": 0, "fields": []any{map[string]any{"name": "status", "type": "text"}}, "views": []any{map[string]any{"name": "fixed", "filter": []any{map[string]any{"field": "status", "text": "fixed"}}}}, "workflows": []any{map[string]any{"view": "fixed", "action": "Check the release"}}})
	for id, owner := range map[string]string{"bug": "ada", "account": "bob"} {
		call("upsert_record", map[string]any{"path": "Field/work/" + id, "version": 0, "owner": owner, "values": []any{map[string]any{"field": "status", "text": "open"}}})
	}
	call("link_records", map[string]any{"path": "Field/work/bug", "relation": "affects", "target": "Field/work/account"})
	return p, who, call
}

const mergedPull = `{"repository":{"full_name":"org/example"},"action":"closed","number":42,"pull_request":{"merged":true,"merge_commit_sha":"0123456789012345678901234567890123456789"}}`

func linkRecordRepository(t *testing.T, p *Platform, c clients.Client) {
	t.Helper()
	rows, err := p.SourceSuggestions.Observe("acme", c.ID, "", sourcelinks.Resource{Provider: "github", ID: "org/example", Attributes: map[string][]string{"repository": {"org/example"}}}, []sourcelinks.Match{{Project: "Field", Mode: sourcelinks.Suggest, Rules: []string{"repo"}}}, p.now())
	if err != nil || len(rows) != 1 {
		t.Fatalf("suggestion %v %v", rows, err)
	}
	if _, err := p.SourceSuggestions.Decide("acme", rows[0].ID, "link", rows[0].Version, p.now()); err != nil {
		t.Fatal(err)
	}
}

func TestRecordMergeCoordinatesOnceAndRechecksRecipients(t *testing.T) {
	p, who, call := recordFixture(t)
	ctx := t.Context()
	const path = "Field/work/bug"
	args := map[string]any{"path": path, "mode": "coordinate", "pull": "org/example#42"}
	call("watch_record", args)
	c := clients.Client{Tenant: "acme", ID: "gh", Surface: clients.GitHub, Agents: []string{p.cfg.EntryAgent}}
	body := mergedPull
	dispatch := func(v string, want int) {
		t.Helper()
		if err := p.recordMerge(ctx, c, []byte(v)); err != nil {
			t.Fatal(err)
		}
		items, err := p.Background.Active("acme")
		if err != nil || len(items) != want {
			t.Fatalf("got %d tasks, want %d: %v", len(items), want, err)
		}
	}
	dispatch(body, 0)
	linkRecordRepository(t, p, c)
	dispatch(strings.Replace(body, "true", "false", 1), 0)
	dispatch(strings.Replace(body, "42", "43", 1), 0)
	dispatch(body, 1)
	dispatch(body, 1)
	items, _ := p.Background.Active("acme")
	it := items[0]
	if it.RecordEvent == nil || it.Owner != "ada" || it.Agent != p.cfg.EntryAgent || it.Project != "Field" {
		t.Fatalf("task %+v", it)
	}
	if _, err := p.Background.Begin("acme", it.ID, "run-event", p.now()); err != nil {
		t.Fatal(err)
	}
	notify := func(run, ids string, denied bool) {
		t.Helper()
		_, err := p.notifyRecordOwners(ctx, who, run, path, ids)
		if denied && !errors.Is(err, auth.ErrForbidden) || !denied && err != nil {
			t.Fatalf("notify %s: %v", ids, err)
		}
	}
	notify("unrelated", "bob", true)
	notify("run-event", "bob,other", true)
	checkNotices(t, p, "bob", 0)
	notify("run-event", "bob,bob", false)
	notify("run-event", "bob", false)
	checkNotices(t, p, "bob", 1)
	checkNotices(t, p, "other", 0)
	args["remove"] = true
	call("watch_record", args)
	notify("run-event", "bob", true)
}

func checkNotices(t *testing.T, p *Platform, to string, want int) {
	t.Helper()
	rows, _, err := p.Inbox.Page("acme", inbox.Query{Reader: to, Limit: 10})
	if err != nil || len(rows) != want {
		t.Fatalf("inbox %s got %d want %d: %v", to, len(rows), want, err)
	}
}

func TestRecordWorkflowOnViewEntryOnly(t *testing.T) {
	p, _, call := recordFixture(t)
	const path = "Field/work/account"
	call("watch_record", map[string]any{"path": path, "mode": "self", "view": "fixed"})
	a := map[string]any{"path": path, "version": 1, "owner": "bob", "values": []any{map[string]any{"field": "status", "text": "fixed"}}}
	for range 2 {
		call("upsert_record", a)
	}
	checkNotices(t, p, "bob", 1)
	checkNotices(t, p, "ada", 1)
}

func TestRecordEventWorkerRunsCoordinatorAndDelivers(t *testing.T) {
	t.Run("update", func(t *testing.T) { runRecordEvent(t, false) })
	t.Run("merge", func(t *testing.T) { runRecordEvent(t, true) })
}

func runRecordEvent(t *testing.T, merge bool) {
	t.Helper()
	const path = "Field/work/bug"
	script := &agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{
		agenttest.ToolCallResponse("impact", "assess_impact", map[string]any{"path": path}),
		agenttest.ToolCallResponse("tell", "notify_stakeholders", map[string]any{"path": path, "recipients": "bob"}),
		agenttest.TextResponse("Notified the account owner."),
	}}
	p, _, call := recordFixture(t, native.WithProvider(native.ProviderOffline, func(spec native.Spec) (sdktypes.Provider, error) { return script, nil }))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	var dispatch func()
	if merge {
		c := clients.Client{Tenant: "acme", ID: "gh", Surface: clients.GitHub, Agents: []string{p.cfg.EntryAgent}}
		linkRecordRepository(t, p, c)
		call("watch_record", map[string]any{"path": path, "mode": "coordinate", "pull": "org/example#42"})
		dispatch = func() {
			if err := p.recordMerge(ctx, c, []byte(mergedPull)); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		call("watch_record", map[string]any{"path": path, "mode": "coordinate"})
		a := map[string]any{"path": path, "version": 1, "owner": "ada", "values": []any{map[string]any{"field": "status", "text": "review"}}}
		dispatch = func() { call("upsert_record", a) }
	}
	dispatch()
	items, err := p.Background.Active("acme")
	if err != nil || len(items) != 1 {
		t.Fatalf("task %v %v", items, err)
	}
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	it := awaitState(t, p, items[0].ID)
	if it.State != background.Done {
		r, _ := p.Runs.Get("acme", it.Last)
		t.Fatalf("task %s: %s (%s) %s calls=%d", it.State, r.Error, r.Reason, r.Answer, it.Runs)
	}
	checkNotices(t, p, "bob", 1)
	checkNotices(t, p, "other", 0)
	if merge {
		rows, _, err := p.Inbox.Page("acme", inbox.Query{Reader: "bob", Limit: 10})
		if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Subject, "org/example#42 merged at 01234567") || !strings.Contains(rows[0].Subject, "Deployment is unverified.") {
			t.Fatalf("merge notice: %+v %v", rows, err)
		}
		t.Logf("%s → %s: %s", it.Agent, rows[0].To, rows[0].Subject)
	}
	dispatch()
	checkNotices(t, p, "bob", 1)
	if items, err := p.Background.Active("acme"); err != nil || len(items) != 0 {
		t.Fatalf("replay: %v %v", items, err)
	}
}

func TestRecordMergeReachesOnlyTheMappedSlackDM(t *testing.T) {
	p, _, call := recordFixture(t)
	ctx := t.Context()
	if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	machine := slackReporting(t, p, "app", "svc-slack")
	c := clients.Client{Tenant: "acme", ID: "gh", Surface: clients.GitHub, Agents: []string{p.cfg.EntryAgent}}
	linkRecordRepository(t, p, c)
	const path = "Field/work/bug"
	call("watch_record", map[string]any{"path": path, "mode": "self", "pull": "org/example#42"})
	for range 2 {
		if err := p.recordMerge(ctx, c, []byte(mergedPull)); err != nil {
			t.Fatal(err)
		}
	}
	rows, _, err := p.Inbox.Page("acme", inbox.Query{Reader: "ada", Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("merge results: %v %v", rows, err)
	}
	heard := heardFor(t, p, machine, rows[0].Key)
	if len(heard) != 1 || heard[0].For != (ActAs{Client: "app", User: "U0ADA"}) || heard[0].Reply != nil {
		t.Fatalf("expected one private merge DM, got %+v", heard)
	}
	other := machine
	other.Subject = "another-client"
	if got := heardFor(t, p, other, rows[0].Key); len(got) != 0 {
		t.Fatalf("other client received %+v", got)
	}
	call("watch_record", map[string]any{"path": path, "mode": "self"})
	if err := p.dispatchRecord(ctx, "acme", background.RecordEvent{Path: path, Key: path + "/v2", Event: "change/" + path, Version: 2, Summary: "changed"}, ""); err != nil {
		t.Fatal(err)
	}
	rows, _, err = p.Inbox.Page("acme", inbox.Query{Reader: "ada", Limit: 10})
	if err != nil || len(rows) != 2 {
		t.Fatalf("results: %v %v", rows, err)
	}
	for _, m := range rows {
		if m.Subject == "changed" && len(heardFor(t, p, machine, m.Key)) != 0 {
			t.Fatal("forwarded an ordinary record update")
		}
	}
}
