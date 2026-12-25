package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/authz"
	"github.com/urmzd/humagen/pkg/people"
)

// Roles an admin gives in the console (people.ChangeRole), beside those the
// policy grants. A server keeps them only where a person is known by an ID it
// issued (RequirePrimaryPerson): elsewhere, as under Tailscale sign-in, the
// policy alone says who holds what.

// accessRecheck is how often an open connection reads again what its person
// holds. A change made in the console ends it at once (people.WatchRoles);
// this bounds a notice that was missed and a sign-in that was disabled.
const accessRecheck = 15 * time.Second

// policy is what the platform's own work for a person is decided by.
func (p *Platform) policy() *auth.Policy {
	if p.cfg.Policy == nil {
		return auth.DefaultPolicy()
	}
	return p.cfg.Policy
}

// heldRoles is every role a person known only by their subject holds: what pol
// grants the subject, and what an admin gave them. A store that cannot be
// read gives none, the policy's too, so work that is away from its person
// stops rather than run on a guess.
func (p *Platform) heldRoles(pol *auth.Policy, tenant, subject string) []auth.Role {
	if !p.cfg.RequirePrimaryPerson || !people.ValidPersonID(subject) {
		return pol.Roles(authz.Identity{Subject: subject, Tenant: tenant})
	}
	if p.People == nil {
		return nil
	}
	roles, err := p.People.RolesOf(context.Background(), pol, tenant, subject)
	if err != nil {
		p.log.Error("platform: a person's roles could not be read, so they hold none", "tenant", tenant, "subject", subject, "error", err)
		return nil
	}
	return roles
}

// MayChangeRoles reports whether who may give, change and take away roles: a
// person holding the admin role, on a server that keeps given roles.
func (p *Platform) MayChangeRoles(who auth.Principal) bool {
	return p.cfg.RequirePrimaryPerson && who.Kind == auth.User && people.ValidPersonID(who.Subject) &&
		who.Can(auth.PeopleWrite) && slices.Contains(who.Roles, auth.Admin)
}

// RolesToGive is each role the policy declares that who may give, in its
// order: none that allows more than theirs.
func (p *Platform) RolesToGive(who auth.Principal) []string {
	out := []string{}
	if !p.MayChangeRoles(who) {
		return out
	}
	for _, role := range who.Policy().Compiled().RoleNames() {
		if people.MayGive(who.Policy(), who.Roles, auth.Role(role)) {
			out = append(out, role)
		}
	}
	return out
}

// HeldRoles sets the roles of a page of the directory to what each person
// holds now, rather than when last seen, and returns those an admin gave. On
// a server that keeps no given roles it changes nothing.
func (p *Platform) HeldRoles(ctx context.Context, who auth.Principal, page []people.Person) (map[string]people.GivenRole, error) {
	if !p.cfg.RequirePrimaryPerson {
		return nil, nil
	}
	ids := make([]string, len(page))
	for i, person := range page {
		ids[i] = person.Subject
	}
	given, err := p.People.GivenRoles(ctx, who.Tenant, ids)
	if err != nil {
		return nil, err
	}
	for i, person := range page {
		if !people.ValidPersonID(person.Subject) {
			continue
		}
		page[i].Roles = []string{}
		for _, role := range people.WithGiven(who.Policy(), who.Tenant, person.Subject, given[person.Subject]) {
			page[i].Roles = append(page[i].Roles, string(role))
		}
	}
	return given, nil
}

// ChangeRole gives a person of who's workspace a role in place of the one
// they were given, or with none takes that one away, on the record. What the
// policy grants is not changed here.
func (p *Platform) ChangeRole(ctx context.Context, who auth.Principal, person string, role auth.Role, route string) error {
	if !p.cfg.RequirePrimaryPerson {
		return fmt.Errorf("%w: this server's policy sets every role", ErrForbidden)
	}
	if !p.MayChangeRoles(who) {
		return people.ErrNotAdmin
	}
	if !people.ValidPersonID(person) {
		return people.ErrNotFound
	}
	// Another workspace's person is nobody here, and nothing is recorded.
	if err := p.People.RequireActive(ctx, who.Tenant, person); errors.Is(err, people.ErrDisabled) && role != "" {
		return people.ErrDisabled
	} else if err != nil && !errors.Is(err, people.ErrDisabled) {
		return people.Missing(err)
	}
	had, err := p.People.GivenRole(ctx, who.Tenant, person)
	if err != nil {
		return err
	}
	if had.Role == role {
		return nil
	}
	// No Subject: that would show the record to the person alone, and it is
	// for the workspace's admins.
	attempt, err := p.BeginAudit(who, audit.Change{
		Action: "person.role", Resource: "person", ID: person, Scope: "workspace", Route: route, Rule: "role:" + string(auth.Admin),
		Before: map[string]string{"role": string(had.Role)}, After: map[string]string{"role": string(role)},
	})
	if err != nil {
		return err
	}
	// Once recorded as begun, the change is not left half done by a browser
	// that went away.
	err = p.People.ChangeRole(context.WithoutCancel(ctx), who.Policy(), people.RoleChange{
		Tenant: who.Tenant, By: who.Subject, Person: person, Role: role, Was: had.Role, At: p.now(),
	})
	if ferr := attempt.Finish(err); ferr != nil {
		p.LogAuditCompletionFailure(ferr)
	}
	return err
}

// FollowAccess calls end once what a person may do is no longer what who
// says: a role given or taken away, a sign-in disabled, or a store that
// cannot say. An open connection was decided when it opened, so it is ended
// and its reader connects again as who they are now. It returns when ctx ends
// or after calling end.
func (p *Platform) FollowAccess(ctx context.Context, who auth.Principal, end func()) {
	p.followAccess(ctx, who, accessRecheck, end)
}

func (p *Platform) followAccess(ctx context.Context, who auth.Principal, every time.Duration, end func()) {
	if !p.cfg.RequirePrimaryPerson || who.Kind != auth.User {
		return
	}
	changed, stop := p.People.WatchRoles(who.Tenant)
	defer stop()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		// The first read is after the watch began, so a change since who
		// was authenticated is not missed.
		if !p.sameAccess(ctx, who) {
			if ctx.Err() == nil {
				end()
			}
			return
		}
		for again := false; !again; {
			select {
			case <-ctx.Done():
				return
			case n := <-changed:
				again = n.Person == who.Subject
			case <-tick.C:
				again = true
			}
		}
	}
}

// sameAccess reports whether a person may still sign in and holds the roles
// who does.
func (p *Platform) sameAccess(ctx context.Context, who auth.Principal) bool {
	if p.People.RequireActive(ctx, who.Tenant, who.Subject) != nil {
		return false
	}
	roles, err := p.People.RolesOf(ctx, who.Policy(), who.Tenant, who.Subject)
	return err == nil && slices.Equal(roles, who.Roles)
}
