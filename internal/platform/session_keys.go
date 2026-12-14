package platform

import (
	"context"
	"errors"

	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen/pkg/threads"
)

// threadAtKey is the conversation of the session at key k: the one under
// k's ID, or else the one under k's LegacyID, when its session is k. A
// session opened before 2026-12-04 keeps the ID it was given then
// (session.Key.LegacyID), and its conversation keeps that ID too. It is
// read as it is, never copied under k's ID.
func (p *Platform) threadAtKey(tenant string, k session.Key) (threads.Thread, error) {
	k = k.Normalize()
	th, err := p.Threads.Get(tenant, k.ID())
	if !errors.Is(err, threads.ErrNotFound) {
		return th, err
	}
	th, err = p.Threads.Get(tenant, k.LegacyID())
	if err != nil {
		return threads.Thread{}, err
	}
	if th.Session == nil || (session.Key{Tenant: tenant, Parent: th.Session.Parent, Agent: th.Session.Agent, Label: th.Session.Label}).Normalize() != k {
		return threads.Thread{}, threads.ErrNotFound
	}
	return th, nil
}

// sessionAtKey is the session record at key k, found by the same rule as
// threadAtKey: under k's ID, or else under its LegacyID when its key is k.
func (p *Platform) sessionAtKey(ctx context.Context, tenant string, k session.Key) (session.Record, error) {
	k = k.Normalize()
	rec, err := p.Sessions.Get(ctx, tenant, k.ID())
	if !errors.Is(err, session.ErrNotFound) {
		return rec, err
	}
	rec, err = p.Sessions.Get(ctx, tenant, k.LegacyID())
	if err != nil {
		return session.Record{}, err
	}
	if rec.Key != k {
		return session.Record{}, session.ErrNotFound
	}
	return rec, nil
}
