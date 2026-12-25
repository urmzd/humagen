package platform

import (
	"context"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

func givenRolesFixture(t *testing.T, primary bool) (p *Platform, st state.Store, admin, bo string) {
	t.Helper()
	st = state.NewMemory()
	dir, err := people.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	if admin, err = dir.SignIn(t.Context(), "t", "https://issuer.test", "admin"); err != nil {
		t.Fatal(err)
	}
	if bo, err = dir.SignIn(t.Context(), "t", "https://issuer.test", "bo"); err != nil {
		t.Fatal(err)
	}
	pol, err := auth.ParsePolicy("test", "role operator { allow write on runs }\nrole admin { allow * on * }\ngrant admin to subject \""+admin+"\"\n")
	if err != nil {
		t.Fatal(err)
	}
	p, _ = linkFixture(t, func(c *Config) { c.RequirePrimaryPerson = primary; c.Backends.Shared = st; c.Policy = pol })
	return p, st, admin, bo
}

// Work done for a person who is not there, such as a schedule's, holds what an
// admin gave them, and no longer once it is taken away.
func TestWorkForAPersonHoldsTheirGivenRole(t *testing.T) {
	p, st, admin, bo := givenRolesFixture(t, true)
	who := p.byPolicy("t", admin)
	surface := func() auth.Principal { return principalOf(who, p.mapped(who, bo)) }
	mode := threads.Approval{Mode: threads.ApprovalAuto, By: bo, Roles: []string{"operator"}}
	holds := func(want bool) {
		t.Helper()
		for name, got := range map[string]auth.Principal{"work away": p.byPolicy("t", bo), "a surface": surface(), "an invitation": p.invitationReader("t", bo), "an approval mode": p.approvingFor("t", mode)} {
			if got.Can(auth.RunsWrite) != want {
				t.Fatalf("%s may start runs = %v, want %v", name, !want, want)
			}
		}
	}
	holds(false)
	if err := p.ChangeRole(t.Context(), who, bo, auth.Operator, "test"); err != nil {
		t.Fatal(err)
	}
	holds(true)
	if p.byPolicy("other", bo).Can(auth.RunsWrite) {
		t.Fatal("held in another workspace")
	}
	if err := p.ChangeRole(t.Context(), who, bo, "", "test"); err != nil {
		t.Fatal(err)
	}
	holds(false)
	if err := p.ChangeRole(t.Context(), who, bo, auth.Operator, "test"); err != nil {
		t.Fatal(err)
	}
	if err := people.DisableSignIn(t.Context(), st, "t", bo); err != nil {
		t.Fatal(err)
	}
	if p.byPolicy("t", bo).Can(auth.RunsWrite) || p.approvingFor("t", mode).Can(auth.RunsWrite) {
		t.Fatal("a disabled person still holds a role")
	}
}

// Without person IDs a role that was once given counts for nothing.
func TestGivenRolesCountOnlyUnderPrimarySignIn(t *testing.T) {
	p, _, admin, bo := givenRolesFixture(t, false)
	if err := p.People.ChangeRole(t.Context(), p.policy(), people.RoleChange{Tenant: "t", By: admin, Person: bo, Role: auth.Operator, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if p.byPolicy("t", bo).Can(auth.RunsWrite) || p.MayChangeRoles(p.byPolicy("t", admin)) {
		t.Fatal("a server without person IDs reads given roles")
	}
}

func TestFollowAccessEndsWhenAPersonIsDisabled(t *testing.T) {
	p, st, admin, bo := givenRolesFixture(t, true)
	if err := p.ChangeRole(t.Context(), p.byPolicy("t", admin), bo, auth.Operator, "test"); err != nil {
		t.Fatal(err)
	}
	follow := func(who auth.Principal) chan struct{} {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		ended := make(chan struct{})
		go p.followAccess(ctx, who, 10*time.Millisecond, func() { close(ended) })
		return ended
	}
	who := p.byPolicy("t", bo)
	ended := follow(who)
	select {
	case <-ended:
		t.Fatal("ended with nothing changed")
	case <-time.After(60 * time.Millisecond):
	}
	if err := people.DisableSignIn(t.Context(), st, "t", bo); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("a disabled person's connection stayed open")
	}
	// One opened as someone they no longer are ends at once.
	stale := p.byPolicy("t", admin)
	stale.Roles = []auth.Role{auth.Operator}
	select {
	case <-follow(stale):
	case <-time.After(5 * time.Second):
		t.Fatal("a connection with roles already changed stayed open")
	}
}
