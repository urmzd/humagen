package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
)

// Built-in over HTTP: anyone who reads agents reads what it holds; installing
// and removing take agents:write. A new workspace lists no agents, the
// installed ones join the directory, and removed ones leave it while their
// history still reads.
func TestTheStoreInstallsAndRemovesPackages(t *testing.T) {
	f := newFixtureWith(t, platform.Config{TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	admin := f.machine(t, "acme", everything...)
	reader := f.machine(t, "acme", "humagen:agents:read")
	names := func() map[string]bool {
		out := map[string]bool{}
		for _, item := range want(t, f, admin, "GET", "/api/agents", "", http.StatusOK)["agents"].([]any) {
			out[item.(map[string]any)["spec"].(map[string]any)["name"].(string)] = true
		}
		return out
	}
	if got := names(); len(got) != 0 {
		t.Fatalf("a new workspace lists %v", got)
	}
	store := want(t, f, reader, "GET", "/api/store/packages", "", http.StatusOK)["packages"].([]any)
	if len(store) != 1 || store[0].(map[string]any)["installed"] != false || store[0].(map[string]any)["title"] != "Built-in" {
		t.Fatalf("store = %v", store)
	}
	// A reader sees what the code agent would be granted, before anyone installs it.
	lead := store[0].(map[string]any)["agents"].([]any)[3].(map[string]any)
	if lead["name"] != platform.BuiltinCoder || lead["model"] != "offline" || len(lead["tools"].([]any)) != 13+len(platform.WebTools()) ||
		len(lead["connectors"].([]any)) != 1 || lead["connectors"].([]any)[0] != "github" || len(lead["tool_servers"].([]any)) != 0 ||
		len(lead["access"].(map[string]any)["spawn"].([]any)) != 3 {
		t.Fatalf("the code agent's listing = %v", lead)
	}

	want(t, f, reader, "POST", "/api/store/packages/built-in/install", "", http.StatusForbidden)
	added := want(t, f, admin, "POST", "/api/store/packages/built-in/install", "", http.StatusOK)
	if pkg := added["package"].(map[string]any); pkg["installed"] != true || len(added["added"].([]any)) != 10 {
		t.Fatalf("install = %v", added)
	}
	if got := names(); !got[platform.BuiltinWriter] || !got[platform.BuiltinAnalyst] || len(got) != 10 {
		t.Fatalf("after install the directory lists %v", got)
	}
	want(t, f, reader, "DELETE", "/api/store/packages/built-in", "", http.StatusForbidden)
	removed := want(t, f, admin, "DELETE", "/api/store/packages/built-in", "", http.StatusOK)
	if len(removed["retired"].([]any)) != 10 || removed["package"].(map[string]any)["installed"] != false {
		t.Fatalf("remove = %v", removed)
	}
	if got := names(); len(got) != 0 {
		t.Fatalf("after removal the directory lists %v", got)
	}
	want(t, f, admin, "POST", "/api/agents/writer/reset", `{"expected_rev":0}`, http.StatusNotFound)
	if history, err := f.p.Agents.History(t.Context(), "acme", platform.BuiltinWriter); err != nil || len(history) == 0 {
		t.Fatalf("history after removal: %v, %v", history, err)
	}
	other := f.machine(t, "globex", everything...)
	if pkg := want(t, f, other, "GET", "/api/store/packages", "", http.StatusOK)["packages"].([]any)[0].(map[string]any); pkg["installed"] != false {
		t.Fatalf("another workspace reads %v", pkg)
	}
}

func TestStoreReportsModelIssueBeforeInstall(t *testing.T) {
	f := newFixtureWith(t, platform.Config{ConfiguredModelsOnly: true, ShipBuiltins: true,
		Ext:           platform.Extensions{Providers: map[string]native.ProviderFunc{"team": func(native.Spec) (sdktypes.Provider, error) { t.Fatal("preflight called a model"); return nil, nil }}},
		DeclaredKinds: map[string]string{"team": platform.KindOpenAI}, DeclaredBuiltinModels: map[string]string{"team": "gpt-4-turbo"}})
	who := f.machine(t, "acme", everything...)
	list := want(t, f, who, "GET", "/api/store/packages", "", http.StatusOK)["packages"].([]any)
	agents := list[0].(map[string]any)["agents"].([]any)
	var issue string
	for _, item := range agents {
		a := item.(map[string]any)
		if a["name"] == platform.BuiltinSkillRunner {
			issue, _ = a["model_issue"].(string)
		}
	}
	if !strings.Contains(issue, "structured output") {
		t.Fatalf("issue %q", issue)
	}
	const install = "/api/store/packages/built-in/install"
	want(t, f, who, "POST", install+"?agent="+platform.BuiltinSkillRunner, "", http.StatusConflict)
	// The rest go in without it.
	added := want(t, f, who, "POST", install, "", http.StatusOK)["added"].([]any)
	if len(added) == 0 || slices.Contains(added, any(platform.BuiltinSkillRunner)) {
		t.Fatalf("installed %v", added)
	}
}

func TestPrivateModelCapabilitiesBeforeStoreInstall(t *testing.T) {
	f := newFixtureWith(t, platform.Config{ConfiguredModelsOnly: true, ShipBuiltins: true})
	who := f.machine(t, "acme", everything...)
	const provider = "/api/v1/model-providers/private"
	const install = "/api/v1/store/packages/built-in/install?agent=skill-runner"
	const setup = `{"kind":"openai","base_url":"http://localhost:8000/v1","model":"gpt-4.1-private"`
	put := func(extra string, status int) map[string]any {
		t.Helper()
		return want(t, f, who, "PUT", provider, setup+extra+"}", status)
	}
	put("", http.StatusOK)
	want(t, f, who, "POST", install, "", http.StatusConflict)
	put(`,"model_capabilities":{"gpt-4.1-private":["unknown"]}`, http.StatusBadRequest)
	put(`,"model_capabilities":{"gpt-4.1-private":["streaming","tools"],"other":["streaming","tools","structured_output"]}`, http.StatusOK)
	want(t, f, who, "POST", install, "", http.StatusConflict)
	put(`,"model_capabilities":{"gpt-4.1-private":["streaming","tools","structured_output"]}`, http.StatusOK)
	if got := put("", http.StatusOK); got["model_capabilities"] == nil {
		t.Fatal("same endpoint lost its declarations")
	}
	put(`,"model_capabilities":{}`, http.StatusOK)
	want(t, f, who, "POST", install, "", http.StatusConflict)
	put(`,"model_capabilities":{"gpt-4.1-private":["streaming","tools","structured_output"]}`, http.StatusOK)
	want(t, f, who, "POST", install, "", http.StatusOK)
	moved := want(t, f, who, "PUT", provider, strings.Replace(setup, "8000", "8001", 1)+"}", http.StatusOK)
	if moved["model_capabilities"] != nil {
		t.Fatal("declarations followed the model to another server")
	}
}
