package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
)

// Invites (people.Invite), under the rules of the roles an admin gives and on
// the same servers. Each step is on the record under the invite's ID, and
// none of the records holds its address.

const (
	inviteResource = "invite"
	// inviteActor ends invites whose time is up.
	inviteActor = "humagen:invites"
	// inviteSweepEvery is how often they are looked for. One that ended is
	// refused at once; this is how long its address may outlast it.
	inviteSweepEvery = 10 * time.Minute
)

// MayInvite refuses anyone who does not give roles here.
func (p *Platform) MayInvite(who auth.Principal) error {
	if !p.cfg.RequirePrimaryPerson {
		return fmt.Errorf("%w: this server's policy sets every role", ErrForbidden)
	}
	if !p.MayChangeRoles(who) {
		return people.ErrNotAdmin
	}
	return nil
}

func (p *Platform) auditInvite(who auth.Principal, action, id, route, rule string, after map[string]string, do func() error) error {
	attempt, err := p.BeginAudit(who, audit.Change{Action: action, Resource: inviteResource, ID: id, Scope: "workspace", Route: route, Rule: rule, After: after})
	if err != nil {
		return err
	}
	err = do()
	if ferr := attempt.Finish(err); ferr != nil {
		p.LogAuditCompletionFailure(ferr)
	}
	return err
}

const inviteRule = "role:" + string(auth.Admin)

// Invites lists the open invites of who's workspace.
func (p *Platform) Invites(ctx context.Context, who auth.Principal) ([]people.Invite, error) {
	if err := p.MayInvite(who); err != nil {
		return nil, err
	}
	return p.People.Invites(ctx, who.Tenant, p.now())
}

// Invite invites an address to who's workspace, and returns the invite with
// its link's token, which nothing keeps.
func (p *Platform) Invite(ctx context.Context, who auth.Principal, address string, role auth.Role, route string) (out people.Invite, token string, err error) {
	if err := p.MayInvite(who); err != nil {
		return out, "", err
	}
	// An address whose invite is over may be invited again.
	if err := p.endInvites(ctx); err != nil {
		return out, "", err
	}
	id := people.NewInviteID()
	err = p.auditInvite(who, "invite.create", id, route, inviteRule, map[string]string{"role": string(role)}, func() (err error) {
		out, token, err = p.People.Invite(context.WithoutCancel(ctx), who.Policy(), who.Tenant,
			people.Invite{ID: id, Address: address, Role: role, By: who.Subject}, p.now())
		return err
	})
	return out, token, err
}

// ResendInvite gives an open invite a new link, and ends the one before.
func (p *Platform) ResendInvite(ctx context.Context, who auth.Principal, id, route string) (out people.Invite, token string, err error) {
	if err := p.MayInvite(who); err != nil {
		return out, "", err
	}
	// Another workspace's is none here, and nothing is recorded.
	was, err := p.People.OpenInvite(ctx, who.Tenant, id, p.now())
	if err != nil {
		return out, "", err
	}
	err = p.auditInvite(who, "invite.resend", id, route, inviteRule, map[string]string{"role": string(was.Role)}, func() (err error) {
		out, token, err = p.People.RenewInvite(context.WithoutCancel(ctx), who.Policy(), who.Tenant, who.Subject, id, p.now())
		return err
	})
	return out, token, err
}

// CancelInvite ends an open invite.
func (p *Platform) CancelInvite(ctx context.Context, who auth.Principal, id, route string) error {
	if err := p.MayInvite(who); err != nil {
		return err
	}
	if _, err := p.People.OpenInvite(ctx, who.Tenant, id, p.now()); err != nil {
		return err
	}
	return p.auditInvite(who, "invite.cancel", id, route, inviteRule, nil, func() error {
		return p.People.CancelInvite(context.WithoutCancel(ctx), who.Tenant, id, p.now())
	})
}

// mayBeInvited refuses a caller no invite is for: a machine, or anyone on a
// server that keeps no given roles. They are answered as if there were none.
func (p *Platform) mayBeInvited(who auth.Principal) error {
	if !p.cfg.RequirePrimaryPerson || who.Kind != auth.User || !people.ValidPersonID(who.Subject) {
		return people.ErrInviteOver
	}
	return nil
}

// InviteFor reads the open invite of a link's token for someone it may let
// in.
func (p *Platform) InviteFor(ctx context.Context, who auth.Principal, token string) (people.Invite, error) {
	if err := p.mayBeInvited(who); err != nil {
		return people.Invite{}, err
	}
	i, err := p.People.InviteOf(ctx, who.Tenant, token, p.now())
	if err != nil {
		return people.Invite{}, err
	}
	return i, p.People.MayJoin(ctx, who.Policy(), who.Tenant, who.Subject)
}

// HoldInviteCode records a code for who, and has send deliver it.
func (p *Platform) HoldInviteCode(ctx context.Context, who auth.Principal, i people.Invite, token string, code people.InviteCode, route string, send func() error) error {
	return p.auditInvite(who, "invite.code", i.ID, route, "authenticated", nil, func() error {
		code.Person = who.Subject
		if err := p.People.HoldCode(ctx, who.Tenant, token, code, p.now()); err != nil {
			return err
		}
		return send()
	})
}

// JoinByInvite gives who the role of a token's invite and ends it. address is
// the one they have proven theirs.
func (p *Platform) JoinByInvite(ctx context.Context, who auth.Principal, i people.Invite, token, address, route string) error {
	if err := p.mayBeInvited(who); err != nil {
		return err
	}
	after := map[string]string{"role": string(i.Role), "person": who.Subject, "given_by": i.By}
	err := p.auditInvite(who, "invite.join", i.ID, route, "authenticated", after, func() error {
		_, err := p.People.Join(context.WithoutCancel(ctx), who.Policy(), who.Tenant, token, who.Subject, address, p.now())
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, people.ErrNotAdmin), errors.Is(err, people.ErrBeyondOwn), errors.Is(err, people.ErrInvalid):
		// Whoever invited them may no longer give the role. That is said to
		// the admins on the record, and not to the person.
		p.log.Warn("platform: an invite's admin may no longer give its role", "tenant", who.Tenant, "invite", i.ID, "error", err)
		return people.ErrInviteOver
	case errors.Is(err, people.ErrRoleChanged):
		return people.ErrHoldsRole
	default:
		return err
	}
	// Every role a person is given is under person.role too.
	if err := p.RecordAudit(who, audit.Change{Action: "person.role", Resource: "person", ID: who.Subject, Scope: "workspace", Route: route, Rule: "invite",
		Before: map[string]string{"role": ""}, After: map[string]string{"role": string(i.Role), "invite": i.ID}}); err != nil {
		p.LogAuditCompletionFailure(err)
	}
	return nil
}

// endInvites removes the invites whose time is up, each on the record.
func (p *Platform) endInvites(ctx context.Context) error {
	for {
		more, err := p.People.EndExpired(ctx, p.now(), func(tenant string, i people.Invite) {
			if err := p.Audit.Record(tenant, inviteActor, audit.Change{Action: "invite.expire", Resource: inviteResource, ID: i.ID, Scope: "workspace",
				After: map[string]string{"role": string(i.Role)}}, p.now()); err != nil {
				p.LogAuditCompletionFailure(err)
			}
		})
		if err != nil || !more {
			return err
		}
	}
}

func (p *Platform) sweepInvites(ctx context.Context) error {
	tick := time.NewTicker(inviteSweepEvery)
	defer tick.Stop()
	for {
		if err := p.endInvites(ctx); err != nil && ctx.Err() == nil {
			p.log.Warn("platform: invites that ended could not be removed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
