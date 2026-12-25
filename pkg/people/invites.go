package people

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/state"
)

// An admin invites someone by email address. Whoever opens the invite's link,
// signs in and proves the address is given its role by the same rules as any
// other (ChangeRole), decided when they join and not when they were invited.
//
// Invites are kept beside the given roles, so the write that gives the role
// is the one that ends the invite: it works once, whatever is tried at the
// same time. Within a tenant, in rolesNamespace:
//
//	\x1finvite:<id>        an open invite
//	\x1finvited:<digest>   the open invite of an address, by its digest
//	\x1fremoved:<person>   that a role was taken away from this person
//
// and in the tenant "", \x1fends:<unix>:<id>, when each open invite ends. An
// invite that ends, however it does, takes all of its records with it, and
// the address with them.
const (
	inviteKey  = index + "invite:"
	invitedKey = index + "invited:"
	removedKey = index + "removed:"
	endsKey    = index + "ends:"
)

const (
	// InviteFor is how long an invite's link works.
	InviteFor = 7 * 24 * time.Hour
	// MaxInvites is the most open invites a workspace has.
	MaxInvites = 200
	// endPage is how many ended invites one sweep reads.
	endPage = 100
)

// Errors of an invite.
var (
	// ErrInvited reports an address that has an open invite.
	ErrInvited = errors.New("people: that address has an open invite")
	// ErrInviteOver reports an invite that is not open: used, cancelled,
	// expired, replaced by a newer link, or never made here. Which of them
	// is not said.
	ErrInviteOver = errors.New("people: that invite is not open")
	// ErrAddressUnproven reports someone who has not shown that the invited
	// address is theirs.
	ErrAddressUnproven = errors.New("people: the invited address is not proven")
	// ErrHoldsRole reports someone who holds a role, which no invite changes.
	ErrHoldsRole = errors.New("people: an invite changes no role")
	// ErrRoleRemoved reports someone whose role was taken away, which no
	// invite gives back.
	ErrRoleRemoved = errors.New("people: an invite gives back no role that was taken away")
)

// Invite is an open invite.
type Invite struct {
	ID      string    `json:"id"`
	Address string    `json:"address"`
	Role    auth.Role `json:"role"`
	// By is the person ID of the admin whose role it is given by: whoever
	// made it, or sent it again since.
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Expires time.Time `json:"expires"`
	// Secret is the digest of the link's secret, which is kept nowhere.
	Secret string `json:"secret"`
	// Code, when set, is the code last sent to the address.
	Code *InviteCode `json:"code,omitempty"`
}

// InviteCode is a code sent to an invite's address for one person.
type InviteCode struct {
	Person  string    `json:"person"`
	Digest  string    `json:"digest"`
	Expires time.Time `json:"expires"`
	// Tries is how many codes were typed for it.
	Tries int `json:"tries,omitempty"`
}

func (i Invite) open(now time.Time) bool { return now.Before(i.Expires) }

// endsAt is where the tenant "" keeps when an invite ends. The time leads, so
// the first to end is the first read.
func (i Invite) endsAt() string { return fmt.Sprintf("%s%012d:%s", endsKey, i.Expires.Unix(), i.ID) }

// inviteEnd names an invite in the tenant "".
type inviteEnd struct {
	Tenant string `json:"tenant"`
	ID     string `json:"id"`
}

func addressKey(address string) string {
	sum := sha256.Sum256([]byte(address))
	return invitedKey + base64.RawURLEncoding.EncodeToString(sum[:])
}

func secretDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// NewInviteID returns the ID of an invite to be made. It is no secret.
func NewInviteID() string { return strings.ToLower(rand.Text()) }

func validInviteID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz234567") == ""
}

// renewed is i open again from at under a new secret, and its link's token:
// the ID to find it by and 256 random bits.
func (i Invite) renewed(at time.Time) (Invite, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	secret := base64.RawURLEncoding.EncodeToString(b)
	i.At, i.Expires, i.Secret, i.Code = at.UTC(), at.UTC().Add(InviteFor), secretDigest(secret), nil
	return i, i.ID + "." + secret
}

// Invite makes an invite and returns it with its link's token, which is kept
// nowhere. i says the ID, address, role and admin.
func (s *Store) Invite(ctx context.Context, pol *auth.Policy, tenant string, i Invite, at time.Time) (Invite, string, error) {
	address, ok := auth.Mailbox(i.Address)
	if tenant == "" || !validInviteID(i.ID) || !ValidPersonID(i.By) || !ok {
		return Invite{}, "", fmt.Errorf("%w: an invite is to an email address", ErrInvalid)
	}
	if i.Role == "" || !pol.HasRole(i.Role) {
		return Invite{}, "", fmt.Errorf("%w: this server has no role called %q", ErrInvalid, i.Role)
	}
	i.Address = address
	i, token := i.renewed(at)
	err := state.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		if err := s.mayInvite(ctx, pol, tenant, i.By, i.Role); err != nil {
			return err
		}
		var taken string
		version, err := s.lookupIn(ctx, rolesNamespace, tenant, addressKey(address), &taken)
		if err != nil {
			return fmt.Errorf("people: read invites: %w", err)
		}
		if version != 0 {
			return ErrInvited
		}
		held, _, err := s.st.List(ctx, rolesNamespace, tenant, state.Query{Prefix: inviteKey, Limit: MaxInvites})
		if err != nil {
			return fmt.Errorf("people: read invites: %w", err)
		}
		if len(held) >= MaxInvites {
			return fmt.Errorf("%w: at most %d invites are open at once", ErrLimit, MaxInvites)
		}
		if err := s.st.Write(ctx, rolesNamespace, put(tenant, inviteKey+i.ID, i, 0), put(tenant, addressKey(address), i.ID, 0),
			put("", i.endsAt(), inviteEnd{tenant, i.ID}, 0)); err != nil {
			return writeErr(err)
		}
		return nil
	})
	if err != nil {
		return Invite{}, "", err
	}
	return i, token, nil
}

// mayInvite refuses anyone but an admin who may give role now.
func (s *Store) mayInvite(ctx context.Context, pol *auth.Policy, tenant, by string, role auth.Role) error {
	mine, err := s.activeRoles(ctx, pol, tenant, by)
	switch {
	case err != nil:
		return err
	case !slices.Contains(mine, auth.Admin):
		return ErrNotAdmin
	case !MayGive(pol, mine, role):
		return ErrBeyondOwn
	}
	return nil
}

// RenewInvite gives an open invite a new link for the whole time again. The
// link before it stops working, and by is now the admin it is given by.
func (s *Store) RenewInvite(ctx context.Context, pol *auth.Policy, tenant, by, id string, at time.Time) (Invite, string, error) {
	var out Invite
	var token string
	err := state.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		i, version, err := s.invite(ctx, tenant, id, at)
		if err != nil {
			return err
		}
		if !pol.HasRole(i.Role) {
			return fmt.Errorf("%w: this server has no role called %q", ErrInvalid, i.Role)
		}
		if err := s.mayInvite(ctx, pol, tenant, by, i.Role); err != nil {
			return err
		}
		ended := i.endsAt()
		i.By = by
		out, token = i.renewed(at)
		ops := []state.Op{put(tenant, inviteKey+id, out, version)}
		if out.endsAt() != ended {
			ops = append(ops, state.Delete("", ended), put("", out.endsAt(), inviteEnd{tenant, id}, 0))
		}
		if err := s.st.Write(ctx, rolesNamespace, ops...); err != nil {
			return writeErr(err)
		}
		return nil
	})
	if err != nil {
		return Invite{}, "", err
	}
	return out, token, nil
}

// CancelInvite ends an open invite.
func (s *Store) CancelInvite(ctx context.Context, tenant, id string, now time.Time) error {
	return state.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		i, version, err := s.invite(ctx, tenant, id, now)
		if err != nil {
			return err
		}
		if err := s.st.Write(ctx, rolesNamespace, ending(tenant, i, version)...); err != nil {
			return writeErr(err)
		}
		return nil
	})
}

// ending is what removes an invite read at version, and its address.
func ending(tenant string, i Invite, version int64) []state.Op {
	return []state.Op{state.DeleteAt(tenant, inviteKey+i.ID, version), state.Delete(tenant, addressKey(i.Address)), state.Delete("", i.endsAt())}
}

// Invites lists a workspace's open invites, the newest first.
func (s *Store) Invites(ctx context.Context, tenant string, now time.Time) ([]Invite, error) {
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	// Invites made at once may both have found room.
	recs, _, err := s.st.List(ctx, rolesNamespace, tenant, state.Query{Prefix: inviteKey, Limit: 2 * MaxInvites})
	if err != nil {
		return nil, fmt.Errorf("people: read invites: %w", err)
	}
	out := make([]Invite, 0, len(recs))
	for _, r := range recs {
		var i Invite
		if err := json.Unmarshal(r.Value, &i); err != nil {
			return nil, fmt.Errorf("people: read invites: %w", err)
		}
		if i.open(now) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b Invite) int { return b.At.Compare(a.At) })
	return out, nil
}

// OpenInvite reads one open invite by its ID.
func (s *Store) OpenInvite(ctx context.Context, tenant, id string, now time.Time) (Invite, error) {
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	i, _, err := s.invite(ctx, tenant, id, now)
	return i, err
}

// InviteOf reads the open invite a link's token names.
func (s *Store) InviteOf(ctx context.Context, tenant, token string, now time.Time) (Invite, error) {
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	i, _, err := s.inviteOf(ctx, tenant, token, now)
	return i, err
}

func (s *Store) invite(ctx context.Context, tenant, id string, now time.Time) (Invite, int64, error) {
	var i Invite
	if tenant == "" || !validInviteID(id) {
		return i, 0, ErrInviteOver
	}
	version, err := s.lookupIn(ctx, rolesNamespace, tenant, inviteKey+id, &i)
	if err != nil {
		return Invite{}, 0, fmt.Errorf("people: read invite: %w", err)
	}
	if version == 0 || i.ID != id || i.Secret == "" || !i.open(now) {
		return Invite{}, 0, ErrInviteOver
	}
	return i, version, nil
}

func (s *Store) inviteOf(ctx context.Context, tenant, token string, now time.Time) (Invite, int64, error) {
	id, secret, _ := strings.Cut(token, ".")
	i, version, err := s.invite(ctx, tenant, id, now)
	if err != nil {
		return Invite{}, 0, err
	}
	if subtle.ConstantTimeCompare([]byte(secretDigest(secret)), []byte(i.Secret)) != 1 {
		return Invite{}, 0, ErrInviteOver
	}
	return i, version, nil
}

// HoldCode records the code just made for the address of a token's invite, in
// place of any before it.
func (s *Store) HoldCode(ctx context.Context, tenant, token string, code InviteCode, now time.Time) error {
	return s.changeInvite(ctx, tenant, token, now, func(i *Invite) bool {
		i.Code = &code
		return true
	})
}

// TryCode counts one code typed by a person for a token's invite, before it is
// compared, and returns the digest to compare it with: "" when no code waits
// for them, or most were typed.
func (s *Store) TryCode(ctx context.Context, tenant, token, person string, most int, now time.Time) (string, error) {
	digest := ""
	err := s.changeInvite(ctx, tenant, token, now, func(i *Invite) bool {
		digest = ""
		if i.Code == nil || i.Code.Person != person || i.Code.Tries >= most || !now.Before(i.Code.Expires) {
			return false
		}
		typed := *i.Code
		typed.Tries++
		i.Code, digest = &typed, typed.Digest
		return true
	})
	if err != nil {
		return "", err
	}
	return digest, nil
}

func (s *Store) changeInvite(ctx context.Context, tenant, token string, now time.Time, change func(*Invite) bool) error {
	return state.Retry(func() error {
		ctx, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		i, version, err := s.inviteOf(ctx, tenant, token, now)
		if err != nil || !change(&i) {
			return err
		}
		if err := s.st.Write(ctx, rolesNamespace, put(tenant, inviteKey+i.ID, i, version)); err != nil {
			return writeErr(err)
		}
		return nil
	})
}

// MayJoin refuses a person an invite does nothing for: one who holds a role,
// had one taken away, or may not sign in.
func (s *Store) MayJoin(ctx context.Context, pol *auth.Policy, tenant, person string) error {
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	active, err := s.stillActive(ctx, tenant, person)
	if err != nil {
		return Missing(err)
	}
	if !active {
		return ErrDisabled
	}
	held, err := s.RolesOf(ctx, pol, tenant, person)
	if err != nil {
		return err
	}
	if len(held) > 0 {
		return ErrHoldsRole
	}
	var removed GivenRole
	version, err := s.lookupIn(ctx, rolesNamespace, tenant, removedKey+person, &removed)
	if err != nil {
		return fmt.Errorf("people: read role: %w", err)
	}
	if version != 0 {
		return ErrRoleRemoved
	}
	// The directory lists whoever held a role: one the policy took back, or
	// one taken away before removals were kept.
	var listed Person
	if _, err := s.lookup(ctx, tenant, person, &listed); err != nil {
		return fmt.Errorf("people: read: %w", err)
	}
	if slices.ContainsFunc(listed.Sources, func(from string) bool { return from == SignIn || from == Given || from == Policy }) {
		return ErrRoleRemoved
	}
	return nil
}

// Join gives person the role of the invite token names, and ends the invite,
// in one write. address is one the caller saw them prove. Every rule of
// ChangeRole holds, for the admin the invite is given by, as they are now.
func (s *Store) Join(ctx context.Context, pol *auth.Policy, tenant, token, person, address string, at time.Time) (Invite, error) {
	i, err := s.InviteOf(ctx, tenant, token, at)
	if err != nil {
		return Invite{}, err
	}
	if address == "" || address != i.Address {
		return Invite{}, ErrAddressUnproven
	}
	return i, s.changeRole(ctx, pol, RoleChange{Tenant: tenant, By: i.By, Person: person, Role: i.Role, At: at}, func(ctx context.Context) ([]state.Op, error) {
		// Read in the attempt that writes: used, cancelled or sent again
		// since, it is not this one any more.
		now, version, err := s.inviteOf(ctx, tenant, token, at)
		if err != nil {
			return nil, err
		}
		if err := s.MayJoin(ctx, pol, tenant, person); err != nil {
			return nil, err
		}
		return ending(tenant, now, version), nil
	})
}

// EndExpired removes invites whose time is up at now, in every workspace, and
// tells ended of each one this call removed. It reads one page, the first to
// end first, and reports whether more may be left.
func (s *Store) EndExpired(ctx context.Context, now time.Time, ended func(tenant string, i Invite)) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, state.Timeout)
	defer cancel()
	recs, _, err := s.st.List(ctx, rolesNamespace, "", state.Query{Prefix: endsKey, Limit: endPage})
	if err != nil {
		return false, fmt.Errorf("people: read invites: %w", err)
	}
	for _, r := range recs {
		at, _, _ := strings.Cut(strings.TrimPrefix(r.Key, endsKey), ":")
		unix, err := strconv.ParseInt(at, 10, 64)
		if err != nil {
			return false, fmt.Errorf("%w: %q is not when an invite ends", ErrInvalid, r.Key)
		}
		// The key leaves out the fraction of a second.
		if now.Before(time.Unix(unix+1, 0)) {
			return false, nil
		}
		var end inviteEnd
		if err := json.Unmarshal(r.Value, &end); err != nil {
			return false, fmt.Errorf("people: read invites: %w", err)
		}
		var i Invite
		version, err := s.lookupIn(ctx, rolesNamespace, end.Tenant, inviteKey+end.ID, &i)
		if err != nil {
			return false, fmt.Errorf("people: read invites: %w", err)
		}
		if version == 0 || i.endsAt() != r.Key {
			if err := s.st.Write(ctx, rolesNamespace, state.DeleteAt("", r.Key, r.Version)); err != nil && !errors.Is(err, state.ErrConflict) {
				return false, writeErr(err)
			}
			continue
		}
		if err := s.st.Write(ctx, rolesNamespace, ending(end.Tenant, i, version)...); errors.Is(err, state.ErrConflict) {
			continue // somebody else ended it
		} else if err != nil {
			return false, writeErr(err)
		}
		ended(end.Tenant, i)
	}
	return len(recs) == endPage, nil
}
