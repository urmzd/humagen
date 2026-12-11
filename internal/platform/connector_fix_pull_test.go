package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/connector"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/authz"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
)

type linkedFixWriter struct {
	*transport.Fake
	checked   int64
	allowed   bool
	afterRead func()
}

func (w *linkedFixWriter) CanWriteAs(_ context.Context, _ transport.Ref, id int64) (bool, error) {
	w.checked = id
	if w.afterRead != nil {
		w.afterRead()
	}
	return w.allowed, nil
}

func TestFixPRChecksLinkedIdentityBeforeTheLoginMap(t *testing.T) {
	p, _, _ := linkedFixture(t)
	c, err := p.Clients.Create("t", clients.Client{
		ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Agents: []string{"a"},
		Identity: clients.Identity{Owners: []string{"acme"}},
		GitHub:   &clients.GitHubOptions{FixPullRequests: true, People: map[string]string{"wrong-login": "ana"}},
	}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "request", Tenant: "t", Origin: "api", Agent: "a", Actor: event.Actor{ID: "ana"}, At: time.Now()})
	if err := p.Runs.Record("run", tag, 1); err != nil {
		t.Fatal(err)
	}
	api := &linkedFixWriter{Fake: transport.NewFake()}
	ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 1}
	api.SetWritePermission(ref, "wrong-login", true)
	authorize := p.authorizeFixPull(c, api)
	ctx := connector.WithRunID(t.Context(), "run")
	if err := authorize(ctx, ref); err == nil || !strings.Contains(err.Error(), "linked account needs write access") || api.checked != 42 {
		t.Fatalf("linked user should override the login map: checked %d, error %v", api.checked, err)
	}
	api.allowed = true
	if err := authorize(ctx, ref); err != nil {
		t.Fatal(err)
	}
	api.afterRead = func() {
		if err := p.disconnectAccount(person("t", "ana"), GitHubAccount); err != nil {
			t.Fatal(err)
		}
	}
	if err := authorize(ctx, ref); err == nil || !strings.Contains(err.Error(), "linked account changed") {
		t.Fatalf("an account unlinked during the check must fail closed: %v", err)
	}
}

func TestFixPRKeepsConsoleGroupPermissionAfterLinking(t *testing.T) {
	policy, err := auth.ParsePolicy("test", "role operator { allow read on *\n allow write on runs }\ngrant operator to group \"operators\"\n")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := linkFixture(t, func(cfg *Config) { cfg.Policy = policy })
	who := auth.Principal{Tenant: "t", Subject: "ana", Kind: auth.User,
		Roles: policy.Roles(authz.Identity{Tenant: "t", Subject: "ana", Groups: []string{"operators"}}),
	}.WithPolicy(policy)
	if !who.Can(auth.RunsWrite) || p.byPolicy("t", "ana").Can(auth.RunsWrite) {
		t.Fatal("fixture must grant run access only through the authenticated group")
	}
	if err := p.CompleteAccount(t.Context(), who, GitHubAccount, beginLink(t, p, who, GitHubAccount), "code", browser(who)); err != nil {
		t.Fatal(err)
	}
	c, err := p.Clients.Create("t", clients.Client{
		ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Agents: []string{"a"},
		Identity: clients.Identity{Owners: []string{"acme"}},
		GitHub:   &clients.GitHubOptions{FixPullRequests: true},
	}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// A signed-in console user can also post into a conversation delivered
	// through Slack. The delivery client does not identify the requester.
	tag := wire.NewEvent(wire.Raise{ID: "request", Tenant: "t", Origin: runs.OriginAPI, Agent: "a", Actor: ActorOf(who), At: time.Now(), Context: map[string]string{runs.MetaClient: "slack"}})
	if err := p.Runs.Record("run", tag, 1); err != nil {
		t.Fatal(err)
	}
	api := &linkedFixWriter{Fake: transport.NewFake(), allowed: true}
	ctx := connector.WithRunID(t.Context(), "run")
	ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 1}
	if err := p.authorizeFixPull(c, api)(ctx, ref); err != nil || api.checked != 42 {
		t.Fatalf("linked group member should be checked for repository write permission: ID %d, error %v", api.checked, err)
	}
}

func TestFixPRRequiresActualRequesterRepositoryPermissionAndApproval(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	c, err := p.Clients.Create("t", clients.Client{ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true, Identity: clients.Identity{Owners: []string{"acme"}}, Agents: []string{"a"}, GitHub: &clients.GitHubOptions{FixPullRequests: true, People: map[string]string{"ada": "person"}}}, clients.DefaultCaps(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "request", Tenant: "t", Origin: "api", Agent: "a", Actor: event.Actor{ID: "person"}, At: time.Now(), Context: map[string]string{runs.MetaClient: "console"}})
	if err = p.Runs.Record("run", tag, 1); err != nil {
		t.Fatal(err)
	}
	api := transport.NewFake()
	ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 1}
	authorize := p.authorizeFixPull(c, api)
	ctx := connector.WithRunID(t.Context(), "run")
	if err = authorize(ctx, ref); err == nil {
		t.Fatal("ungranted repository write accepted")
	}
	api.SetWritePermission(ref, "ada", true)
	if err = authorize(ctx, ref); err != nil {
		t.Fatal(err)
	}
	api.SetWritePermission(ref, "ada", false)
	if err = authorize(ctx, ref); err == nil {
		t.Fatal("revoked repository write accepted")
	}
	req := runtime.Request{Tenant: "t", RunID: "run", Definition: native.Revision{Spec: native.Spec{Name: "a"}}}
	tool := p.operationTool(req, &sdktypes.ToolFunc{Def: sdktypes.ToolDef{Name: "github_create_fix_pr"}}, p.toolDeclaration("github_create_fix_pr")).(*operationTool)
	if tool.decision() != operations.Ask {
		t.Fatal("fix PR default did not ask for approval")
	}
	if err = tool.check(t.Context()); err == nil {
		t.Fatal("fix PR executed without approval")
	}
	policy, err := p.Operations.SetPolicy("t", operations.Policy{Scope: operations.Scope{Kind: "workspace"}, Rules: map[operations.Category]operations.Level{operations.ExternalMessages: operations.Allow}}, 0, "owner", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if tool.decision() != operations.Ask {
		t.Fatal("one allow skipped required approval")
	}
	policy.Rules[operations.WriteFiles] = operations.Allow
	policy, err = p.Operations.SetPolicy("t", policy, policy.Version, "owner", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if tool.decision() != operations.Allow {
		t.Fatal("explicit allows not honored")
	}
	policy.Rules[operations.WriteFiles] = operations.Never
	if _, err = p.Operations.SetPolicy("t", policy, policy.Version, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	if tool.decision() != operations.Never {
		t.Fatal("file denial ignored")
	}

}
