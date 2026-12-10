package platform_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	github "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/signature"

	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/webhooktest"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/credref"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
)

// guardedModels is a primary sign-in deployment whose every model request
// goes through the real chat transport to a fake data guard, which approves
// what it is asked and records it, and then to a fake Anthropic API.
type guardedModels struct {
	mu sync.Mutex
	// scopes is what the deployment's scope function returned, per attempt.
	scopes []egressscope.Scope
	// decisions is every request the guard was asked to decide.
	decisions []guardDecision
	// sent is the size of every request the provider received.
	sent []int
	// script is what the provider answers first, one streamed message per
	// request; once it is used up, every request is answered with text.
	script []string
}

type guardDecision struct {
	scope       egressscope.Scope
	destination string
	bytes       int
	model       string
}

func (g *guardedModels) snapshot() ([]egressscope.Scope, []guardDecision, []int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]egressscope.Scope(nil), g.scopes...), append([]guardDecision(nil), g.decisions...), append([]int(nil), g.sent...)
}

// guardIdentity writes the TLS directory a workload's guard client reads:
// the guard's CA and a client certificate.
func guardIdentity(t *testing.T, guard *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "workload"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]*pem.Block{
		"ca.crt":  {Type: "CERTIFICATE", Bytes: guard.Certificate().Raw},
		"tls.crt": {Type: "CERTIFICATE", Bytes: der},
		"tls.key": {Type: "PRIVATE KEY", Bytes: pkcs8},
	} {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// anthropicText is a streamed Anthropic message that says text.
func anthropicText(text string) string {
	quoted, _ := json.Marshal(text)
	return anthropicStream(`{"type":"text","text":""}`, `{"type":"text_delta","text":`+string(quoted)+`}`, "end_turn")
}

// anthropicToolUse is a streamed Anthropic message that calls one tool.
func anthropicToolUse(id, name, input string) string {
	quoted, _ := json.Marshal(input)
	return anthropicStream(`{"type":"tool_use","id":"`+id+`","name":"`+name+`","input":{}}`, `{"type":"input_json_delta","partial_json":`+string(quoted)+`}`, "tool_use")
}

func anthropicStream(block, delta, stop string) string {
	events := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":` + block + `}`,
		`{"type":"content_block_delta","index":0,"delta":` + delta + `}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"` + stop + `","stop_sequence":null},"usage":{"output_tokens":1}}`,
		`{"type":"message_stop"}`,
	}
	var b strings.Builder
	for _, e := range events {
		var kind struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(e), &kind)
		b.WriteString("event: " + kind.Type + "\ndata: " + e + "\n\n")
	}
	return b.String()
}

// guardedStage starts a primary sign-in platform on a guarded Anthropic
// declaration, as production runs: the built-in agents (the entry agent
// "humagen" included) on claude-sonnet-5-5, and the guard's scope taken
// from Platform.ModelEgressScope, as internal/app wires it.
func guardedStage(t *testing.T, f *fakes) (*platform.Platform, *guardedModels) {
	t.Helper()
	g := &guardedModels{}
	guard := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Scope       egressscope.Scope `json:"scope"`
			Destination string            `json:"destination"`
			Document    string            `json:"document"`
		}
		if r.URL.Path != "/v3/chat" || json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var doc struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal([]byte(in.Document), &doc)
		g.mu.Lock()
		g.decisions = append(g.decisions, guardDecision{in.Scope, in.Destination, len(in.Document), doc.Model})
		g.mu.Unlock()
		w.Header().Set("Humagen-Guard-Decision", "chat-allow-v3")
		w.WriteHeader(http.StatusNoContent)
	}))
	guard.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	guard.StartTLS()
	t.Cleanup(guard.Close)
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.sent = append(g.sent, len(body))
		answer := anthropicText("Reviewed")
		if len(g.script) > 0 {
			answer, g.script = g.script[0], g.script[1:]
		}
		g.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(provider.Close)
	orig := http.DefaultTransport
	http.DefaultTransport = provider.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = orig })

	client, err := dataguard.NewClient(guard.URL, guardIdentity(t, guard))
	if err != nil {
		t.Fatal(err)
	}
	var host atomic.Pointer[platform.Platform]
	registry := platform.NewProtectedChat(client, func(ctx context.Context) egressscope.Scope {
		s := host.Load().ModelEgressScope(ctx)
		g.mu.Lock()
		g.scopes = append(g.scopes, s)
		g.mu.Unlock()
		return s
	}, slog.New(slog.DiscardHandler), nil)
	registry.Declare("anthropic", "anthropic", spec.ModelBlock{BaseURL: provider.URL, Key: &spec.Ref{Ref: "env:TEST"}}, credref.Resolver{LookupEnv: func(string) (string, bool) { return "dummy", true }})
	cfg := f.config()
	cfg.Workspace = t.TempDir()
	cfg.Log = slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg.StopGrace = 2 * time.Second
	cfg.RequirePrimaryPerson = true
	cfg.ProtectedChat = registry
	cfg.DeclaredKinds = map[string]string{"anthropic": "anthropic"}
	cfg.TestBuiltinProvider, cfg.TestBuiltinModel = "anthropic", "claude-sonnet-5-5"
	p, err := platform.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	host.Store(p)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("platform stopped with %v", err)
		}
	})
	return p, g
}

// githubMention posts a signed "@humagen" comment on a pull request.
func githubMention(t *testing.T, p *platform.Platform, delivery string, number int, login, text string) string {
	t.Helper()
	quoted, _ := json.Marshal(text)
	body := `{"action":"created","installation":{"id":101},"repository":{"full_name":"acme/site","name":"site","owner":{"login":"acme"}},` +
		`"sender":{"login":"` + login + `","type":"User","id":583231},"issue":{"number":` + strconv.Itoa(number) + `,"pull_request":{"url":"https://api.github.com/repos/acme/site/pulls/` + strconv.Itoa(number) + `"}},` +
		`"comment":{"id":` + strconv.Itoa(1000+number) + `,"body":` + string(quoted) + `,"user":{"login":"` + login + `","id":583231},"author_association":"COLLABORATOR"}}`
	mac := hmac.New(sha256.New, []byte("secret-gh"))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, "/connectors/github", strings.NewReader(body))
	r.Header.Set(signature.HeaderGitHubSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("X-GitHub-Event", "issue_comment")
	r.Header.Set("X-GitHub-Delivery", webhooktest.GitHubDeliveryID(delivery))
	w := httptest.NewRecorder()
	p.IngressHandler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s answered %d", delivery, w.Code)
	}
	return webhooktest.GitHubEventID(body)
}

// A pull request mention on a primary sign-in deployment starts a run that
// acts for nobody: GitHub logins map to no person there. Its first model
// request still carries the run's placement to the guard: the tenant and
// the project the client files in. Without it the chat transport withholds
// the request before the guard sees it, so the guard logs nothing.
func TestAGitHubMentionsFirstModelRequestCarriesItsProject(t *testing.T) {
	f := &fakes{}
	p, g := guardedStage(t, f)
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: "ada"}, platform.ProjectInput{Name: "site"}); err != nil {
		t.Fatal(err)
	}
	in := platform.ClientInput{
		Client: clients.Client{
			ID: "gh", Name: "GitHub", Surface: clients.GitHub, Enabled: true,
			Identity: clients.Identity{Owners: []string{"acme"}, Installation: "101"}, DefaultAgent: platform.BuiltinEntry,
			Home:   &clients.Home{Project: "site"},
			GitHub: &clients.GitHubOptions{Login: "humagen[bot]"},
		},
		Token: clients.SecretInput{Value: "token-gh"}, SigningSecret: clients.SecretInput{Value: "secret-gh"},
	}
	create(t, p, tenant, in)
	// The model reads the pull request before it answers, so the second
	// request carries the description and the clipped patches.
	g.script = []string{anthropicToolUse("toolu_1", platform.ToolGetContext, `{"request":"the pull request description and its patches"}`)}
	// The pull request as production saw it: a long description and ten
	// changed files whose patches get_context clips.
	pr := github.Context{}
	pr.Subject.Number, pr.Subject.Title, pr.Subject.State = 815, "Show agents and failures inside background tasks", "open"
	pr.Subject.Body = strings.Repeat("The console lists each background task with the agents it called and why a step failed. ", 40)[:3500]
	pr.Subject.Head.SHA, pr.Subject.Head.Ref = strings.Repeat("ab", 20), "feat/background-agents"
	pr.Subject.User.Login, pr.Subject.User.ID = "octocat", 583231
	for i := range 10 {
		pr.Files = append(pr.Files, github.ContextFile{Filename: "apps/console/src/task" + strconv.Itoa(i) + ".tsx", Status: "modified", Patch: "@@ -1,40 +1,60 @@\n" + strings.Repeat("+export const row = (task: Task) => task.agents.map((a) => a.name).join(\", \");\n", 40)})
	}
	if err := f.githubFor("token-gh").SeedContext(github.Ref{Owner: "acme", Repo: "site", Number: 815}, pr); err != nil {
		t.Fatal(err)
	}
	event := githubMention(t, p, "mention-815", 815, "octocat", "@humagen review please")
	run := awaitEnded(t, p, runtime.RunID(tenant, event))
	scopes, decisions, sent := g.snapshot()
	t.Logf("run: agent=%s origin=%s project=%q thread=%q actor=%+v status=%s error=%q", run.Agent, run.Origin, run.Project, run.Thread, run.Actor, run.Status, run.Error)
	t.Logf("scope function returned %v; guard decisions %+v; provider requests %v", scopes, decisions, sent)
	want := egressscope.Scope{Tenant: tenant, Project: "site"}
	if len(decisions) == 0 || decisions[0].scope != want {
		t.Fatalf("the first model request reached the guard as %+v, want scope %+v", decisions, want)
	}
	for i, d := range decisions {
		if d.scope != want || !strings.HasSuffix(d.destination, "/v1/messages") || d.bytes != sent[i] {
			t.Fatalf("model request %d reached the guard as %+v and the provider with %d bytes", i, d, sent[i])
		}
	}
	if run.Status != runs.Completed || len(decisions) < 2 {
		t.Fatalf("run %s after %d model requests: %s", run.Status, len(decisions), run.Error)
	}
	// The run is the client's work: once the client is disabled, its model
	// requests have no scope again.
	claim := isolation.WithRun(t.Context(), isolation.NewRun(nil, isolation.Request{Tenant: tenant, Run: run.ID}, nil))
	if got := p.ModelEgressScope(claim); got != want {
		t.Fatalf("scope while the client is enabled = %+v", got)
	}
	in.Enabled = false
	if _, err := p.UpdateClient(t.Context(), tenant, "gh", "test", in); err != nil {
		t.Fatal(err)
	}
	if got := p.ModelEgressScope(claim); got != (egressscope.Scope{}) {
		t.Fatalf("a disabled client's run kept model scope %+v", got)
	}
}

// A console session is named by a small model in the background. That call
// is the session's: its tenant and project, while the person who started it
// is still active, never an empty scope the transport withholds.
func TestASessionTitleRequestCarriesTheSessionsProject(t *testing.T) {
	f := &fakes{}
	p, g := guardedStage(t, f)
	owner, err := p.People.SignIn(t.Context(), tenant, "https://primary.example", "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateProject(t.Context(), tenant, projects.Writer{By: owner}, platform.ProjectInput{Name: "launch"}); err != nil {
		t.Fatal(err)
	}
	who := auth.Principal{Tenant: tenant, Subject: owner, Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	view, err := p.StartSession(t.Context(), who, platform.SessionInput{Project: "launch", Text: "Plan the launch checklist for the new billing page"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		_, decisions, _ := g.snapshot()
		titled := false
		for _, d := range decisions {
			titled = titled || d.model == "claude-haiku-5-5"
		}
		if titled || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	scopes, decisions, sent := g.snapshot()
	t.Logf("session %s; scope function returned %v; guard decisions %+v; provider requests %v", view.ID, scopes, decisions, sent)
	want := egressscope.Scope{Tenant: tenant, Project: "launch"}
	for _, d := range decisions {
		if d.model == "claude-haiku-5-5" {
			if d.scope != want {
				t.Fatalf("the title request reached the guard as %+v, want %+v", d.scope, want)
			}
			return
		}
	}
	t.Fatalf("the title request never reached the guard")
}
