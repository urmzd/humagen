package people

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func (f *roleFixture) invite(by, address string, role auth.Role) (Invite, string, error) {
	return f.Invite(f.t.Context(), f.pol, "acme", Invite{ID: NewInviteID(), Address: address, Role: role, By: by}, f.at)
}

func (f *roleFixture) invited(address string, role auth.Role) (Invite, string) {
	f.t.Helper()
	i, token, err := f.invite(f.owner, address, role)
	ok(f.t, err)
	return i, token
}

func (f *roleFixture) join(token, person, address string) error {
	_, err := f.Join(f.t.Context(), f.pol, "acme", token, person, address, f.at)
	return err
}

// kept is every record of invites in the store, as text.
func kept(t *testing.T, st state.Store) string {
	t.Helper()
	var b strings.Builder
	recs, err := st.Load(t.Context(), rolesNamespace)
	ok(t, err)
	for _, r := range recs {
		fmt.Fprintf(&b, "%s %q %s\n", r.Tenant, r.Key, r.Value)
	}
	return b.String()
}

func forgotten(t *testing.T, st state.Store, what string) {
	t.Helper()
	if left := kept(t, st); strings.Contains(left, "invite") || strings.Contains(left, "ends:") || strings.Contains(left, "@") {
		t.Fatalf("%s leaves %s", what, left)
	}
}

func TestAnInviteLetsOnePersonInOnce(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		f := newRoles(t, st, testRoles, "admin")
		bo, cy := f.person("acme", "bo"), f.person("acme", "cy")
		i, token := f.invited(" Bo@Acme.com ", auth.Operator)
		if i.Address != "bo@acme.com" || !i.Expires.Equal(f.at.UTC().Add(InviteFor)) {
			t.Fatalf("invite = %+v", i)
		}
		_, secret, _ := strings.Cut(token, ".")
		if left := kept(t, st); strings.Contains(left, secret) || len(secret) != 43 {
			t.Fatalf("the store keeps the link's secret: %s", left)
		}
		if got, err := f.InviteOf(t.Context(), "acme", token, f.at); err != nil || got.ID != i.ID {
			t.Fatalf("read = %+v, %v", got, err)
		}
		f.holds(bo)
		refused(t, "an address not proven", f.join(token, bo, ""), ErrAddressUnproven)
		refused(t, "another address", f.join(token, bo, "cy@acme.com"), ErrAddressUnproven)
		ok(t, f.join(token, bo, i.Address))
		f.holds(bo, auth.Operator)
		if g, err := f.GivenRole(t.Context(), "acme", bo); err != nil || g.By != f.owner {
			t.Fatalf("given = %+v, %v", g, err)
		}
		refused(t, "a second use", f.join(token, cy, i.Address), ErrInviteOver)
		forgotten(t, st, "joining")
	})
}

func TestALinkThatIsNotOneOpensNothing(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	bo := f.person("acme", "bo")
	i, token := f.invited("bo@acme.com", auth.Viewer)
	id, secret, _ := strings.Cut(token, ".")
	for name, bad := range map[string]string{
		"nothing": "", "the ID alone": id, "no secret": id + ".", "another secret": id + "." + strings.Repeat("A", 43), "the kept digest": id + "." + i.Secret,
		"the secret alone": "." + secret, "another ID": NewInviteID() + "." + secret, "an address": addressKey("bo@acme.com") + "." + secret, "the roster": rosterKey + ".x",
	} {
		refused(t, name, f.join(bad, bo, "bo@acme.com"), ErrInviteOver)
	}
	// The same person ID and link in another workspace are nobody and nothing.
	_, err := f.Join(t.Context(), f.pol, "globex", token, f.person("globex", "bo"), "bo@acme.com", f.at)
	refused(t, "another workspace", err, ErrInviteOver)
	refused(t, "another workspace's cancel", f.CancelInvite(t.Context(), "globex", i.ID, f.at), ErrInviteOver)
	if list, err := f.Invites(t.Context(), "globex", f.at); err != nil || len(list) != 0 {
		t.Fatalf("another workspace reads %v, %v", list, err)
	}
	refused(t, "another workspace's person", f.join(token, f.person("globex", "cy"), "bo@acme.com"), ErrNotFound)
}

func TestAnAddressHasOneOpenInvite(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	i, token := f.invited("bo@acme.com", auth.Viewer)
	_, _, err := f.invite(f.owner, "BO@acme.com", auth.Operator)
	refused(t, "a second invite", err, ErrInvited)
	f.at = f.at.Add(time.Hour)
	again, renewed, err := f.RenewInvite(t.Context(), f.pol, "acme", f.owner, i.ID, f.at)
	ok(t, err)
	if again.ID != i.ID || !again.Expires.After(i.Expires) || renewed == token {
		t.Fatalf("renewed = %+v", again)
	}
	bo := f.person("acme", "bo")
	refused(t, "the link before", f.join(token, bo, i.Address), ErrInviteOver)
	ok(t, f.CancelInvite(t.Context(), "acme", i.ID, f.at))
	refused(t, "a cancelled link", f.join(renewed, bo, i.Address), ErrInviteOver)
	refused(t, "a second cancel", f.CancelInvite(t.Context(), "acme", i.ID, f.at), ErrInviteOver)
	forgotten(t, st, "cancelling")
	f.invited("bo@acme.com", auth.Operator)
}

func TestInvitesMadeAtOnceForOneAddressAreOne(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		f := newRoles(t, a, testRoles, "admin")
		g, err := Open(b)
		ok(t, err)
		var all sync.WaitGroup
		errs := make([]error, 8)
		for n := range errs {
			all.Go(func() {
				_, _, errs[n] = []*Store{f.Store, g}[n%2].Invite(t.Context(), f.pol, "acme", Invite{ID: NewInviteID(), Address: "bo@acme.com", Role: auth.Viewer, By: f.owner}, f.at)
			})
		}
		all.Wait()
		made := 0
		for _, err := range errs {
			if err == nil {
				made++
			} else {
				refused(t, "another at once", err, ErrInvited)
			}
		}
		if made != 1 {
			t.Fatalf("%d invites were made: %v", made, errs)
		}
	})
}

func TestAnInviteUsedAtOnceIsUsedOnce(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		f := newRoles(t, a, testRoles, "admin")
		g, err := Open(b)
		ok(t, err)
		_, token := f.invited("bo@acme.com", auth.Operator)
		var all sync.WaitGroup
		people := make([]string, 8)
		errs := make([]error, len(people))
		for n := range people {
			people[n] = f.person("acme", fmt.Sprint(n))
		}
		for n, person := range people {
			all.Go(func() {
				_, errs[n] = []*Store{f.Store, g}[n%2].Join(t.Context(), f.pol, "acme", token, person, "bo@acme.com", f.at)
			})
		}
		all.Wait()
		joined := 0
		for n, err := range errs {
			if err == nil {
				joined++
				f.holds(people[n], auth.Operator)
			} else {
				refused(t, "another at once", err, ErrInviteOver)
				f.holds(people[n])
			}
		}
		if joined != 1 {
			t.Fatalf("%d people joined: %v", joined, errs)
		}
		forgotten(t, a, "joining at once")
	})
}

func TestAnInviteEndsByItself(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		f := newRoles(t, st, testRoles, "admin")
		bo := f.person("acme", "bo")
		first, token := f.invited("bo@acme.com", auth.Viewer)
		f.at = f.at.Add(24 * time.Hour)
		later, _ := f.invited("cy@acme.com", auth.Viewer)
		var ended []string
		end := func(now time.Time) {
			t.Helper()
			more, err := f.EndExpired(t.Context(), now, func(tenant string, i Invite) { ended = append(ended, tenant+" "+i.ID) })
			if err != nil || more {
				t.Fatalf("end = %v, %v", more, err)
			}
		}
		end(first.Expires.Add(-time.Second))
		if len(ended) != 0 {
			t.Fatalf("ended early: %v", ended)
		}
		f.at = first.Expires
		// Over at once, before anything removes it.
		refused(t, "an expired link", f.join(token, bo, first.Address), ErrInviteOver)
		if _, _, err := f.RenewInvite(t.Context(), f.pol, "acme", f.owner, first.ID, f.at); !errors.Is(err, ErrInviteOver) {
			t.Fatalf("renewed an expired invite: %v", err)
		}
		if list, err := f.Invites(t.Context(), "acme", f.at); err != nil || len(list) != 1 || list[0].ID != later.ID {
			t.Fatalf("open = %v, %v", list, err)
		}
		end(first.Expires.Add(2 * time.Second))
		if len(ended) != 1 || ended[0] != "acme "+first.ID {
			t.Fatalf("ended %v", ended)
		}
		if left := kept(t, st); strings.Contains(left, "bo@acme.com") || !strings.Contains(left, "cy@acme.com") {
			t.Fatalf("kept %s", left)
		}
		end(later.Expires.Add(2 * time.Second))
		forgotten(t, st, "expiring")
	})
}

func TestAnInviteChangesNoRoleAndGivesNoneBack(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	_, token := f.invited("bo@acme.com", auth.Admin)
	bo := f.person("acme", "bo")
	ok(t, f.change(f.owner, bo, "", auth.Viewer))
	refused(t, "someone with a role", f.join(token, bo, "bo@acme.com"), ErrHoldsRole)
	refused(t, "someone the policy names", f.join(token, f.owner, "bo@acme.com"), ErrHoldsRole)
	f.holds(bo, auth.Viewer)
	ok(t, f.change(f.owner, bo, auth.Viewer, ""))
	refused(t, "a role taken away", f.join(token, bo, "bo@acme.com"), ErrRoleRemoved)
	// The directory is not what remembers it.
	ok(t, st.Write(t.Context(), namespace, state.Delete("acme", bo)))
	refused(t, "a role taken away, and not listed", f.join(token, bo, "bo@acme.com"), ErrRoleRemoved)
	f.holds(bo)

	// A role the policy took back is one taken away.
	cy := f.person("acme", "cy")
	_, err := f.Seen("acme", Sighting{Subject: cy, Roles: []string{"viewer"}, Source: SignIn}, f.at)
	ok(t, err)
	refused(t, "a role the policy took back", f.join(token, cy, "bo@acme.com"), ErrRoleRemoved)

	// Someone a client maps, or who waited, never held one.
	dee, eli := f.person("acme", "dee"), f.person("acme", "eli")
	_, err = f.Ensure("acme", dee, Slack, f.at)
	ok(t, err)
	ok(t, f.MayJoin(t.Context(), f.pol, "acme", dee))
	ok(t, DisableSignIn(t.Context(), st, "acme", eli))
	refused(t, "someone disabled", f.join(token, eli, "bo@acme.com"), ErrDisabled)
	ok(t, f.join(token, dee, "bo@acme.com"))
}

func TestAnInviteGivesWhatItsAdminMayGiveNow(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	ann, bo, cy := f.person("acme", "ann"), f.person("acme", "bo"), f.person("acme", "cy")
	_, _, err := f.invite(bo, "x@acme.com", auth.Viewer)
	refused(t, "someone with no role", err, ErrNotAdmin)
	ok(t, f.change(f.owner, ann, "", auth.Admin))
	i, token, err := f.invite(ann, "bo@acme.com", auth.Operator)
	ok(t, err)
	ok(t, f.change(f.owner, ann, auth.Admin, auth.Viewer))
	refused(t, "an admin no more", f.join(token, bo, i.Address), ErrNotAdmin)
	f.holds(bo)
	_, _, err = f.RenewInvite(t.Context(), f.pol, "acme", ann, i.ID, f.at)
	refused(t, "sent again by an admin no more", err, ErrNotAdmin)
	// Another admin takes it over by sending it again.
	_, token, err = f.RenewInvite(t.Context(), f.pol, "acme", f.owner, i.ID, f.at)
	ok(t, err)
	ok(t, f.join(token, bo, i.Address))

	ok(t, f.change(f.owner, ann, auth.Viewer, auth.Admin))
	_, token, err = f.invite(ann, "cy@acme.com", auth.Viewer)
	ok(t, err)
	ok(t, DisableSignIn(t.Context(), st, "acme", ann))
	refused(t, "a disabled admin", f.join(token, cy, "cy@acme.com"), ErrNotAdmin)
}

func TestAnInviteIsHeldToThePolicyOfTheDay(t *testing.T) {
	const narrow = "role admin { allow read on * allow write on people }\n"
	f := newRoles(t, state.NewMemory(), narrow+"role helper { allow read on runs }\n", "admin")
	bo := f.person("acme", "bo")
	_, _, err := f.invite(f.owner, "bo@acme.com", "root")
	refused(t, "a role the policy does not declare", err, ErrInvalid)
	i, token := f.invited("bo@acme.com", "helper")
	parse := func(roles string) {
		t.Helper()
		var err error
		f.pol, err = auth.ParsePolicy("test", roles+fmt.Sprintf("grant admin to subject %q\n", f.owner))
		ok(t, err)
	}
	parse(narrow + "role helper { allow * on * }\n")
	refused(t, "a role that allows more by now", f.join(token, bo, i.Address), ErrBeyondOwn)
	_, _, err = f.invite(f.owner, "cy@acme.com", "helper")
	refused(t, "a role beyond their own", err, ErrBeyondOwn)
	_, _, err = f.RenewInvite(t.Context(), f.pol, "acme", f.owner, i.ID, f.at)
	refused(t, "sent again beyond their own", err, ErrBeyondOwn)
	parse(narrow)
	refused(t, "a role the policy dropped", f.join(token, bo, i.Address), ErrInvalid)
	_, _, err = f.RenewInvite(t.Context(), f.pol, "acme", f.owner, i.ID, f.at)
	refused(t, "sent again for a role the policy dropped", err, ErrInvalid)
	f.holds(bo)
}

func TestACodeIsTriedAFewTimesByOnePerson(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		f := newRoles(t, open(t), testRoles, "admin")
		bo, cy := f.person("acme", "bo"), f.person("acme", "cy")
		_, token := f.invited("bo@acme.com", auth.Viewer)
		try := func(person string, now time.Time) string {
			t.Helper()
			digest, err := f.TryCode(t.Context(), "acme", token, person, 3, now)
			ok(t, err)
			return digest
		}
		if got := try(bo, f.at); got != "" {
			t.Fatalf("a code before one was sent: %q", got)
		}
		hold := func(digest string) {
			t.Helper()
			ok(t, f.HoldCode(t.Context(), "acme", token, InviteCode{Person: bo, Digest: digest, Expires: f.at.Add(time.Minute)}, f.at))
		}
		hold("one")
		if try(cy, f.at) != "" || try(bo, f.at.Add(time.Minute)) != "" {
			t.Fatal("somebody else's code, or one too old, is compared")
		}
		var all sync.WaitGroup
		got := make([]string, 6)
		for n := range got {
			all.Go(func() { got[n], _ = f.TryCode(t.Context(), "acme", token, bo, 3, f.at) })
		}
		all.Wait()
		if n := strings.Count(strings.Join(got, " "), "one"); n != 3 {
			t.Fatalf("%d of 6 tries at once were compared, want 3", n)
		}
		hold("two")
		if try(bo, f.at) != "two" {
			t.Fatal("a new code is not compared")
		}
		_, err := f.TryCode(t.Context(), "acme", token+"x", bo, 3, f.at)
		refused(t, "a code for no invite", err, ErrInviteOver)
	})
}

func TestOpenInvitesAreBounded(t *testing.T) {
	f := newRoles(t, state.NewMemory(), testRoles, "admin")
	for n := range MaxInvites {
		f.invited(fmt.Sprintf("p%d@acme.com", n), auth.Viewer)
	}
	_, _, err := f.invite(f.owner, "one-more@acme.com", auth.Viewer)
	refused(t, "one invite too many", err, ErrLimit)
	_, _, err = f.invite(f.owner, "not an address", auth.Viewer)
	refused(t, "no address", err, ErrInvalid)
}

func TestAnInviteWhileTheStoreIsAwayLetsNobodyIn(t *testing.T) {
	st := state.NewMemory()
	f := newRoles(t, st, testRoles, "admin")
	bo := f.person("acme", "bo")
	_, token := f.invited("bo@acme.com", auth.Viewer)
	f.st = awayStore{st, rolesNamespace}
	refused(t, "roles away", f.join(token, bo, "bo@acme.com"), errAway)
	f.st = awayStore{st, namespace}
	refused(t, "the directory away", f.join(token, bo, "bo@acme.com"), errAway)
	broken := statetest.NewFaulty(st)
	broken.Fail(errAway)
	f.st = broken
	refused(t, "a write that fails", f.join(token, bo, "bo@acme.com"), errAway)
	f.st = st
	f.holds(bo)
	ok(t, f.join(token, bo, "bo@acme.com"))
}
