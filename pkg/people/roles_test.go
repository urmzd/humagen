package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

const testRoles = `
role viewer { allow read on * }
role operator extends viewer { allow write on runs, projects }
role admin { allow * on * }
`

type roleFixture struct {
	*Store
	t   *testing.T
	pol *auth.Policy
	at  time.Time
	// owner is the admin the policy grants the role to.
	owner string
}

func (f *roleFixture) person(tenant, name string) string {
	f.t.Helper()
	id, err := f.SignIn(f.t.Context(), tenant, "issuer", name)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *roleFixture) change(by, person string, was, role auth.Role) error {
	f.at = f.at.Add(time.Second)
	return f.ChangeRole(f.t.Context(), f.pol, RoleChange{Tenant: "acme", By: by, Person: person, Was: was, Role: role, At: f.at})
}

func (f *roleFixture) holds(person string, want ...auth.Role) {
	f.t.Helper()
	got, err := f.RolesOf(f.t.Context(), f.pol, "acme", person)
	if err != nil || !slices.Equal(got, want) {
		f.t.Fatalf("roles = %v, %v, want %v", got, err, want)
	}
}

func newRoles(t *testing.T, st state.Store, roles, grant string) *roleFixture {
	t.Helper()
	s, err := Open(st)
	if err != nil {
		t.Fatal(err)
	}
	f := &roleFixture{Store: s, t: t, at: time.Now()}
	f.owner = f.person("acme", "owner")
	if f.pol, err = auth.ParsePolicy("test", roles+fmt.Sprintf("grant %s to subject %q\n", grant, f.owner)); err != nil {
		t.Fatal(err)
	}
	return f
}

func refused(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: %v, want %v", what, err, want)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnAdminGivesChangesAndTakesAwayARole(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		f := newRoles(t, open(t), testRoles, "admin")
		bo := f.person("acme", "bo")
		ok(t, f.Wait("acme", bo, "Bo", f.at))
		f.holds(bo)
		ok(t, f.change(f.owner, bo, "", auth.Operator))
		f.holds(bo, auth.Operator)
		if left, err := f.Waiting("acme", f.at); err != nil || len(left) != 0 {
			t.Fatalf("still waiting: %v, %v", left, err)
		}
		listed, err := f.Get("acme", bo)
		if err != nil || listed.Name != "Bo" || !slices.Equal(listed.Roles, []string{"operator"}) || !listed.SeenAt.IsZero() {
			t.Fatalf("the directory lists %+v, %v", listed, err)
		}
		refused(t, "a change to a role read before", f.change(f.owner, bo, "", auth.Viewer), ErrRoleChanged)
		ok(t, f.change(f.owner, bo, auth.Operator, auth.Viewer))
		f.holds(bo, auth.Viewer)
		ok(t, f.change(f.owner, bo, auth.Viewer, ""))
		f.holds(bo)
		if listed, err = f.Get("acme", bo); err != nil || len(listed.Roles) != 0 {
			t.Fatalf("the directory keeps %+v, %v", listed, err)
		}
		// Holding none again, they wait again.
		if left, err := f.Waiting("acme", f.at); err != nil || len(left) != 1 {
			t.Fatalf("not waiting: %v, %v", left, err)
		}
	})
}

func TestAPolicyRoleStaysBesideTheOneGiven(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	ok(t, f.change(f.owner, f.owner, "", auth.Viewer))
	f.holds(f.owner, auth.Admin, auth.Viewer)
	ok(t, f.change(f.owner, f.owner, auth.Viewer, ""))
	f.holds(f.owner, auth.Admin)
}

func TestOnlyAnActiveAdminChangesARole(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	bo, cy := f.person("acme", "bo"), f.person("acme", "cy")
	refused(t, "someone with no role", f.change(bo, cy, "", auth.Viewer), ErrNotAdmin)
	refused(t, "themselves", f.change(bo, bo, "", auth.Admin), ErrNotAdmin)
	ok(t, f.change(f.owner, bo, "", auth.Operator))
	refused(t, "an operator", f.change(bo, cy, "", auth.Viewer), ErrNotAdmin)
	ok(t, f.change(f.owner, bo, auth.Operator, auth.Admin))
	ok(t, f.change(bo, cy, "", auth.Viewer))
	ok(t, DisableSignIn(t.Context(), st, "acme", bo))
	refused(t, "a disabled admin", f.change(bo, cy, auth.Viewer, auth.Admin), ErrNotAdmin)
	refused(t, "a role for someone disabled", f.change(f.owner, bo, auth.Admin, auth.Viewer), ErrDisabled)
	ok(t, f.change(f.owner, bo, auth.Admin, ""))
}

func TestARoleNeverLeavesItsWorkspace(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	other := f.person("globex", "bo")
	refused(t, "another workspace's person", f.change(f.owner, other, "", auth.Viewer), ErrNotFound)
	refused(t, "nobody", f.change(f.owner, "person:"+"ABCDEFGHIJKLMNOPQRSTUVWXYZ", "", auth.Viewer), ErrNotFound)
	refused(t, "a subject that is no person ID", f.change(f.owner, "tailscale:ada", "", auth.Viewer), ErrInvalid)
	// The policy names no tenant, but its admin's ID is one of acme's.
	err := f.ChangeRole(t.Context(), f.pol, RoleChange{Tenant: "globex", By: f.owner, Person: other, Role: auth.Admin, At: f.at})
	refused(t, "an admin elsewhere", err, ErrNotAdmin)
	bo := f.person("acme", "bo")
	ok(t, f.change(f.owner, bo, "", auth.Admin))
	if got, err := f.RolesOf(t.Context(), f.pol, "globex", bo); err != nil || len(got) != 0 {
		t.Fatalf("held in another workspace: %v, %v", got, err)
	}
}

func TestNobodyGivesMoreThanTheirOwn(t *testing.T) {
	// This policy's admin may not write billing, and its owner may.
	f := newRoles(t, state.NewMemory(), `
role viewer { allow read on * }
role admin { allow read on * allow write on people, runs }
role owner { allow * on * }
role frozen { deny write on billing }
`, "admin")
	bo := f.person("acme", "bo")
	refused(t, "a wider role", f.change(f.owner, bo, "", "owner"), ErrBeyondOwn)
	refused(t, "a wider role for oneself", f.change(f.owner, f.owner, "", "owner"), ErrBeyondOwn)
	refused(t, "an unknown role", f.change(f.owner, bo, "", "root"), ErrInvalid)
	ok(t, f.change(f.owner, bo, "", auth.Viewer))
	if !MayGive(f.pol, []auth.Role{"owner"}, auth.Admin) || MayGive(f.pol, []auth.Role{auth.Admin}, "owner") {
		t.Fatal("MayGive disagrees")
	}

	// Taking a deny away gives what it kept back.
	pol, err := auth.ParsePolicy("test", `
role admin { allow read on * allow write on people }
role owner { allow * on * }
role frozen { deny write on billing }
grant admin to subject "`+f.owner+`"
grant owner to subject "`+bo+`"`)
	ok(t, err)
	f.pol = pol
	refused(t, "someone with owner alone", f.change(bo, bo, auth.Viewer, "frozen"), ErrNotAdmin)
	ok(t, f.change(f.owner, bo, auth.Viewer, "frozen"))
	refused(t, "a deny taken away", f.change(f.owner, bo, "frozen", ""), ErrBeyondOwn)
}

func TestAWorkspaceKeepsAnAdmin(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	bo, cy := f.person("acme", "bo"), f.person("acme", "cy")
	ok(t, f.change(f.owner, bo, "", auth.Admin))
	ok(t, f.change(bo, cy, "", auth.Admin))
	// The policy's admin can no longer sign in, so does not count.
	ok(t, DisableSignIn(t.Context(), st, "acme", f.owner))
	ok(t, f.change(cy, bo, auth.Admin, auth.Viewer))
	refused(t, "the last admin's own change", f.change(cy, cy, auth.Admin, auth.Operator), ErrLastAdmin)
	refused(t, "the last admin's removal", f.change(cy, cy, auth.Admin, ""), ErrLastAdmin)
	f.holds(cy, auth.Admin)
	// An admin who is disabled does not count either.
	ok(t, f.change(cy, bo, auth.Viewer, auth.Admin))
	ok(t, DisableSignIn(t.Context(), st, "acme", bo))
	refused(t, "the last who can sign in", f.change(cy, cy, auth.Admin, ""), ErrLastAdmin)
}

func TestTwoAdminsCannotRemoveEachOther(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		for round := range 20 {
			f := newRoles(t, a, testRoles, "admin")
			g, err := Open(b)
			ok(t, err)
			bo, cy := f.person("acme", fmt.Sprint("bo", round)), f.person("acme", fmt.Sprint("cy", round))
			// Nobody but these two is an admin.
			f.pol, err = auth.ParsePolicy("test", testRoles+fmt.Sprintf("grant admin to subject %q\n", bo))
			ok(t, err)
			ok(t, f.change(bo, bo, "", auth.Admin))
			ok(t, f.change(bo, cy, "", auth.Admin))
			f.pol, err = auth.ParsePolicy("test", testRoles)
			ok(t, err)
			var errs [2]error
			var both sync.WaitGroup
			for i, side := range []struct {
				s          *Store
				by, person string
			}{{f.Store, bo, cy}, {g, cy, bo}} {
				both.Go(func() {
					errs[i] = side.s.ChangeRole(t.Context(), f.pol, RoleChange{Tenant: "acme", By: side.by, Person: side.person, Was: auth.Admin, At: f.at})
				})
			}
			both.Wait()
			if (errs[0] == nil) == (errs[1] == nil) {
				t.Fatalf("round %d: %v and %v, want one of them refused", round, errs[0], errs[1])
			}
			left := 0
			for _, id := range []string{bo, cy} {
				roles, err := f.RolesOf(t.Context(), f.pol, "acme", id)
				ok(t, err)
				left += len(roles)
			}
			if left != 1 {
				t.Fatalf("round %d: %d admins left", round, left)
			}
			// The next round starts with its own two alone.
			ok(t, a.Write(t.Context(), rolesNamespace, state.Delete("acme", rosterKey), state.Delete("acme", bo), state.Delete("acme", cy)))
		}
	})
}

func TestAdminsLeavingAtOnceLeaveOne(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		f := newRoles(t, open(t), testRoles, "admin")
		var ids []string
		for i := range 6 {
			id := f.person("acme", fmt.Sprint(i))
			ok(t, f.change(f.owner, id, "", auth.Admin))
			ids = append(ids, id)
		}
		var err error
		f.pol, err = auth.ParsePolicy("test", testRoles)
		ok(t, err)
		var all sync.WaitGroup
		errs := make([]error, len(ids))
		for i, id := range ids {
			all.Go(func() {
				errs[i] = f.ChangeRole(t.Context(), f.pol, RoleChange{Tenant: "acme", By: id, Person: id, Was: auth.Admin, At: f.at})
			})
		}
		all.Wait()
		refusals := 0
		for _, err := range errs {
			if err != nil {
				refused(t, "the one left", err, ErrLastAdmin)
				refusals++
			}
		}
		if refusals != 1 {
			t.Fatalf("%d refused, want 1: %v", refusals, errs)
		}
	})
}

func TestGivenAdminsAreBounded(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	bo := f.person("acme", "bo")
	full, err := json.Marshal(roleRoster{Admins: make([]string, MaxGivenAdmins)})
	ok(t, err)
	ok(t, st.Write(t.Context(), rolesNamespace, state.Put("acme", rosterKey, full)))
	refused(t, "one admin too many", f.change(f.owner, bo, "", auth.Admin), ErrLimit)
	ok(t, f.change(f.owner, bo, "", auth.Viewer))
}

func TestAGivenRoleThePolicyDroppedGivesNothing(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	bo := f.person("acme", "bo")
	ok(t, f.change(f.owner, bo, "", auth.Operator))
	var err error
	f.pol, err = auth.ParsePolicy("test", `role admin { allow * on * } grant admin to subject "`+f.owner+`"`)
	ok(t, err)
	f.holds(bo)
	ok(t, f.change(f.owner, bo, auth.Operator, ""))
}

// awayStore fails every read of one namespace.
type awayStore struct {
	state.Store
	namespace string
}

var errAway = errors.New("the store is away")

func (s awayStore) Lookup(ctx context.Context, namespace, tenant, key string) (state.Record, error) {
	if namespace == s.namespace {
		return state.Record{}, errAway
	}
	return s.Store.Lookup(ctx, namespace, tenant, key)
}

func TestRolesThatCannotBeReadAreAnError(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	bo := f.person("acme", "bo")
	f.st = awayStore{st, rolesNamespace}
	if got, err := f.RolesOf(t.Context(), f.pol, "acme", f.owner); !errors.Is(err, errAway) || got != nil {
		t.Fatalf("an admin's roles while the store is away: %v, %v", got, err)
	}
	refused(t, "a change while the store is away", f.change(f.owner, bo, "", auth.Viewer), errAway)
	f.st = st
	ok(t, st.Write(t.Context(), rolesNamespace, state.Put("acme", bo, []byte(`{}`))))
	if _, err := f.RolesOf(t.Context(), f.pol, "acme", bo); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a record that is no role: %v", err)
	}
}

func TestAChangedRoleIsToldToItsWorkspace(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	bo := f.person("acme", "bo")
	told, stop := f.WatchRoles("acme")
	defer stop()
	elsewhere, stopElsewhere := f.WatchRoles("globex")
	defer stopElsewhere()
	ok(t, f.change(f.owner, bo, "", auth.Viewer))
	select {
	case n := <-told:
		if n.Person != bo {
			t.Fatalf("told of %+v", n)
		}
	default:
		t.Fatal("nobody was told")
	}
	select {
	case n := <-elsewhere:
		t.Fatalf("another workspace was told of %+v", n)
	default:
	}
}
