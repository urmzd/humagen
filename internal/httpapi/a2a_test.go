package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/spec"
)

const (
	a2aTestWriteScope = "humagen:a2a:use"
	a2aTestRequest    = `{"jsonrpc":"2.0","id":"send","method":"SendMessage","params":{"message":{"role":"ROLE_USER","messageId":"m1","parts":[{"text":"Summarize the example."}]}}}`
	a2aTestPublicURL  = "https://agent.example.com"
	a2aTestAgentCard  = "/.well-known/agent-card.json"
)

func a2aTestFixture(t *testing.T, f *fixture) *fixture {
	t.Helper()
	binding := spec.A2A{Tenant: "a2a-tenant", MachineSubject: "svc-a2a", Agent: "helper", Project: "A2A"}
	admin := f.person(t, binding.Tenant, "a2a-owner", "Owner", "humagen-admins")
	want(t, f, admin, "POST", "/api/projects", `{"name":"A2A","members":[{"who":"*","role":"viewer"},{"who":"svc-a2a","role":"member"},{"who":"a2a-owner","role":"owner"}]}`, http.StatusCreated)
	want(t, f, admin, "POST", "/api/agents", helperSpec, http.StatusCreated)
	srv := httptest.NewServer((&Server{P: f.p, Authn: f.authn, Log: slog.New(slog.DiscardHandler), A2A: binding, A2APublicURL: a2aTestPublicURL}).Handler())
	t.Cleanup(srv.Close)
	return &fixture{srv: srv, iss: f.iss, p: f.p, authn: f.authn}
}

func exerciseA2AContract(t *testing.T, c *contract) {
	t.Helper()
	const a2aPath = "/api/a2a"
	remote := a2aTestFixture(t, c.f)
	test := &contract{t: t, f: remote, spec: c.spec, seen: c.seen}
	tok := remote.machineAs(t, "svc-a2a", "a2a-tenant", a2aTestWriteScope)
	// The card advertises an explicit endpoint even when an ingress forwarded
	// this request under a different Host.
	card := test.call("", "GET", a2aTestAgentCard, a2aTestAgentCard, "", http.StatusOK)
	if !strings.Contains(string(card.raw), a2aTestPublicURL+a2aPath) {
		t.Fatalf("agent card does not advertise configured HTTPS endpoint: %s", card.raw)
	}
	test.call(tok, "POST", a2aPath, a2aPath, a2aTestRequest, http.StatusUnsupportedMediaType, "Content-Type", "text/plain")
	c.call(tok, "POST", a2aPath, a2aPath, a2aTestRequest, http.StatusNotFound, "Content-Type", "application/json", "A2A-Version", a2aVersion)
	result := test.call(tok, "POST", a2aPath, a2aPath, a2aTestRequest, http.StatusOK, "Content-Type", "application/json", "A2A-Version", a2aVersion)
	if result.str("id") != "send" || result.field("error") != nil || obj(obj(obj(result.field("result"))["task"])["status"])["state"] != "TASK_STATE_COMPLETED" {
		t.Fatalf("unexpected SendMessage reply: %s", result.raw)
	}
}

func TestA2ATasksAreConfinedAndIdempotent(t *testing.T) {
	f := newFixture(t)
	want(t, f, "", "GET", a2aTestAgentCard, "", http.StatusNotFound)
	remote := a2aTestFixture(t, f)
	tok := remote.machineAs(t, "svc-a2a", "a2a-tenant", a2aTestWriteScope)

	req := func(credential, payload, version string, want int) map[string]any {
		t.Helper()
		res, body := remote.do(t, nil, "POST", a2aRPCPath, credential, payload, "Content-Type", "application/json", "A2A-Version", version)
		if res.StatusCode != want {
			t.Fatalf("A2A %d %v, want %d", res.StatusCode, body, want)
		}
		return body
	}

	req("", a2aTestRequest, a2aVersion, http.StatusUnauthorized)
	req(remote.machineAs(t, "svc-a2a", "a2a-tenant", "humagen:runs:write"), a2aTestRequest, a2aVersion, http.StatusForbidden)
	req(remote.machineAs(t, "another-machine", "a2a-tenant", a2aTestWriteScope), a2aTestRequest, a2aVersion, http.StatusNotFound)
	req(remote.machineAs(t, "svc-a2a", "a2a-other-tenant", a2aTestWriteScope), a2aTestRequest, a2aVersion, http.StatusNotFound)
	req(remote.person(t, "a2a-tenant", "svc-a2a", "Same subject", "humagen-admins"), a2aTestRequest, a2aVersion, http.StatusNotFound)
	want(t, remote, tok, "POST", "/api/runs", `{"agent":"helper","text":"ordinary API"}`, http.StatusForbidden)

	problem := req(tok, a2aTestRequest, "0.3", http.StatusOK)
	if obj(problem["error"])["code"] != float64(-32009) {
		t.Fatalf("version mismatch: %v", problem)
	}
	problem = req(tok, strings.Replace(a2aTestRequest, `"text":"Summarize the example."`, `"url":"https://example.com"`, 1), a2aVersion, http.StatusOK)
	if obj(problem["error"])["code"] != float64(-32005) {
		t.Fatalf("attachment accepted: %v", problem)
	}
	body := req(tok, a2aTestRequest, a2aVersion, http.StatusOK)
	task := obj(obj(body["result"])["task"])
	id, _ := task["id"].(string)
	if body["id"] != "send" || id == "" || obj(task["status"])["state"] != "TASK_STATE_COMPLETED" || len(sliceOf(task["artifacts"])) == 0 {
		t.Fatalf("unexpected completed task: %v", body)
	}
	run, err := remote.p.Runs.Get("a2a-tenant", id)
	if err != nil || run.Project != "A2A" || run.Agent != "helper" || !run.Actor.Bot || run.Actor.User != "" {
		t.Fatalf("not a governed machine run: %v %v", run, err)
	}
	if wire.Meta(run.Tag())[operations.MetaForceAsk] != "true" {
		t.Fatal("external request did not tighten tool approvals")
	}
	again := obj(obj(req(tok, a2aTestRequest, a2aVersion, http.StatusOK)["result"])["task"])
	if again["id"] != id {
		t.Fatalf("duplicate request was not joined: %v", again)
	}
	conflict := req(tok, strings.Replace(a2aTestRequest, "Summarize", "Delete", 1), a2aVersion, http.StatusOK)
	if obj(conflict["error"])["code"] != float64(-32602) {
		t.Fatalf("changed request reused a messageId: %v", conflict)
	}

	get := func(method, id string) map[string]any {
		return req(tok, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{"id":%q}}`, method, id), a2aVersion, http.StatusOK)
	}
	if got := get("GetTask", id); obj(got["result"])["id"] != id {
		t.Fatalf("could not poll task: %v", got)
	}
	if got := get("CancelTask", id); obj(got["error"])["code"] != float64(-32002) {
		t.Fatalf("canceled a terminal task: %v", got)
	}

	// A native run from the same subject, with the same agent and project,
	// still is no A2A task. Broader scopes belong to this test credential only.
	nativeTok := remote.machineAs(t, "svc-a2a", "a2a-tenant", "humagen:runs:write")
	native := want(t, remote, nativeTok, "POST", "/api/runs", `{"agent":"helper","text":"ordinary API","project":"A2A"}`, http.StatusAccepted)
	if got := get("GetTask", native["id"].(string)); obj(got["error"])["code"] != float64(-32001) {
		t.Fatalf("native run was exposed to A2A: %v", got)
	}
	owner := remote.person(t, "a2a-tenant", "a2a-owner", "Owner", "humagen-admins")
	membership := want(t, remote, owner, "GET", "/api/projects/A2A/members", "", http.StatusOK)
	want(t, remote, owner, "PUT", "/api/projects/A2A/members",
		fmt.Sprintf(`{"version":%v,"members":[{"who":"*","role":"viewer"},{"who":"a2a-owner","role":"owner"}]}`, membership["version"]), http.StatusOK)
	governor := remote.machineAs(t, "svc-a2a", "a2a-tenant", a2aTestWriteScope, "humagen:projects:govern")
	req(governor, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"GetTask","params":{"id":%q}}`, id), a2aVersion, http.StatusNotFound)
}

func TestA2ACancellationUsesTheDurableRun(t *testing.T) {
	f := newFixtureWith(t, platform.Config{AgentOptions: []native.Option{
		native.WithProvider(native.ProviderOffline, func(native.Spec) (sdktypes.Provider, error) { return holding{}, nil }),
	}})
	remote := a2aTestFixture(t, f)
	tok := remote.machineAs(t, "svc-a2a", "a2a-tenant", a2aTestWriteScope)
	req := func(payload string) map[string]any {
		t.Helper()
		res, out := remote.do(t, nil, "POST", a2aRPCPath, tok, payload, "Content-Type", "application/json", "A2A-Version", a2aVersion)
		if res.StatusCode != http.StatusOK || out["error"] != nil {
			t.Fatalf("A2A %d: %v", res.StatusCode, out)
		}
		return obj(out["result"])
	}
	sent := req(strings.Replace(a2aTestRequest, `"params":{`, `"params":{"configuration":{"returnImmediately":true},`, 1))
	id, _ := obj(sent["task"])["id"].(string)
	poll := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"GetTask","params":{"id":%q}}`, id)
	state := func() any { return obj(req(poll)["status"])["state"] }
	deadline := time.Now().Add(10 * time.Second)
	for got := state(); got != "TASK_STATE_WORKING"; got = state() {
		if time.Now().After(deadline) {
			t.Fatalf("task never started: %v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
	req(fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"CancelTask","params":{"id":%q}}`, id))
	for got := state(); got != "TASK_STATE_CANCELED"; got = state() {
		if time.Now().After(deadline) {
			t.Fatalf("task never ended: %v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
