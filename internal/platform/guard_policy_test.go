package platform

import (
	"context"
	"errors"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"
	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/internal/egressscope"
	"github.com/urmzd/humagen/internal/guardtest"
	"github.com/urmzd/humagen/pkg/auth"
)

func consolePolicyPlatform(t *testing.T, m *guardtest.Models, console bool) *Platform {
	t.Helper()
	p, err := New(Config{Workspace: t.TempDir(), ProtectedChat: NewProtectedChat(m.Guard, egressscope.For, nil, nil), GuardConsolePolicy: console})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// say sends one request with tenant's provider, and returns the policy from
// the console the guard was asked with.
func say(t *testing.T, m *guardtest.Models, build native.ProviderFunc, tenant string) dataguard.ConsolePolicy {
	t.Helper()
	provider, err := build(native.Spec{Name: "a", Model: "claude-sonnet-5-5"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := provider.Stream(egressscope.Stored(t.Context(), tenant, "site"), sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{sdktypes.UserMsg(sdktypes.Text("hello"))})})
	if err != nil {
		t.Fatal(err)
	}
	for d := range out {
		if e, ok := d.(sdktypes.ErrorDelta); ok {
			t.Fatal(e.Error)
		}
	}
	_, decisions, _ := m.Snapshot()
	return decisions[len(decisions)-1].Console
}

// An approval reaches the guard with each request of the provider it is for,
// at the address it was given for, until it is taken back.
func TestAnApprovedAddressIsSaidToTheGuard(t *testing.T) {
	m := guardtest.Start(t)
	p := consolePolicyPlatform(t, m, true)
	yes, no := true, false
	in := ModelProviderInput{Kind: KindAnthropic, BaseURL: m.URL(), Key: "k"}
	set := func(in ModelProviderInput) ModelProvider {
		t.Helper()
		got, err := p.SetModelProvider(t.Context(), admin("acme"), "house", in)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	set(in)
	build, ok := p.resolveProvider(workspaceRef("acme", "house"))
	if !ok {
		t.Fatal("no provider")
	}
	if got := say(t, m, build, "acme"); got != (dataguard.ConsolePolicy{}) {
		t.Fatalf("nothing is set, yet the guard was told %+v", got)
	}
	in.GuardApproved = &yes
	if a := set(in).GuardApproval; a == nil || a.By != admin("acme").Subject {
		t.Fatalf("approval = %+v", a)
	}
	// The provider was built before the approval: each request reads it.
	if got := say(t, m, build, "acme"); !got.Approved {
		t.Fatalf("console = %+v", got)
	}
	// It is acme's alone.
	if p.guardApproves("globex", "house", p.providerBlock(p.ModelProviders("acme")[0])) {
		t.Fatal("another workspace is approved")
	}
	// Left out, a change keeps it; a new address does not.
	in.GuardApproved = nil
	in.Model = "claude-sonnet-5-5"
	if set(in).GuardApproval == nil {
		t.Fatal("an edit at the same address dropped the approval")
	}
	moved := in
	moved.BaseURL = "https://elsewhere.example"
	if set(moved).GuardApproval != nil {
		t.Fatal("the approval followed the provider to another address")
	}
	if got := say(t, m, build, "acme"); got.Approved {
		t.Fatal("a provider built for the old address is still approved")
	}
	set(in)
	if _, err := p.SetGuardApproval(t.Context(), admin("acme"), "house", true); err != nil {
		t.Fatal(err)
	}
	if got := say(t, m, build, "acme"); !got.Approved {
		t.Fatal("not approved")
	}
	if _, err := p.SetGuardApproval(t.Context(), admin("acme"), "house", false); err != nil {
		t.Fatal(err)
	}
	if got := say(t, m, build, "acme"); got.Approved {
		t.Fatal("the approval was taken back, yet the next request carried it")
	}
	in.GuardApproved = &no
	if set(in).GuardApproval != nil {
		t.Fatal("approved")
	}
	// The guard sends over TLS alone.
	in.BaseURL, in.GuardApproved = "http://models.example", &yes
	if _, err := p.SetModelProvider(t.Context(), admin("acme"), "plain", in); !errors.Is(err, ErrModelProvider) {
		t.Fatalf("plain http: %v", err)
	}
}

func TestTheGuardsPolicyIsSetInTheConsole(t *testing.T) {
	m := guardtest.Start(t)
	p := consolePolicyPlatform(t, m, true)
	if g := p.Guard("acme"); g == nil || !g.Configurable || g.OpenProjects || g.Inspect != dataguard.InspectModel {
		t.Fatalf("guard = %+v", g)
	}
	open := GuardPolicy{OpenProjects: true, Inspect: dataguard.InspectSecrets}
	if _, err := p.SetGuardPolicy(auth.Principal{Tenant: "acme", Subject: "bo"}, open); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("anyone may set it: %v", err)
	}
	if _, err := p.SetGuardPolicy(admin("acme"), GuardPolicy{Inspect: "off"}); !errors.Is(err, ErrGuardPolicy) {
		t.Fatalf("inspection off: %v", err)
	}
	if _, err := p.SetGuardPolicy(admin("acme"), open); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetModelProvider(context.Background(), admin("acme"), "house", ModelProviderInput{Kind: KindAnthropic, BaseURL: m.URL(), Key: "k"}); err != nil {
		t.Fatal(err)
	}
	build, _ := p.resolveProvider(workspaceRef("acme", "house"))
	if got := say(t, m, build, "acme"); got != (dataguard.ConsolePolicy{OpenProjects: true, Inspect: dataguard.InspectSecrets}) {
		t.Fatalf("console = %+v", got)
	}
	if got := p.Guard("globex"); got.OpenProjects || got.Inspect != dataguard.InspectModel {
		t.Fatalf("another workspace's guard = %+v", got)
	}
}

// Where the deployment keeps the policy to itself, nothing here sets it.
func TestADeploymentKeepsItsGuardsPolicy(t *testing.T) {
	m := guardtest.Start(t)
	p := consolePolicyPlatform(t, m, false)
	if g := p.Guard("acme"); g == nil || g.Configurable {
		t.Fatalf("guard = %+v", g)
	}
	if _, err := p.SetGuardPolicy(admin("acme"), GuardPolicy{OpenProjects: true, Inspect: "model"}); !errors.Is(err, ErrGuardPolicy) {
		t.Fatal(err)
	}
	yes := true
	in := ModelProviderInput{Kind: KindAnthropic, BaseURL: m.URL(), Key: "k", GuardApproved: &yes}
	if _, err := p.SetModelProvider(t.Context(), admin("acme"), "house", in); !errors.Is(err, ErrModelProvider) {
		t.Fatal(err)
	}
}
