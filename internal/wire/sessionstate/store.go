// Package sessionstate persists SDK session identities in Humagen's shared state backend.
package sessionstate

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

const namespace = "agent-sessions"

type Store struct{ state state.Store }

var _ session.Store = (*Store)(nil)

func New(st state.Store) *Store {
	if st == nil {
		st = state.NewMemory()
	}
	return &Store{state: st}
}
func hash(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:16]) }
func put(tenant, key string, v any, version int64) state.Op {
	raw, _ := json.Marshal(v)
	o := state.Put(tenant, key, raw)
	o.If = version
	return o
}
func (s *Store) Get(ctx context.Context, tenant, id string) (session.Record, error) {
	row, err := s.state.Lookup(ctx, namespace, tenant, "s:"+id)
	if errors.Is(err, state.ErrNotFound) {
		return session.Record{}, session.ErrNotFound
	}
	if err != nil {
		return session.Record{}, err
	}
	var r session.Record
	err = json.Unmarshal(row.Value, &r)
	return r, err
}

// aliasKey is the row that sends a key's id to the session adopted under
// another id (Adopt).
func aliasKey(keyID string) string { return "k:" + keyID }

// ErrAdopted reports a key, or an id, another session holds already, so it
// cannot be adopted.
var ErrAdopted = fmt.Errorf("%w: the session or its key is taken", session.ErrInvalid)

func (s *Store) Open(ctx context.Context, tenant string, o session.Open) (session.Record, error) {
	k := session.Key{Tenant: tenant, Parent: o.Parent, Agent: o.Agent, Label: o.Label}.Normalize()
	if o.Fresh {
		var b [12]byte
		if _, err := rand.Read(b[:]); err != nil {
			return session.Record{}, err
		}
		k.Label = hex.EncodeToString(b[:])
	}
	if err := k.Validate(); err != nil {
		return session.Record{}, err
	}
	// One key is one session, whatever its id: an adopted conversation
	// (Adopt), or a session opened under the key's LegacyID, is opened as
	// it is, never copied under the key's ID.
	if r, found, err := s.holder(ctx, tenant, k); err != nil {
		return session.Record{}, err
	} else if found {
		return r, nil
	}
	r := session.Record{ID: k.ID(), Key: k, Channel: o.Channel, CreatedAt: time.Now().UTC()}
	if threads.SessionParent(k.Parent) {
		p, err := s.Get(ctx, tenant, k.Parent)
		if err != nil {
			return r, err
		}
		r.Depth = p.Depth + 1
		if r.Depth > 64 {
			return session.Record{}, fmt.Errorf("%w: maximum session depth is 64", session.ErrInvalid)
		}
	}
	if r.Channel == "" {
		r.Channel = "session://" + tenant + "/" + r.ID
	}
	err := s.state.Write(ctx, namespace, put(tenant, "s:"+r.ID, r, state.Missing), put(tenant, "p:"+hash(k.Parent)+":"+r.ID, r, state.Missing), put(tenant, "a:"+hash(k.Agent)+":"+r.ID, r, state.Missing))
	if errors.Is(err, state.ErrConflict) {
		return s.Get(ctx, tenant, r.ID)
	}
	return r, err
}

// holder is the session that holds key k, and found is false when none
// does. The rows under k's ID come first: the conversation adopted under it
// (Adopt), else the session opened under it. Only when there is neither is
// the key's LegacyID read, the ID a release before 2026-12-04 gave it: its
// adoption alias, else its session when that session's key is k. A key
// that has a session under each ID keeps the one under its ID. The rows are
// read in one statement.
//
// Nothing writes under a LegacyID any more, so a legacy row cannot appear
// after this read: Open reads it first and creates under the key's ID only,
// and never makes a second session of a legacy key. Two processes that open
// a key with no session both create under its ID, conditionally, and the
// one that loses reads the winner's. The SDK's Postgres store gets the same
// from its unique key on tenant, parent, agent and label.
func (s *Store) holder(ctx context.Context, tenant string, k session.Key) (session.Record, bool, error) {
	id, legacy := k.ID(), k.LegacyID()
	rows, err := state.LookupMany(ctx, s.state, namespace, tenant, []string{aliasKey(id), aliasKey(legacy), "s:" + id, "s:" + legacy})
	if err != nil {
		return session.Record{}, false, err
	}
	held := make(map[string][]byte, len(rows))
	for _, row := range rows {
		held[row.Key] = row.Value
	}
	for _, at := range []string{id, legacy} {
		if raw, ok := held[aliasKey(at)]; ok {
			var adopted string
			if err := json.Unmarshal(raw, &adopted); err != nil {
				return session.Record{}, false, err
			}
			r, err := s.Get(ctx, tenant, adopted)
			if err != nil {
				return session.Record{ID: adopted}, true, err
			}
			return r, true, nil
		}
		if raw, ok := held["s:"+at]; ok {
			var r session.Record
			if err := json.Unmarshal(raw, &r); err != nil {
				return session.Record{}, false, err
			}
			if at == id || r.Key == k {
				return r, true, nil
			}
		}
	}
	return session.Record{}, false, nil
}

// Adopt records a conversation from before sessions as a session under the
// id it already has, so everything kept under that id (its messages, runs,
// surface ids and links) is the session's. The record's key is o's, with
// an alias from the key's own id to id, so opening that key (Open) finds
// this session and never starts a second one. It is refused when id is a
// key's id ("s_..."), a root session's (o.Parent names a place, not a
// session), or held by a session of another key, and when another session
// holds the key (ErrAdopted). Adopting id again under the same key returns
// its record and writes nothing.
func (s *Store) Adopt(ctx context.Context, tenant, id string, o session.Open) (session.Record, error) {
	k := session.Key{Tenant: tenant, Parent: o.Parent, Agent: o.Agent}.Normalize()
	if err := k.Validate(); err != nil {
		return session.Record{}, err
	}
	switch {
	case id == "" || strings.ContainsAny(id, ":/") || strings.HasPrefix(id, "s_"):
		return session.Record{}, fmt.Errorf("%w: %q is not a conversation's id", session.ErrInvalid, id)
	case o.Label != "" || o.Fresh || threads.SessionParent(k.Parent):
		return session.Record{}, fmt.Errorf("%w: an adopted session is a root, at a place, with no label", session.ErrInvalid)
	}
	if held, err := s.Get(ctx, tenant, id); err == nil {
		if held.Key != k {
			return session.Record{}, fmt.Errorf("%w: %s is the session of another key", ErrAdopted, id)
		}
		return held, nil
	} else if !errors.Is(err, session.ErrNotFound) {
		return session.Record{}, err
	}
	if holder, found, err := s.holder(ctx, tenant, k); found {
		return session.Record{}, fmt.Errorf("%w: session %s holds the key", ErrAdopted, holder.ID)
	} else if err != nil {
		return session.Record{}, err
	}
	r := session.Record{ID: id, Key: k, Channel: o.Channel, CreatedAt: time.Now().UTC()}
	if r.Channel == "" {
		r.Channel = "session://" + tenant + "/" + r.ID
	}
	err := s.state.Write(ctx, namespace,
		put(tenant, "s:"+r.ID, r, state.Missing),
		put(tenant, aliasKey(k.ID()), r.ID, state.Missing),
		put(tenant, "p:"+hash(k.Parent)+":"+r.ID, r, state.Missing),
		put(tenant, "a:"+hash(k.Agent)+":"+r.ID, r, state.Missing))
	if errors.Is(err, state.ErrConflict) {
		// Adopted by another process since it was read: the same key is
		// that adoption, any other a refusal.
		held, gerr := s.Get(ctx, tenant, id)
		if gerr == nil && held.Key == k {
			return held, nil
		}
		return session.Record{}, fmt.Errorf("%w: %s or its key was taken while it was adopted", ErrAdopted, id)
	}
	return r, err
}

// Adoption is the id of the conversation adopted under a key (Adopt), by
// the key's id, or session.ErrNotFound when no adoption holds the key.
func (s *Store) Adoption(ctx context.Context, tenant, keyID string) (string, error) {
	row, err := s.state.Lookup(ctx, namespace, tenant, aliasKey(keyID))
	if errors.Is(err, state.ErrNotFound) {
		return "", session.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	var id string
	err = json.Unmarshal(row.Value, &id)
	return id, err
}

// Unadopt removes the record Adopt wrote under a conversation's id, and
// the alias from its key, for an adoption whose conversation did not
// become the session: the next adoption then decides it afresh. A record
// that binds a run is a session in use and is refused (ErrAdopted), as is
// a key's own id; an id with no record is left as it is.
func (s *Store) Unadopt(ctx context.Context, tenant, id string) error {
	if id == "" || strings.HasPrefix(id, "s_") {
		return fmt.Errorf("%w: %q is not a conversation's id", session.ErrInvalid, id)
	}
	row, err := s.state.Lookup(ctx, namespace, tenant, "s:"+id)
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var r session.Record
	if err := json.Unmarshal(row.Value, &r); err != nil {
		return err
	}
	if bound, err := s.Runs(ctx, tenant, id, 1); err != nil {
		return err
	} else if len(bound) > 0 {
		return fmt.Errorf("%w: %s binds runs", ErrAdopted, id)
	}
	gone := state.Delete(tenant, "s:"+id)
	gone.If = row.Version
	ops := []state.Op{gone,
		state.Delete(tenant, aliasKey(r.Key.ID())),
		state.Delete(tenant, "p:"+hash(r.Key.Parent)+":"+id),
		state.Delete(tenant, "a:"+hash(r.Key.Agent)+":"+id)}
	// An adoption from before 2026-12-04 wrote its alias under the key's
	// LegacyID. It is removed when it names this conversation, at the
	// version it was read.
	if alias, err := s.state.Lookup(ctx, namespace, tenant, aliasKey(r.Key.LegacyID())); err == nil {
		var adopted string
		if err := json.Unmarshal(alias.Value, &adopted); err != nil {
			return err
		}
		if adopted == id {
			ops = append(ops, state.DeleteAt(tenant, aliasKey(r.Key.LegacyID()), alias.Version))
		}
	} else if !errors.Is(err, state.ErrNotFound) {
		return err
	}
	return s.state.Write(ctx, namespace, ops...)
}

func (s *Store) List(ctx context.Context, tenant string, f session.Filter) ([]session.Record, error) {
	prefix := "s:"
	if f.Parent != "" {
		prefix = "p:" + hash(f.Parent) + ":"
	} else if f.Agent != "" {
		prefix = "a:" + hash(f.Agent) + ":"
	}
	n := f.Limit
	if n <= 0 || n > session.MaxPage {
		n = session.MaxPage
	}
	out := []session.Record{}
	after := ""
	// At most 50 pages are scanned, matching the workspace's 10,000 session cap.
	for page := 0; page < 50 && len(out) < n; page++ {
		rows, next, err := s.state.List(ctx, namespace, tenant, state.Query{Prefix: prefix, After: after, Limit: session.MaxPage})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			var r session.Record
			if err := json.Unmarshal(row.Value, &r); err != nil {
				return nil, err
			}
			if (f.Agent == "" || r.Key.Agent == f.Agent) && (f.Parent == "" || r.Key.Parent == f.Parent) {
				out = append(out, r)
				if len(out) == n {
					break
				}
			}
		}
		if next == "" {
			break
		}
		after = next
	}
	return out, nil
}
func (s *Store) Link(ctx context.Context, tenant, id string, l session.Link) error {
	if l.Kind != "context" && l.Kind != "evidence" {
		return fmt.Errorf("%w: link kind is context or evidence", session.ErrInvalid)
	}
	if _, err := s.Get(ctx, tenant, id); err != nil {
		return err
	}
	if _, err := s.Get(ctx, tenant, l.Target); err != nil {
		return err
	}
	if id == l.Target {
		return fmt.Errorf("%w: a session cannot link itself", session.ErrInvalid)
	}
	l.CreatedAt = time.Now().UTC()
	return s.appendOnce(ctx, tenant, "lh:"+id, "l:"+id+":"+l.Target+":"+l.Kind, "ls:"+id+":", l)
}
func (s *Store) Links(ctx context.Context, tenant, id string, limit int) ([]session.Link, error) {
	if _, err := s.Get(ctx, tenant, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > session.MaxPage {
		limit = session.MaxPage
	}
	rows, _, err := s.state.List(ctx, namespace, tenant, state.Query{Prefix: "ls:" + id + ":", Limit: limit})
	if err != nil {
		return nil, err
	}
	out := []session.Link{}
	for _, row := range rows {
		var l session.Link
		if err := json.Unmarshal(row.Value, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}
func (s *Store) BindRun(ctx context.Context, tenant, id, run string) error {
	if run == "" {
		return session.ErrInvalid
	}
	if _, err := s.Get(ctx, tenant, id); err != nil {
		return err
	}
	return s.appendOnce(ctx, tenant, "rh:"+id, "r:"+id+":"+run, "rs:"+id+":", run)
}

// appendOnce keeps identity and insertion order in the same atomic write.
func (s *Store) appendOnce(ctx context.Context, tenant, head, marker, prefix string, value any) error {
	// The duplicate marker, sequence and ordered index commit together.
	// A retry neither consumes a position nor moves an earlier binding.
	return state.Retry(func() error {
		if _, err := s.state.Lookup(ctx, namespace, tenant, marker); err == nil {
			return nil
		} else if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		row, err := s.state.Lookup(ctx, namespace, tenant, head)
		var position int64
		version := state.Missing
		if err == nil {
			if err := json.Unmarshal(row.Value, &position); err != nil {
				return err
			}
			version = row.Version
		} else if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		if position < 0 || position == math.MaxInt64 {
			return fmt.Errorf("%w: session relationship position is exhausted", session.ErrInvalid)
		}
		position++
		return s.state.Write(ctx, namespace,
			put(tenant, head, position, version),
			put(tenant, marker, value, state.Missing),
			put(tenant, prefix+state.Seq(position), value, state.Missing),
		)
	})
}

// Runs returns the newest binding window, oldest first, regardless of run IDs.
func (s *Store) Runs(ctx context.Context, tenant, id string, limit int) ([]string, error) {
	if _, err := s.Get(ctx, tenant, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > session.MaxPage {
		limit = session.MaxPage
	}
	rows, _, err := s.state.List(ctx, namespace, tenant, state.Query{Prefix: "rs:" + id + ":", Limit: limit, Desc: true})
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, row := range rows {
		var id string
		if err := json.Unmarshal(row.Value, &id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	// Select the newest bindings, then replay that window oldest first.
	slices.Reverse(out)
	return out, nil
}

// maxOrdered bounds the bindings BindRunsInOrder reads and rewrites.
const maxOrdered = 10000

// BindRunsInOrder binds runs to a session, each placed before the first run
// already bound that later says comes after it, so runs bound late, such
// as past runs filed once, keep the order they were asked in and the
// newest binding stays the newest run. A run already bound is left where it
// is. The whole ordered index is written at the version its head was read
// at, with the new markers, in one write.
func (s *Store) BindRunsInOrder(ctx context.Context, tenant, id string, runs []string, later func(a, b string) bool) error {
	for _, run := range runs {
		if run == "" {
			return session.ErrInvalid
		}
	}
	if _, err := s.Get(ctx, tenant, id); err != nil {
		return err
	}
	return state.Retry(func() error {
		head := state.Missing
		var position int64
		if row, err := s.state.Lookup(ctx, namespace, tenant, "rh:"+id); err == nil {
			if err := json.Unmarshal(row.Value, &position); err != nil {
				return err
			}
			head = row.Version
		} else if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		var bound []string
		after := ""
		for len(bound) < maxOrdered {
			rows, next, err := s.state.List(ctx, namespace, tenant, state.Query{Prefix: "rs:" + id + ":", After: after, Limit: state.MaxList})
			if err != nil {
				return err
			}
			for _, row := range rows {
				var r string
				if err := json.Unmarshal(row.Value, &r); err != nil {
					return err
				}
				bound = append(bound, r)
			}
			if next == "" {
				break
			}
			after = next
		}
		if position > maxOrdered {
			return fmt.Errorf("%w: session %s holds %d bindings, more than the %d that can be reordered", session.ErrInvalid, id, position, maxOrdered)
		}
		if int64(len(bound)) != position {
			// A binding was made between reading the head and the index:
			// read both again.
			return state.ErrConflict
		}
		order := slices.Clone(bound)
		var added []string
		for _, run := range runs {
			if slices.Contains(order, run) {
				continue
			}
			if _, err := s.state.Lookup(ctx, namespace, tenant, "r:"+id+":"+run); err == nil {
				continue
			} else if !errors.Is(err, state.ErrNotFound) {
				return err
			}
			at := slices.IndexFunc(order, func(b string) bool { return slices.Contains(bound, b) && later(b, run) })
			if at < 0 {
				at = len(order)
			}
			order = slices.Insert(order, at, run)
			added = append(added, run)
		}
		if len(added) == 0 {
			return nil
		}
		ops := []state.Op{put(tenant, "rh:"+id, int64(len(order)), head)}
		for _, run := range added {
			ops = append(ops, put(tenant, "r:"+id+":"+run, run, state.Missing))
		}
		for i, run := range order {
			raw, _ := json.Marshal(run)
			ops = append(ops, state.Put(tenant, "rs:"+id+":"+state.Seq(int64(i+1)), raw))
		}
		return s.state.Write(ctx, namespace, ops...)
	})
}
