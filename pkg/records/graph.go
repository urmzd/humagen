package records

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/urmzd/humagen/pkg/state"
)

type Link struct {
	From     string `json:"from"`
	Relation string `json:"relation"`
	To       string `json:"to"`
}

// Both adjacency indexes change together. The same relationship has one identity.
func (s *Store) Link(ctx context.Context, tenant string, l Link, remove bool) error {
	if !name.MatchString(l.Relation) || l.From == l.To {
		return ErrInvalid
	}
	for _, path := range []string{l.From, l.To} {
		if _, err := s.Get(ctx, tenant, path); err != nil {
			return err
		}
	}
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	op := func(path, suffix string) state.Op {
		key := "edge/" + path + "/" + l.Relation + "/" + suffix
		if remove {
			return state.Delete(tenant, key)
		}
		return state.Put(tenant, key, data)
	}
	return s.db.Write(ctx, namespace, op(l.From, "out/"+l.To), op(l.To, "in/"+l.From))
}

type Impact struct {
	Records   []string            `json:"records"`
	Links     []Link              `json:"links"`
	Owners    map[string][]string `json:"owners"`
	Truncated bool                `json:"truncated"`
}

// Impact walks through readable projects only. Reaching a hidden node
// never grants access to its owner or to other nodes behind it.
func (s *Store) Impact(ctx context.Context, tenant, path string, canRead func(string) bool) (Impact, error) {
	var out Impact
	project, err := Project(path, 3)
	if err != nil {
		return out, err
	}
	if !canRead(project) {
		return out, state.ErrNotFound
	}
	out.Owners = map[string][]string{}
	out.Records = []string{path}
	seen := map[string]int{path: 0}
	links := map[Link]bool{}
	for i := 0; i < len(out.Records); i++ {
		at := out.Records[i]
		row, err := s.Get(ctx, tenant, at)
		if err != nil {
			return Impact{}, err
		}
		if row.Owner != "" {
			out.Owners[row.Owner] = append(out.Owners[row.Owner], at)
		}
		edges, more, err := s.db.List(ctx, namespace, tenant, state.Query{Prefix: "edge/" + at + "/", Limit: MaxImpact})
		if err != nil {
			return Impact{}, err
		}
		if more != "" {
			out.Truncated = true
		}
		for _, edge := range edges {
			var l Link
			if err = json.Unmarshal(edge.Value, &l); err != nil {
				return Impact{}, err
			}
			next := l.To
			if next == at {
				next = l.From
			}
			if links[l] {
				continue
			}
			project, err := Project(next, 3)
			if err != nil {
				return Impact{}, err
			}
			if !canRead(project) {
				continue
			}
			if len(links) >= MaxImpact {
				out.Truncated = true
				continue
			}
			if _, ok := seen[next]; !ok {
				if len(seen) >= MaxImpact || seen[at] >= MaxDepth {
					out.Truncated = true
					continue
				}
				seen[next] = seen[at] + 1
				out.Records = append(out.Records, next)
			}
			links[l] = true
			out.Links = append(out.Links, l)
		}
	}
	return out, nil
}

type Watch struct {
	AfterVersion int64  `json:"after_version,omitempty"`
	Path         string `json:"path"`
	Event        string `json:"event"`
	Owner        string `json:"owner"`
	Agent        string `json:"agent,omitempty"`
}

// Watch stores a person's subscription. Event keys are canonicalized by
// the platform from a record path or a verified, project-bound PR number.
func (s *Store) Watch(ctx context.Context, tenant string, w Watch, remove bool) error {
	if _, err := Project(w.Path, 3); err != nil {
		return err
	}
	if w.Owner == "" || w.Event == "" || strings.Contains(w.Event, "\x00") {
		return ErrInvalid
	}
	key := w.key()
	if remove {
		return s.db.Write(ctx, namespace, state.Delete(tenant, key))
	}
	row, err := s.Get(ctx, tenant, w.Path)
	if err != nil {
		return err
	}
	// Retrying a write that predates the subscription must be silent.
	if !strings.HasPrefix(w.Event, "merge/") {
		w.AfterVersion = row.Version
	}
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, namespace, state.Put(tenant, key, data))
}

func (w Watch) key() string { return "watch/" + w.Event + "/@/" + w.Path + "/" + w.Owner }

// Watching checks one active subscription without scanning other accounts.
func (s *Store) Watching(ctx context.Context, tenant string, w Watch, version int64) (bool, error) {
	rec, err := s.db.Lookup(ctx, namespace, tenant, w.key())
	if errors.Is(err, state.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var current Watch
	if err = json.Unmarshal(rec.Value, &current); err != nil {
		return false, err
	}
	return current.Agent == w.Agent && current.Owner == w.Owner && current.Event == w.Event && current.Path == w.Path && (version == 0 || version > current.AfterVersion), nil
}

// EachWatch pages subscriptions in stable order. A popular event must
// not prevent the record from being updated or drop its later subscribers.
func (s *Store) EachWatch(ctx context.Context, tenant, event string, visit func(Watch) error) error {
	q := state.Query{Prefix: "watch/" + event + "/@/", Limit: 50}
	for {
		rows, more, err := s.db.List(ctx, namespace, tenant, q)
		if err != nil {
			return err
		}
		for _, r := range rows {
			var w Watch
			if err = json.Unmarshal(r.Value, &w); err != nil {
				return err
			}
			if w.Event != event || r.Key != w.key() {
				return errors.New("invalid watch index")
			}
			if err = visit(w); err != nil {
				return err
			}
		}
		if more == "" {
			return nil
		}
		q.After = more
	}
}

func (s *Store) Databases(ctx context.Context, tenant, project, after string) ([]string, string, error) {
	if _, err := Project(project, 1); err != nil {
		return nil, "", err
	}
	if after != "" && !name.MatchString(after) {
		return nil, "", ErrInvalid
	}
	prefix := "db/" + project + "/"
	rows, next, err := s.db.List(ctx, namespace, tenant, state.Query{Prefix: prefix, After: prefix + after, Limit: 50})
	out := []string{}
	for _, r := range rows {
		out = append(out, strings.TrimPrefix(r.Key, "db/"))
	}
	return out, strings.TrimPrefix(next, prefix), err
}
