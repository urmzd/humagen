package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/authz"
	"github.com/urmzd/humagen/pkg/notice"
	"github.com/urmzd/humagen/pkg/state"
)

// A role an admin gives in the console is kept here, one a person, beside
// the roles the policy grants. A person holds both. The policy still says
// what every role allows: a given role the policy does not declare gives
// nothing. Only people with an ID this store issued (ValidPersonID) are given
// roles, so a server that signs people in any other way has only its policy's.

// rolesNamespace keeps, within a tenant:
//
//	<person ID>  the role that person was given
//	\x1froster   the people given the admin role. Every change writes it at
//	             the version it read first, so a workspace's changes happen
//	             one after another whatever process makes them, and each is
//	             decided on what the one before it left.
//
// and the open invites (invites.go).
const (
	rolesNamespace = "people.roles"
	rosterKey      = index + "roster"
	// roleTopic names the notices of changed roles between processes.
	roleTopic = "people.roles"
)

// MaxGivenAdmins is the most people a workspace gives the admin role, which
// bounds the check that one is left.
const MaxGivenAdmins = 500

// Errors of a change to a given role.
var (
	// ErrNotAdmin reports a change by someone who is not an admin now.
	ErrNotAdmin = errors.New("people: only an admin changes roles")
	// ErrBeyondOwn reports a role that allows more than whoever changes it.
	ErrBeyondOwn = errors.New("people: that role allows more than your own")
	// ErrLastAdmin reports a change that would leave a workspace no admin.
	ErrLastAdmin = errors.New("people: the workspace needs an admin")
	// ErrRoleChanged reports a role changed since it was read.
	ErrRoleChanged = errors.New("people: the role changed")
)

// GivenRole is the role an admin gave a person. The zero value is none.
type GivenRole struct {
	Role auth.Role `json:"role"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

type roleRoster struct {
	Admins []string `json:"admins"`
}

// RoleChange gives a person a role in place of the one they were given, or
// with an empty Role takes that one away.
type RoleChange struct {
	Tenant string
	// By is the person ID of who makes the change.
	By     string
	Person string
	Role   auth.Role
	// Was is the role the person was given when By read it.
	Was auth.Role
	At  time.Time
}

// RoleNotice says that a person's given role changed.
type RoleNotice struct {
	Person string `json:"person"`
}

// GivenRole reads the role an admin gave a person.
func (s *Store) GivenRole(ctx context.Context, tenant, person string) (GivenRole, error) {
	if tenant == "" || !ValidPersonID(person) {
		return GivenRole{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	g, _, err := s.givenRole(ctx, tenant, person)
	return g, err
}

// GivenRoles reads the roles given to those of ids who were given one.
func (s *Store) GivenRoles(ctx context.Context, tenant string, ids []string) (map[string]GivenRole, error) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !ValidPersonID(id) })
	out := map[string]GivenRole{}
	if len(ids) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	recs, err := state.LookupMany(ctx, s.st, rolesNamespace, tenant, ids)
	if err != nil {
		return nil, fmt.Errorf("people: read roles: %w", err)
	}
	for _, r := range recs {
		var g GivenRole
		if json.Unmarshal(r.Value, &g) != nil || g.Role == "" {
			return nil, fmt.Errorf("%w: the role of %q cannot be read", ErrInvalid, r.Key)
		}
		out[r.Key] = g
	}
	return out, nil
}

func (s *Store) givenRole(ctx context.Context, tenant, person string) (GivenRole, int64, error) {
	var g GivenRole
	version, err := s.lookupIn(ctx, rolesNamespace, tenant, person, &g)
	if err != nil {
		return GivenRole{}, 0, fmt.Errorf("people: read role: %w", err)
	}
	if version != 0 && g.Role == "" {
		return GivenRole{}, 0, fmt.Errorf("%w: the role of %q cannot be read", ErrInvalid, person)
	}
	return g, version, nil
}

// RolesOf is every role a person holds: those pol grants their ID, then the
// one an admin gave them. A read that fails is an error and never fewer
// roles, so a caller refuses rather than guess. It does not say whether the
// person may still sign in (RequireActive).
func (s *Store) RolesOf(ctx context.Context, pol *auth.Policy, tenant, person string) ([]auth.Role, error) {
	g, err := s.GivenRole(ctx, tenant, person)
	if err != nil {
		return nil, err
	}
	return WithGiven(pol, tenant, person, g), nil
}

// PolicyRoles is the roles pol grants a person's ID.
func PolicyRoles(pol *auth.Policy, tenant, person string) []auth.Role {
	return pol.Roles(authz.Identity{Tenant: tenant, Subject: person})
}

// WithGiven is the roles pol grants a person's ID, and g.
func WithGiven(pol *auth.Policy, tenant, person string, g GivenRole) []auth.Role {
	roles := PolicyRoles(pol, tenant, person)
	if g.Role != "" && pol.HasRole(g.Role) && !slices.Contains(roles, g.Role) {
		roles = append(roles, g.Role)
	}
	return roles
}

// beyond reports whether a holds a permission b does not.
func beyond(a, b []auth.Permission) bool {
	return slices.ContainsFunc(a, func(p auth.Permission) bool { return !slices.Contains(b, p) })
}

// MayGive reports whether someone who holds roles may give, change or take
// away role: it allows nothing theirs do not.
func MayGive(pol *auth.Policy, roles []auth.Role, role auth.Role) bool {
	return !beyond(pol.Permissions([]auth.Role{role}), pol.Permissions(roles))
}

// ChangeRole makes one change to the role a person was given. Every rule is
// checked again here, on what the store holds when the change is written:
// By is an admin who may still sign in, the role allows nothing By may not
// do, and an admin who may still sign in is left.
func (s *Store) ChangeRole(ctx context.Context, pol *auth.Policy, c RoleChange) error {
	return s.changeRole(ctx, pol, c, nil)
}

// changeRole is ChangeRole with what else must hold and be written with the
// change: also is asked again each time the change is decided.
func (s *Store) changeRole(ctx context.Context, pol *auth.Policy, c RoleChange, also func(context.Context) ([]state.Op, error)) error {
	if c.Tenant == "" || !ValidPersonID(c.By) || !ValidPersonID(c.Person) {
		return fmt.Errorf("%w: a role is given to a person who signed in", ErrInvalid)
	}
	if c.Role != "" && !pol.HasRole(c.Role) {
		return fmt.Errorf("%w: this server has no role called %q", ErrInvalid, c.Role)
	}
	err := state.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		// Read first: whatever commits after this read makes the write
		// below conflict, and everything is read and decided again.
		var roster roleRoster
		rosterAt, err := s.lookupIn(ctx, rolesNamespace, c.Tenant, rosterKey, &roster)
		if err != nil {
			return fmt.Errorf("people: read roles: %w", err)
		}
		var ops []state.Op
		if also != nil {
			if ops, err = also(ctx); err != nil {
				return err
			}
		}
		mine, err := s.activeRoles(ctx, pol, c.Tenant, c.By)
		if err != nil {
			return err
		}
		if !slices.Contains(mine, auth.Admin) {
			return ErrNotAdmin
		}
		active, err := s.stillActive(ctx, c.Tenant, c.Person)
		if err != nil {
			return Missing(err)
		}
		if !active && c.Role != "" {
			return ErrDisabled
		}
		had, hadAt, err := s.givenRole(ctx, c.Tenant, c.Person)
		if err != nil {
			return err
		}
		if had.Role != c.Was {
			return ErrRoleChanged
		}
		if had.Role == c.Role {
			return nil
		}
		// The role taken away is held to the same rule as the one given,
		// and so is what the person may do after: a role can deny, so
		// taking one away can allow more.
		before := pol.Permissions(WithGiven(pol, c.Tenant, c.Person, had))
		after := pol.Permissions(WithGiven(pol, c.Tenant, c.Person, GivenRole{Role: c.Role}))
		gained := slices.DeleteFunc(after, func(p auth.Permission) bool { return slices.Contains(before, p) })
		if had.Role != "" && !MayGive(pol, mine, had.Role) || c.Role != "" && !MayGive(pol, mine, c.Role) || beyond(gained, pol.Permissions(mine)) {
			return ErrBeyondOwn
		}
		others := slices.DeleteFunc(slices.Clone(roster.Admins), func(id string) bool { return id == c.Person })
		if active && had.Role == auth.Admin && c.Role != auth.Admin {
			left, err := s.adminLeft(ctx, pol, c.Tenant, others)
			if err != nil {
				return err
			}
			if !left {
				return ErrLastAdmin
			}
		}
		roster.Admins = others
		if c.Role == auth.Admin {
			if len(others) >= MaxGivenAdmins {
				return fmt.Errorf("%w: at most %d people are given the admin role", ErrLimit, MaxGivenAdmins)
			}
			roster.Admins = append(others, c.Person)
		}
		ops = append(ops, put(c.Tenant, rosterKey, roster, rosterAt))
		if c.Role != "" {
			ops = append(ops, put(c.Tenant, c.Person, GivenRole{Role: c.Role, By: c.By, At: c.At}, hadAt))
		} else {
			// Kept so that no invite gives it back (invites.go).
			raw, _ := json.Marshal(GivenRole{Role: had.Role, By: c.By, At: c.At})
			ops = append(ops, state.DeleteAt(c.Tenant, c.Person, hadAt), state.Put(c.Tenant, removedKey+c.Person, raw))
		}
		if err := s.st.Write(ctx, rolesNamespace, ops...); err != nil {
			return writeErr(err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.listRoles(ctx, pol, c)
	s.roles.Tell(c.Tenant, RoleNotice{Person: c.Person})
	return nil
}

// Missing is err as a person the workspace does not have, when it says that
// no record of them was found.
func Missing(err error) error {
	if errors.Is(err, state.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// stillActive reports whether a person may sign in. Someone the workspace
// never signed in is state.ErrNotFound.
func (s *Store) stillActive(ctx context.Context, tenant, person string) (bool, error) {
	err := s.RequireActive(ctx, tenant, person)
	if errors.Is(err, ErrDisabled) {
		return false, nil
	}
	return err == nil, err
}

// activeRoles is RolesOf for someone who may sign in, and none for anyone
// else.
func (s *Store) activeRoles(ctx context.Context, pol *auth.Policy, tenant, person string) ([]auth.Role, error) {
	active, err := s.stillActive(ctx, tenant, person)
	if errors.Is(err, state.ErrNotFound) {
		return nil, nil
	}
	if err != nil || !active {
		return nil, err
	}
	return s.RolesOf(ctx, pol, tenant, person)
}

// adminLeft reports whether an admin who may sign in is among given, or among
// those the policy grants the role to by ID.
func (s *Store) adminLeft(ctx context.Context, pol *auth.Policy, tenant string, given []string) (bool, error) {
	ids := slices.Clone(given)
	for _, g := range pol.Compiled().Grants() {
		if g.Subject.Kind == authz.SubjectID && ValidPersonID(g.Subject.Value) &&
			slices.ContainsFunc(g.Roles, func(n authz.Name) bool { return n.Text == string(auth.Admin) }) {
			ids = append(ids, g.Subject.Value)
		}
	}
	for _, id := range ids {
		active, err := s.stillActive(ctx, tenant, id)
		if err != nil && !errors.Is(err, state.ErrNotFound) {
			return false, err
		}
		if active {
			return true, nil
		}
	}
	return false, nil
}

// listRoles keeps the directory's record of what a person holds with a
// change just made. Someone given a role before they ever held one is listed
// under the name they waited under. A record that cannot be written is only
// logged: the directory decides no access, and the person's next request
// writes it.
func (s *Store) listRoles(ctx context.Context, pol *auth.Policy, c RoleChange) {
	ctx = context.WithoutCancel(ctx)
	roles, err := s.RolesOf(ctx, pol, c.Tenant, c.Person)
	if err == nil && len(roles) == 0 {
		if _, known := s.Get(c.Tenant, c.Person); errors.Is(known, ErrNotFound) {
			return
		}
	}
	if err == nil {
		names := make([]string, len(roles))
		for i, r := range roles {
			names[i] = string(r)
		}
		var waited Waiting
		read, cancel := context.WithTimeout(ctx, state.Timeout)
		_, _ = s.lookupIn(read, waitingNamespace, c.Tenant, c.Person, &waited)
		cancel()
		_, err = s.Seen(c.Tenant, Sighting{Subject: c.Person, Name: waited.Name, Roles: names, Source: Given}, c.At)
	}
	if err != nil && !errors.Is(err, ErrLimit) {
		slog.Warn("people: the directory could not record a changed role", "tenant", c.Tenant, "error", err)
	}
}

// WatchRoles reports whose given role changed in a tenant, in any process
// the store hears from, until cancel is called. A notice can be missed, so a
// watcher that must know also reads on its own clock.
func (s *Store) WatchRoles(tenant string) (<-chan RoleNotice, func()) { return s.roles.Watch(tenant) }

// Relay carries the notices of changed roles between processes until ctx
// ends.
func (s *Store) Relay(ctx context.Context, r notice.Relay, report func(error)) error {
	return s.roles.Relay(ctx, r, report)
}
