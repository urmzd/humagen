package platform

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/spec"
)

const testOrg = "00000000-0000-0000-0000-000000000000"
const testRole = "arn:aws:iam::123456789012:role/humagen"

type tripFunc func(*http.Request) (*http.Response, error)

func (f tripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAWorkspaceSetsUpAProviderOnACloud(t *testing.T) {
	pool := "//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/humagen/providers/aws"
	vertex := &spec.Vertex{Project: "acme-ai", Location: "us-east5"}
	bedrock := &spec.Bedrock{Region: "us-east-1"}
	gcp := func(w spec.WorkloadIdentity) *spec.WorkloadIdentity { w.Source = "gcp"; return &w }
	for name, tc := range map[string]struct {
		in ModelProviderInput
		ok bool
	}{
		"claude on vertex":            {ModelProviderInput{Kind: KindAnthropic, Vertex: vertex}, true},
		"claude on vertex, key":       {ModelProviderInput{Kind: KindAnthropic, Vertex: vertex, Key: "k"}, false},
		"gemini on vertex, wif":       {ModelProviderInput{Kind: KindGoogle, Vertex: vertex, WorkloadIdentity: gcp(spec.WorkloadIdentity{IdentityProvider: pool})}, true},
		"vertex wif, no provider":     {ModelProviderInput{Kind: KindGoogle, Vertex: vertex, WorkloadIdentity: gcp(spec.WorkloadIdentity{})}, false},
		"gpt on vertex":               {ModelProviderInput{Kind: KindOpenAI, Vertex: vertex}, false},
		"vertex host in a location":   {ModelProviderInput{Kind: KindGoogle, Vertex: &spec.Vertex{Project: "p", Location: "evil.example/"}}, false},
		"claude on bedrock":           {ModelProviderInput{Kind: KindAnthropic, Bedrock: bedrock}, true},
		"claude on bedrock, key":      {ModelProviderInput{Kind: KindAnthropic, Bedrock: bedrock, Key: "k"}, true},
		"openai on bedrock, role":     {ModelProviderInput{Kind: KindOpenAI, Bedrock: bedrock, WorkloadIdentity: gcp(spec.WorkloadIdentity{ServiceAccount: testRole})}, true},
		"bedrock wif, no role":        {ModelProviderInput{Kind: KindOpenAI, Bedrock: bedrock, WorkloadIdentity: gcp(spec.WorkloadIdentity{})}, false},
		"bedrock host in a region":    {ModelProviderInput{Kind: KindOpenAI, Bedrock: &spec.Bedrock{Region: "x.evil.example/"}}, false},
		"bedrock and a base url":      {ModelProviderInput{Kind: KindOpenAI, Bedrock: bedrock, BaseURL: "https://a.example"}, false},
		"gemini on bedrock":           {ModelProviderInput{Kind: KindGoogle, Bedrock: bedrock}, false},
		"anthropic wif":               {ModelProviderInput{Kind: KindAnthropic, WorkloadIdentity: gcp(spec.WorkloadIdentity{FederationRule: "fdrl_x", Organization: testOrg})}, true},
		"wif and a key":               {ModelProviderInput{Kind: KindAnthropic, Key: "k", WorkloadIdentity: gcp(spec.WorkloadIdentity{FederationRule: "fdrl_x", Organization: testOrg})}, false},
		"a file the workspace names":  {ModelProviderInput{Kind: KindAnthropic, WorkloadIdentity: &spec.WorkloadIdentity{Source: "file", TokenFile: "/etc/shadow", FederationRule: "fdrl_x", Organization: testOrg}}, false},
		"a file the server lacks":     {ModelProviderInput{Kind: KindAnthropic, WorkloadIdentity: &spec.WorkloadIdentity{Source: "file", FederationRule: "fdrl_x", Organization: testOrg}}, false},
		"wif sent to another address": {ModelProviderInput{Kind: KindAnthropic, BaseURL: "https://a.example", WorkloadIdentity: gcp(spec.WorkloadIdentity{FederationRule: "fdrl_x", Organization: testOrg})}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := configured(t, Config{})
			_, err := p.SetModelProvider(context.Background(), admin("acme"), "team", tc.in)
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}

// Only the workspaces the operator lists may sign in as the server, and the
// server's token file is filled in where the provider is built.
func TestTheOperatorSaysWhoSignsInAsTheServer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, seen := configured(t, Config{IdentityTokenFile: file, ServerIdentity: func(tenant string) bool { return tenant == "acme" }})
	in := ModelProviderInput{Kind: KindOpenAI, Bedrock: &spec.Bedrock{Region: "us-east-1"}, WorkloadIdentity: &spec.WorkloadIdentity{Source: "file", ServiceAccount: testRole}}
	if _, err := p.SetModelProvider(t.Context(), admin("globex"), "aws", in); err == nil {
		t.Fatal("globex signed in as the server")
	}
	if got := p.IdentitySources("globex"); len(got) != 0 {
		t.Fatalf("globex is offered %v", got)
	}
	m, err := p.SetModelProvider(t.Context(), admin("acme"), "aws", in)
	if err != nil {
		t.Fatal(err)
	}
	if m.WorkloadIdentity.TokenFile != "" {
		t.Fatal("the server's file is shown")
	}
	build, ok := p.resolveProvider(workspaceRef("acme", "aws"))
	if !ok {
		t.Fatal("not resolved")
	}
	if _, err := build(native.Spec{Name: "a", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if got := (*seen)[0].block.WorkloadIdentity.TokenFile; got != file {
		t.Fatalf("token file = %q", got)
	}
}

// A vendor's key never follows a provider to a cloud.
func TestAKeyStaysWithTheHostItWasGivenFor(t *testing.T) {
	p, _ := configured(t, Config{})
	if _, err := p.SetModelProvider(t.Context(), admin("acme"), "anthropic", ModelProviderInput{Kind: KindAnthropic, Key: "sk"}); err != nil {
		t.Fatal(err)
	}
	m, err := p.SetModelProvider(t.Context(), admin("acme"), "anthropic", ModelProviderInput{Kind: KindAnthropic, Bedrock: &spec.Bedrock{Region: "us-east-1"}})
	if err != nil || m.KeyStored {
		t.Fatalf("provider = %+v, %v", m, err)
	}
}

// With only a server of its own, a workspace's shipped agents run on the
// model named for it. A chain someone edited stays as they left it.
func TestShippedAgentsRunOnTheModelNamedForAServer(t *testing.T) {
	p, _ := configured(t, Config{PreinstallBuiltins: true, ShipBuiltins: true})
	if got := p.Readiness(t.Context(), "acme"); got.Cause != ReadyNoProvider {
		t.Fatalf("readiness = %+v", got)
	}
	if _, err := p.SetModelProvider(t.Context(), admin("acme"), "local", ModelProviderInput{Kind: KindOpenAI, BaseURL: "http://127.0.0.1:8000/v1", Model: "qwen3", ModelCapabilities: spec.ModelCapabilities{"qwen3": {"streaming", "tools", "structured_output"}}}); err != nil {
		t.Fatal(err)
	}
	if got := p.Readiness(t.Context(), "acme"); !got.OK {
		t.Fatalf("readiness = %+v", got)
	}
	entry, err := p.Catalog().Get(t.Context(), "acme", p.cfg.EntryAgent, 0)
	if err != nil {
		t.Fatal(err)
	}
	run := func(chain []wire.ModelRef, revision wire.Revision) (native.Spec, error) {
		def, err := wire.EvaluationDefinition(wire.AgentSpec{Name: entry.Spec.Name, SystemPrompt: "-", Provider: chain[0].Provider, Model: chain[0].Model, Fallbacks: chain[1:]})
		if err != nil {
			t.Fatal(err)
		}
		req, err := p.resolveRevisionModel(runtime.Request{Tenant: "acme", Definition: def}, revision)
		return req.Definition.Spec, err
	}
	got, err := run(BuiltinChain, entry)
	if err != nil || got.Provider != workspaceRef("acme", "local") || got.Model != "qwen3" {
		t.Fatalf("shipped chain runs on %s/%s, %v", got.Provider, got.Model, err)
	}
	custom := entry
	custom.CreatedBy = "ada"
	if _, err := run(BuiltinChain, custom); err == nil {
		t.Fatal("a customized revision gained an unlisted provider")
	}
	if _, err := run(BuiltinChain[:2], custom); err == nil {
		t.Fatal("a partial match gained an unlisted provider")
	}
	if _, err := run([]wire.ModelRef{{Provider: KindAnthropic, Model: "claude-sonnet-4-6"}}, custom); err == nil {
		t.Fatal("an edited chain was sent to another provider")
	}
	// Named for a provider in the chain, it takes that provider's place.
	if _, err := p.SetModelProvider(t.Context(), admin("acme"), "openai", ModelProviderInput{Kind: KindOpenAI, Key: "sk", Model: "gpt-other", ModelCapabilities: spec.ModelCapabilities{"gpt-other": {"streaming", "tools", "structured_output"}}}); err != nil {
		t.Fatal(err)
	}
	got, err = run(BuiltinChain, entry)
	if err != nil || got.Model != "gpt-other" || len(got.Fallbacks) != 1 || got.Fallbacks[0].Model != "qwen3" {
		t.Fatalf("chain = %s then %v, %v", got.Model, got.Fallbacks, err)
	}
}

func TestBedrockSignsForItsRegionAndNowhereElse(t *testing.T) {
	var got *http.Request
	next := tripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	send := func(tr bedrockTransport, url string) error {
		r, err := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"a":1}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("X-Api-Key", "sk-ant-other")
		_, err = tr.RoundTrip(r)
		return err
	}
	const url = "https://bedrock-mantle.us-east-1.api.aws/anthropic/v1/messages"
	signed := bedrockTransport{region: "us-east-1", creds: credentials.NewStaticCredentialsProvider("AKID", "secret", "session"), next: next}
	if err := send(signed, url); err != nil {
		t.Fatal(err)
	}
	if a := got.Header.Get("Authorization"); !strings.Contains(a, "/us-east-1/bedrock-mantle/aws4_request") || got.Header.Get("X-Api-Key") != "" {
		t.Fatalf("headers = %v", got.Header)
	}
	if body, _ := io.ReadAll(got.Body); string(body) != `{"a":1}` {
		t.Fatalf("body = %s", body)
	}
	if err := send(bedrockTransport{region: "us-east-1", key: "bk", next: next}, url); err != nil || got.Header.Get("Authorization") != "Bearer bk" {
		t.Fatalf("keyed: %v, %v", err, got.Header)
	}
	got = nil
	for _, elsewhere := range []string{"https://evil.example/", "http://bedrock-mantle.us-east-1.api.aws/", "https://bedrock-mantle.us-west-2.api.aws/"} {
		if err := send(signed, elsewhere); err == nil || got != nil {
			t.Fatalf("signed a request to %s", elsewhere)
		}
	}
}

func TestBedrockModelTakesEitherName(t *testing.T) {
	for _, in := range []string{"claude-sonnet-5-5", "anthropic.claude-sonnet-5-5"} {
		if onWire, known := bedrockModel(in); onWire != "anthropic.claude-sonnet-5-5" || known != "claude-sonnet-5-5" {
			t.Fatalf("%s = %s, %s", in, onWire, known)
		}
	}
}

// A workspace's sign-in is kept between turns, so its tokens are shared.
func TestAWorkspacesSignInIsKept(t *testing.T) {
	w := NewUnprotectedModels(nil, nil)
	b := spec.ModelBlock{Bedrock: &spec.Bedrock{Region: "us-east-1"}, WorkloadIdentity: &spec.WorkloadIdentity{Source: "gcp", ServiceAccount: testRole}}
	one, err := w.signIn(KindOpenAI, b, false)
	if err != nil {
		t.Fatal(err)
	}
	if two, _ := w.signIn(KindOpenAI, b, false); two != one {
		t.Fatal("built again")
	}
	b.Bedrock = &spec.Bedrock{Region: "us-west-2"}
	if other, _ := w.signIn(KindOpenAI, b, false); other == one {
		t.Fatal("another region shares it")
	}
}

func TestAWorkspaceNamesOnlyPublicRegistries(t *testing.T) {
	for _, bad := range []string{"", "localhost", "registry", "10.0.0.1", "ghcr.io:5000", "ghcr.io/acme", "metadata.google.internal", "a.local", "[::1]"} {
		if checkRegistry(bad) == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if err := checkRegistry("ghcr.io"); err != nil {
		t.Error(err)
	}
	addr := "93.184.216.34"
	p := &Platform{cfg: Config{SandboxImages: &ImageConfig{Registries: []string{"registry.corp"}, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(addr)}, nil
	}}}}
	if err := p.checkRegistryHost(t.Context(), "ghcr.io/a/b:1"); err != nil {
		t.Error(err)
	}
	addr = "10.0.0.5"
	if p.checkRegistryHost(t.Context(), "ghcr.io/a/b:1") == nil {
		t.Error("a private address was taken")
	}
	if err := p.checkRegistryHost(t.Context(), "registry.corp/a:1"); err != nil {
		t.Error("the deployment's own registry was refused:", err)
	}
}
