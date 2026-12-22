package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	drun "github.com/urmzd/humagen-sdk/durable/run"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/internal/wire/sessionstate"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

type sessionCallKey struct{}
type admittedSessionCall struct {
	call   runtime.SessionCall
	parent string
}

// startSessionChild keeps call policy, leases and run accounting on pkg/call.
// Returning after admission lets the Humagen SDK park the caller without a worker.
func (p *Platform) startSessionChild(ctx context.Context, parent runtime.Input, req runtime.SessionCall) (string, error) {
	runID := parent.Run
	if runID == "" {
		runID = runtime.RunID(parent.Trigger.Tenant, parent.Trigger.ID)
	}
	pr, err := p.runRecordOf(parent.Trigger.Tenant, runID)
	if err != nil {
		return "", err
	}
	th, err := p.Threads.Get(pr.Tenant, pr.Thread)
	if err != nil {
		return "", err
	}
	if parent.Session == nil || th.Session == nil || parent.Session.ID != th.ID {
		return "", fmt.Errorf("%w: caller has no session", call.ErrInvalid)
	}
	// A side thread is its starter's alone and opens no sessions of its
	// own, as StartSession refuses one; its agent hands work on otherwise.
	if threads.Side(th) {
		return "", fmt.Errorf("%w: a side thread opens no sessions of its own", call.ErrInvalid)
	}
	if err := p.ensureSessionChild(pr.Tenant, th, req); err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, sessionCallKey{}, admittedSessionCall{call: req, parent: runID})
	accepted, err := p.call(ctx, pr.Tenant, runID, call.Request{Key: req.ID, Agent: req.Agent, Text: req.Text, Mode: call.Subagent}, true, nil)
	if err != nil {
		return "", err
	}
	return accepted.ID, nil
}

// ensureSessionChild gives the runtime's child session its normal conversation
// record. It keeps the container's visibility and project.
func (p *Platform) ensureSessionChild(tenant string, th threads.Thread, req runtime.SessionCall) error {
	child := threads.Thread{ID: req.Session.ID, Project: th.Project, Channel: th.Channel, Visibility: th.Visibility, CreatedBy: th.CreatedBy, Participants: slices.Clone(th.Participants), Default: req.Agent, Agents: []string{req.Agent}, Title: firstWords(req.Text, threads.MaxTitle), Session: &threads.SessionIdentity{Agent: req.Agent, Parent: th.ID, Label: req.Session.Key.Label, SourceAlert: th.Session.SourceAlert}}
	if _, err := p.Threads.Create(tenant, child, p.now()); err != nil && !errors.Is(err, threads.ErrExists) {
		return err
	}
	return nil
}

type specialistCallKey struct{}

const specialistLabel = "specialist"
const specialistClaimPrefix = specialistLabel + ":"

// maxSpecialistLanes bounds how many sessions of one specialist a
// coordinator's session holds, and so how many of its turns work at once
// there.
const maxSpecialistLanes = 8

func isSpecialistReservation(id string) bool { return strings.HasPrefix(id, specialistClaimPrefix) }

// specialistLane is the label of a specialist's nth session under a
// coordinator's, from 0: "specialist", then "specialist-2" and on.
func specialistLane(n int) string {
	if n == 0 {
		return specialistLabel
	}
	return fmt.Sprintf("%s-%d", specialistLabel, n+1)
}

// isSpecialistLane reports whether label is one specialistLane gives.
func isSpecialistLane(label string) bool {
	for n := range maxSpecialistLanes {
		if label == specialistLane(n) {
			return true
		}
	}
	return false
}

// specialistLanes is the labels to try for a call to agent under root for
// person, in order: the sessions whose latest work was theirs, which hold
// what the specialist found for them, then the others from the first. A
// session is opened only once every one before it is at work, so a
// specialist called by one person at a time keeps one continuing session.
func (p *Platform) specialistLanes(ctx context.Context, store *sessionstate.Store, tenant, root, agent, person string) ([]string, error) {
	var theirs, others []string
	for n := range maxSpecialistLanes {
		label := specialistLane(n)
		rec, found, err := store.Holder(ctx, tenant, session.Key{Tenant: tenant, Parent: root, Agent: agent, Label: label}.Normalize())
		if err != nil {
			return nil, err
		}
		if found && person != "" && p.laneAsker(tenant, rec.ID) == person {
			theirs = append(theirs, label)
			continue
		}
		others = append(others, label)
	}
	return append(theirs, others...), nil
}

// laneAsker is the person a specialist session's latest turn was for: whoever
// asked the root run it was called under, since a called run acts for nobody.
// "" when that is nobody, or the session has no turn on record.
func (p *Platform) laneAsker(tenant, lane string) string {
	turn, err := p.Runs.LatestConversationTurn(tenant, lane)
	if err != nil {
		return ""
	}
	if root, err := p.Runs.Get(tenant, turn.Root); err == nil {
		turn = root
	}
	return runs.AskedBy(turn)
}

// specialistSession puts a coordinator's call in a session of the specialist
// under the coordinator's own, after the normal call checks have passed. One
// turn works in a session at a time, so a call made while the specialist is at
// work, for someone else or for another part of the same ask, goes to another
// of its sessions (specialistLanes) rather than being refused.
func (p *Platform) specialistSession(ctx context.Context, parent runs.Run, req call.Request, childRun string) (context.Context, func(bool), error) {
	if parent.Thread == "" || wire.Meta(parent.Tag())[wire.MetaSession] != parent.Thread {
		return ctx, nil, nil
	}
	th, err := p.Threads.Get(parent.Tenant, parent.Thread)
	if err != nil {
		return ctx, nil, err
	}
	if !p.entryRoot(ctx, parent.Tenant, th, parent.Agent) {
		return ctx, nil, nil
	}
	store, ok := p.Sessions.(*sessionstate.Store)
	if !ok {
		return ctx, nil, fmt.Errorf("%w: the session store cannot reserve a specialist", call.ErrInvalid)
	}
	reservation := specialistClaimPrefix + parent.ID + ":" + childRun
	claimed, err := p.releaseEndedSpecialists(ctx, store, parent.Tenant, th.ID, reservation)
	if err != nil {
		return ctx, nil, err
	}
	var rec session.Record
	if claimed != "" {
		// This call reserved its session before and is made again: it keeps it.
		if rec, err = store.Get(ctx, parent.Tenant, claimed); err != nil {
			return ctx, nil, err
		}
	} else {
		lanes, err := p.specialistLanes(ctx, store, parent.Tenant, th.ID, req.Agent, runs.AskedBy(parent))
		if err != nil {
			return ctx, nil, err
		}
		for _, label := range lanes {
			if rec, err = store.Open(ctx, parent.Tenant, session.Open{Parent: th.ID, Agent: req.Agent, Label: label}); err != nil {
				return ctx, nil, err
			}
			// Another call may take the session first: the next is tried.
			if err = store.ReserveSpecialist(ctx, parent.Tenant, th.ID, reservation, rec.ID, childRun); !errors.Is(err, sessionstate.ErrBusy) {
				break
			}
		}
		switch {
		case errors.Is(err, sessionstate.ErrBusy):
			return ctx, nil, fmt.Errorf("%w: @%s is already at work on %d things in this session; wait for one to finish", err, req.Agent, maxSpecialistLanes)
		case err != nil:
			return ctx, nil, fmt.Errorf("%w: @%s could not start: the session is at its limit of work", err, req.Agent)
		}
	}
	finish := func(admitted bool) {
		cleanup := context.WithoutCancel(ctx)
		if !admitted {
			// Invoke can report an error after the runtime has accepted a run.
			if _, err := p.ledger.GetRun(cleanup, childRun); errors.Is(err, drun.ErrNotFound) {
				if err := store.Release(cleanup, parent.Tenant, th.ID, reservation); err != nil {
					p.log.Warn("platform: could not release a refused specialist call", "session", th.ID, "error", err)
				}
			}
		}
	}
	call := runtime.SessionCall{Agent: req.Agent, Text: req.Text, Session: rec}
	if err := p.ensureSessionChild(parent.Tenant, th, call); err != nil {
		finish(false)
		return ctx, nil, err
	}
	return context.WithValue(ctx, sessionCallKey{}, admittedSessionCall{call: call, parent: parent.ID}), finish, nil
}

// releaseEndedSpecialists gives back the sessions under root whose turn has
// ended, and returns the one reservation already holds, if any.
func (p *Platform) releaseEndedSpecialists(ctx context.Context, store *sessionstate.Store, tenant, root, reservation string) (string, error) {
	claims, err := store.Reservations(ctx, tenant, root)
	if err != nil {
		return "", err
	}
	claimed := ""
	for _, held := range claims {
		if held.Call == reservation {
			claimed = held.Child
			continue
		}
		if !isSpecialistReservation(held.Call) {
			continue
		}
		record, check := p.ledger.GetRun(ctx, held.Run)
		if errors.Is(check, drun.ErrNotFound) {
			source, _, valid := strings.Cut(strings.TrimPrefix(held.Call, specialistClaimPrefix), ":")
			if valid {
				record, check = p.ledger.GetRun(ctx, source)
			}
		}
		if check != nil && !errors.Is(check, drun.ErrNotFound) {
			return "", check
		}
		// A run the ledger dropped for its age ended long ago.
		dropped := false
		if errors.Is(check, drun.ErrNotFound) {
			if r, err := p.Runs.Get(tenant, held.Run); err == nil && p.ledgerDropped(r) {
				dropped = true
			}
		}
		if dropped || check == nil && record.Status.Terminal() {
			if err := store.Release(ctx, tenant, root, held.Call); err != nil {
				return "", err
			}
		}
	}
	return claimed, nil
}
