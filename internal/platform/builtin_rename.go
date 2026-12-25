package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/state"
)

// Moving a workspace's built-in agents to the names they have now
// (humagenctl migrate builtin-names; builtin_names.go says why it is one
// step). The agent is copied with its whole history. What the workspace set
// for it goes with it:
//
//   - moved, where the former name reads what is kept under the new one, or
//     has no more use for it: pauses, action policies, call policies, memory,
//     looks, and every setting that names one agent;
//   - copied, or listed beside the former name, where a conversation that
//     still uses the former name would lose a limit or its access without
//     it: spend limits, homes, default skills, and every list of agents.
//
// Conversations, runs and the audit log name the agent that did the work,
// and are left as they are.

// BuiltinRenames is what RenameBuiltins did in a workspace, or would do.
type BuiltinRenames struct {
	Tenant string
	// Agents are the agents moved.
	Agents []BuiltinRename
	// Left are the agents that keep their former name, each with why.
	Left []BuiltinRename
	// Settings are how many records of each kind were changed.
	Settings []RenamedSettings
	// Callers are the workspace's own agents whose list of agents to call
	// names a former handle, which still answers them.
	Callers []string
}

// BuiltinRename is one agent's former name and its name now.
type BuiltinRename struct {
	Former, Current string
	// Revisions is how many revisions the agent has.
	Revisions int
	// Why is why it was left.
	Why string
}

// RenamedSettings counts the records of one kind that changed.
type RenamedSettings struct {
	What    string
	Records int
}

// Changes is how many agents and settings changed, or would.
func (r BuiltinRenames) Changes() int {
	n := len(r.Agents)
	for _, s := range r.Settings {
		n += s.Records
	}
	return n
}

// RenameBuiltins moves tenant's built-in agents from their former names to
// the names they have now, with what the workspace set for each. It writes
// nothing unless apply is set, and finds nothing to do once it has. An agent
// whose name now belongs to an agent or a person of the workspace's is left,
// and so is one whose settings meet others already kept under that name.
//
// No server may be writing the workspace meanwhile. An agent is moved last,
// in one write, so an error part way leaves it under its former name and a
// second call finishes the work.
func (p *Platform) RenameBuiltins(ctx context.Context, tenant string, apply bool) (BuiltinRenames, error) {
	out := BuiltinRenames{Tenant: tenant}
	names := map[string]string{}
	for _, former := range slices.Sorted(maps.Keys(legacy.RenamedAgents())) {
		current := legacy.RenamedAgents()[former]
		held, err := p.holdsBuiltin(ctx, tenant, former)
		if err != nil {
			return out, err
		}
		if !held {
			continue
		}
		if done, err := p.holdsBuiltin(ctx, tenant, current); err != nil {
			return out, err
		} else if done {
			continue
		}
		why, err := p.nameHeldBy(ctx, tenant, current)
		if err != nil {
			return out, err
		}
		if why != "" {
			out.Left = append(out.Left, BuiltinRename{Former: former, Current: current, Why: why})
			continue
		}
		names[former] = current
	}
	var plan []renamePlan
	for {
		var met map[string]string
		var err error
		if plan, met, err = p.planRenames(ctx, tenant, names); err != nil {
			return out, err
		}
		if len(met) == 0 {
			break
		}
		for _, former := range slices.Sorted(maps.Keys(met)) {
			out.Left = append(out.Left, BuiltinRename{Former: former, Current: names[former], Why: met[former]})
			delete(names, former)
		}
	}
	for _, pl := range plan {
		if apply {
			if err := pl.write(ctx, p.sharedState()); err != nil {
				return out, fmt.Errorf("platform: rename built-in agents: %s: %w", pl.what, err)
			}
		}
		out.Settings = append(out.Settings, RenamedSettings{What: pl.what, Records: pl.records})
	}
	catalog, ok := p.Agents.(*wire.Agents)
	if !ok && len(names) > 0 {
		return out, errors.New("platform: rename built-in agents: this server's agent store cannot copy an agent")
	}
	for _, former := range slices.Sorted(maps.Keys(names)) {
		history, err := p.Agents.History(ctx, tenant, former)
		if err != nil {
			return out, err
		}
		if apply {
			if err := catalog.CopyAs(ctx, tenant, former, names[former]); err != nil {
				return out, fmt.Errorf("platform: rename @%s: %w", former, err)
			}
		}
		out.Agents = append(out.Agents, BuiltinRename{Former: former, Current: names[former], Revisions: len(history)})
	}
	var err error
	out.Callers, err = p.formerCallers(ctx, tenant)
	return out, err
}

// nameHeldBy is who in tenant has a name an agent would move to, as a clause,
// or "" when nobody does.
func (p *Platform) nameHeldBy(ctx context.Context, tenant, name string) (string, error) {
	if p.checkTag(tenant, name) != nil {
		return "a person goes by @" + name, nil
	}
	_, err := p.Agents.History(ctx, tenant, name)
	if errors.Is(err, wire.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, err := p.Agents.Get(ctx, tenant, name, 0); errors.Is(err, wire.ErrNotFound) {
		return "an agent called @" + name + " was retired here, and its name stays taken", nil
	} else if err != nil {
		return "", err
	}
	return "the workspace has its own agent called @" + name, nil
}

// formerCallers are the workspace's own agents that may call an agent by its
// former name.
func (p *Platform) formerCallers(ctx context.Context, tenant string) ([]string, error) {
	var out []string
	page := wire.Page{Size: wire.MaxPageSize}
	for {
		revs, next, err := p.Agents.List(ctx, tenant, page)
		if err != nil {
			return nil, err
		}
		for _, r := range revs {
			if owns, err := p.ownsBuiltin(ctx, tenant, r); err != nil {
				return nil, err
			} else if !owns && slices.ContainsFunc(r.Spec.Access.Spawn, legacy.IsRenamedAgent) {
				out = append(out, r.Spec.Name)
			}
		}
		if next == "" {
			return out, nil
		}
		page.Token = next
	}
}

// renameRule is how one kind of record names agents.
type renameRule struct {
	// what the records are, in the plural, for the report.
	what, namespace string
	// prefixes are the starts of the keys to read. None is every key.
	prefixes []string
	// key returns the agent a key names and the key with to in its place. Nil,
	// or an agent of "", is a record no agent is named in the key of.
	key func(key string) (agent string, as func(to string) string)
	// keep leaves the record under the former name too.
	keep bool
	// counted is the key of the number of records, which a copy adds to.
	counted string
	// touch is the key of a record every write to the tenant moves.
	touch string
	// edits are where the record itself names agents.
	edits []renameEdit
	// after adds to the ops of one changed record, given every record read.
	after func(recs map[string]state.Record, changed state.Record) []state.Op
}

// renameEdit changes what is at a path in a record. A path's parts are split
// at ".", and "*" is every member of an object or a list.
type renameEdit struct {
	path string
	as   func(names map[string]string, v any) any
}

func keyNames(key string) (string, func(string) string) {
	return key, func(to string) string { return to }
}

// keyAfter is the key prefix and then the agent.
func keyAfter(prefix string) func(string) (string, func(string) string) {
	return func(key string) (string, func(string) string) {
		agent, ok := strings.CutPrefix(key, prefix)
		if !ok {
			return "", nil
		}
		return agent, func(to string) string { return prefix + to }
	}
}

// keyLast is the agent after the last sep, in a key that starts with prefix.
func keyLast(prefix, sep string) func(string) (string, func(string) string) {
	return func(key string) (string, func(string) string) {
		i := strings.LastIndex(key, sep)
		if i < 0 || !strings.HasPrefix(key, prefix) {
			return "", nil
		}
		return key[i+len(sep):], func(to string) string { return key[:i+len(sep)] + to }
	}
}

// keyMemory is a memory owner: an agent, or an agent in a project.
func keyMemory(key string) (string, func(string) string) {
	if strings.HasPrefix(key, "agent:") {
		return keyLast("agent:", "/")(key)
	}
	return keyNames(key)
}

// keyTree is a drive tree's key, "agent/<project>/<agent>", and what a tree
// keeps under it after "#".
func keyTree(key string) (string, func(string) string) {
	tree, rest, more := strings.Cut(key, "#")
	agent, as := keyLast("agent/", "/")(tree)
	if as == nil {
		return "", nil
	}
	return agent, func(to string) string {
		if more {
			return as(to) + "#" + rest
		}
		return as(to)
	}
}

// renamed is the one agent a string names.
func renamed(names map[string]string, v any) any {
	if s, ok := v.(string); ok && names[s] != "" {
		return names[s]
	}
	return v
}

// beside adds each agent's name after its former one in a list of agents.
func beside(names map[string]string, v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		out = append(out, item)
		if s, ok := item.(string); ok && names[s] != "" && !slices.Contains(list, any(names[s])) {
			out = append(out, names[s])
		}
	}
	return out
}

// rekeyed moves the members of an object kept by agent.
func rekeyed(names map[string]string, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for former, current := range names {
		if had, ok := m[former]; ok {
			m[current] = had
			delete(m, former)
		}
	}
	return m
}

// scoped is a scope's {"kind":"agent","name":...}.
func scoped(names map[string]string, v any) any {
	if m, ok := v.(map[string]any); ok && m["kind"] == "agent" {
		m["name"] = renamed(names, m["name"])
	}
	return v
}

// scopedToo copies each item of a list whose scope is an agent.
func scopedToo(names map[string]string, v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	scope := func(item any) (map[string]any, string) {
		m, _ := item.(map[string]any)
		s, _ := m["scope"].(map[string]any)
		name, _ := s["name"].(string)
		if s["kind"] != "agent" {
			return m, ""
		}
		return m, name
	}
	out := slices.Clone(list)
	for _, item := range list {
		m, former := scope(item)
		current := names[former]
		if current == "" || slices.ContainsFunc(list, func(o any) bool { _, n := scope(o); return n == current }) {
			continue
		}
		too := maps.Clone(m)
		too["scope"] = map[string]any{"kind": "agent", "name": current}
		out = append(out, too)
	}
	return out
}

// connectionAgents names a connection's agents. Its default moves, and the former
// name stays on its list, so a conversation begun under it goes on.
func connectionAgents(names map[string]string, v any) any {
	c, ok := v.(map[string]any)
	if !ok {
		return v
	}
	list, _ := c["agents"].([]any)
	list, _ = beside(names, list).([]any)
	if former, _ := c["default_agent"].(string); names[former] != "" {
		c["default_agent"] = names[former]
		if !slices.Contains(list, any("*")) && !slices.Contains(list, any(former)) {
			list = append(list, former)
		}
	}
	if len(list) > 0 {
		c["agents"] = list
	}
	return c
}

// suiteSubject is the agent an evaluation suite tests.
func suiteSubject(names map[string]string, v any) any {
	if m, ok := v.(map[string]any); ok && m["target"] == "agent" {
		m["subject"] = renamed(names, m["subject"])
	}
	return v
}

// renameRules are every kind of record a workspace sets something for an
// agent in. A new one belongs here for as long as a workspace may still have
// an agent under a former name.
var renameRules = []renameRule{
	{what: "pauses and action policies", namespace: "operations", prefixes: []string{"control:"}, key: keyAfter("control:"),
		edits: []renameEdit{{"control.agent", renamed}}},
	{what: "pauses and action policies", namespace: "operations", prefixes: []string{"policy:agent:"}, key: keyAfter("policy:agent:"),
		edits: []renameEdit{{"policy.scope", scoped}}},
	{what: "call policies", namespace: "callpolicy", key: keyNames,
		edits: []renameEdit{{"agent", renamed}, {"allow", beside}, {"trusted", beside}}},
	{what: "spend limits", namespace: "policy", prefixes: []string{"policies"},
		edits: []renameEdit{{"policies", scopedToo}, {"versions", scopedToo}}},
	{what: "projects", namespace: "projects", prefixes: []string{"p:"}, touch: "head",
		edits: []renameEdit{{"agents.enable", beside}, {"agents.allow", beside}, {"agents.default", renamed}}},
	{what: "agent homes", namespace: "projects", prefixes: []string{"a:"}, key: keyAfter("a:"), keep: true, touch: "head",
		edits: []renameEdit{{"agent", renamed}}},
	{what: "connections", namespace: "clients",
		edits: []renameEdit{{"client", connectionAgents}, {"client.bots.*", renamed}, {"client.github.automations.*.agent", renamed}}},
	{what: "repository settings", namespace: "github_repo_settings", edits: []renameEdit{{"agent", renamed}}},
	{what: "schedules", namespace: schedulesNamespace, edits: []renameEdit{{"schedule.Agent", renamed}}, after: keepScheduleCursor},
	{what: "workspace settings", namespace: "settings", prefixes: []string{settingsKey},
		edits: []renameEdit{{"title_agent", renamed}, {"memory_agent", renamed}, {"triage_agent", renamed}, {"events.*.agent", renamed}}},
	{what: "document collections", namespace: "corpora", prefixes: []string{"c/"}, edits: []renameEdit{{"corpus.agents", beside}}},
	{what: "evaluation suites", namespace: "evals", prefixes: []string{"suite/"}, edits: []renameEdit{{"suite", suiteSubject}}},
	{what: "default skills", namespace: "library.agent_defaults", key: func(key string) (string, func(string) string) {
		if strings.HasPrefix(key, "u:") {
			return keyLast("u:", ":")(key)
		}
		return keyNames(key)
	}, keep: true, counted: "#count", edits: []renameEdit{{"agent", renamed}}},
	{what: "looks and colors", namespace: "agent-looks", edits: []renameEdit{{"", rekeyed}}},
	{what: "looks and colors", namespace: "agent-colors", key: keyNames, edits: []renameEdit{{"", rekeyed}}},
	{what: "memory", namespace: "drive.trees", prefixes: []string{"agent/"}, key: keyTree, edits: []renameEdit{{"tree.agent", renamed}}},
	{what: "memory", namespace: "drive.versions", prefixes: []string{"agent/"}, key: keyTree, edits: []renameEdit{{"tree.agent", renamed}}},
	{what: "memory", namespace: "drive.dir", prefixes: []string{"agent/"}, key: keyTree, edits: []renameEdit{{"agent", renamed}}},
	{what: "memory", namespace: "memory", key: keyMemory},
}

// keepScheduleCursor keeps a schedule's place in time: a cursor names the
// version of its schedule, which writing the schedule moves by one.
func keepScheduleCursor(recs map[string]state.Record, changed state.Record) []state.Op {
	at, ok := recs[cursorKey(changed.Key)]
	var c scheduleCursor
	if !ok || json.Unmarshal(at.Value, &c) != nil || c.Version != changed.Version {
		return nil
	}
	c.Version++
	op, err := recordOp(at.Tenant, at.Key, c, at.Version)
	if err != nil {
		return nil
	}
	return []state.Op{op}
}

// renamePlan is what one kind of record needs written. Each group of ops goes
// in one write.
type renamePlan struct {
	what    string
	records int
	writes  []renameWrite
}

type renameWrite struct {
	namespace string
	groups    [][]state.Op
}

// maxRenameOps is about how many records one write of the rename holds.
const maxRenameOps = 400

func (r renamePlan) write(ctx context.Context, st state.Store) error {
	for _, w := range r.writes {
		var ops []state.Op
		for i, group := range w.groups {
			ops = append(ops, group...)
			if len(ops) < maxRenameOps && i < len(w.groups)-1 {
				continue
			}
			c, cancel := context.WithTimeout(ctx, state.Timeout)
			err := st.Write(c, w.namespace, ops...)
			cancel()
			if errors.Is(err, state.ErrConflict) {
				return fmt.Errorf("%w: something else is writing this workspace; stop every server on this database, then run it again", err)
			}
			if err != nil {
				return err
			}
			ops = nil
		}
	}
	return nil
}

// planRenames reads what tenant keeps for the agents in names, former name to
// current, and says what to write. met holds the agents whose current name
// already keeps something else, with what it is.
func (p *Platform) planRenames(ctx context.Context, tenant string, names map[string]string) (plans []renamePlan, met map[string]string, err error) {
	met = map[string]string{}
	if len(names) == 0 {
		return nil, met, nil
	}
	for _, rule := range renameRules {
		w, n, err := rule.plan(ctx, p.sharedState(), tenant, names, met)
		if err != nil {
			return nil, nil, fmt.Errorf("platform: read %s: %w", rule.what, err)
		}
		if n == 0 {
			continue
		}
		if i := slices.IndexFunc(plans, func(have renamePlan) bool { return have.what == rule.what }); i >= 0 {
			plans[i].records += n
			plans[i].writes = append(plans[i].writes, w)
			continue
		}
		plans = append(plans, renamePlan{what: rule.what, records: n, writes: []renameWrite{w}})
	}
	return plans, met, nil
}

func (r renameRule) plan(ctx context.Context, st state.Store, tenant string, names, met map[string]string) (renameWrite, int, error) {
	w := renameWrite{namespace: r.namespace}
	recs, err := r.read(ctx, st, tenant)
	if err != nil {
		return w, 0, err
	}
	copied := 0
	for _, key := range slices.Sorted(maps.Keys(recs)) {
		rec := recs[key]
		value, err := r.edit(rec.Value, names)
		if err != nil {
			return w, 0, fmt.Errorf("%q: %w", key, err)
		}
		former, as := "", (func(string) string)(nil)
		if r.key != nil {
			former, as = r.key(key)
		}
		if names[former] == "" {
			if value != nil {
				group := []state.Op{state.PutAt(tenant, key, value, rec.Version)}
				if r.after != nil {
					group = append(group, r.after(recs, rec)...)
				}
				w.groups = append(w.groups, group)
			}
			continue
		}
		if value == nil {
			value = rec.Value
		}
		to := as(names[former])
		var group []state.Op
		if have, ok := recs[to]; !ok {
			group = append(group, state.Create(tenant, to, value))
			if r.counted != "" && key == former {
				copied++
			}
		} else if !bytes.Equal(canonicalJSON(have.Value), canonicalJSON(value)) {
			met[former] = fmt.Sprintf("the workspace already keeps %s for the name @%s", r.what, names[former])
			continue
		}
		if !r.keep {
			group = append(group, state.DeleteAt(tenant, key, rec.Version))
		}
		if len(group) > 0 {
			w.groups = append(w.groups, group)
		}
	}
	n := len(w.groups)
	if n == 0 {
		return w, 0, nil
	}
	if count, ok := recs[r.counted]; ok && copied > 0 {
		var had int
		if err := json.Unmarshal(count.Value, &had); err != nil {
			return w, 0, fmt.Errorf("%q: %w", r.counted, err)
		}
		op, err := recordOp(tenant, r.counted, had+copied, count.Version)
		if err != nil {
			return w, 0, err
		}
		w.groups[0] = append(w.groups[0], op)
	}
	if r.touch != "" {
		c, cancel := context.WithTimeout(ctx, state.Timeout)
		defer cancel()
		switch head, err := st.Lookup(c, r.namespace, tenant, r.touch); {
		case err == nil:
			w.groups[0] = append(w.groups[0], state.Put(tenant, r.touch, head.Value))
		case !errors.Is(err, state.ErrNotFound):
			return w, 0, err
		}
	}
	return w, n, nil
}

// read is every record the rule is for, by key.
func (r renameRule) read(ctx context.Context, st state.Store, tenant string) (map[string]state.Record, error) {
	out := map[string]state.Record{}
	prefixes := r.prefixes
	if len(prefixes) == 0 {
		prefixes = []string{""}
	}
	for _, prefix := range prefixes {
		for after := ""; ; {
			c, cancel := context.WithTimeout(ctx, state.Timeout)
			recs, next, err := st.List(c, r.namespace, tenant, state.Query{Prefix: prefix, After: after, Limit: state.MaxList})
			cancel()
			if err != nil {
				return nil, err
			}
			for _, rec := range recs {
				rec.Tenant = tenant
				out[rec.Key] = rec
			}
			if next == "" {
				break
			}
			after = next
		}
	}
	return out, nil
}

// edit is a record with its agents renamed, or nil when it names none.
func (r renameRule) edit(raw []byte, names map[string]string) ([]byte, error) {
	if len(r.edits) == 0 || !slices.ContainsFunc(slices.Collect(maps.Keys(names)), func(former string) bool { return bytes.Contains(raw, []byte(former)) }) {
		return nil, nil
	}
	v, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}
	for _, e := range r.edits {
		var path []string
		if e.path != "" {
			path = strings.Split(e.path, ".")
		}
		v = editAt(v, path, func(at any) any { return e.as(names, at) })
	}
	next, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(next, canonicalJSON(raw)) {
		return nil, nil
	}
	return next, nil
}

// editAt is v with what is at path changed by fn. A path v does not have
// changes nothing.
func editAt(v any, path []string, fn func(any) any) any {
	if len(path) == 0 {
		return fn(v)
	}
	switch at := v.(type) {
	case map[string]any:
		for k, member := range at {
			if path[0] == "*" || path[0] == k {
				at[k] = editAt(member, path[1:], fn)
			}
		}
	case []any:
		if path[0] == "*" {
			for i, member := range at {
				at[i] = editAt(member, path[1:], fn)
			}
		}
	}
	return v
}

// decodeJSON reads a record with its numbers as they were written.
func decodeJSON(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

// canonicalJSON is a record as this file would write it.
func canonicalJSON(raw []byte) []byte {
	v, err := decodeJSON(raw)
	if err != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}
