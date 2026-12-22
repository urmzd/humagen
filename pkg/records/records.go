// Package records stores project databases on the same versioned storage
// contract as the rest of Humagen. A database has one schema and independent
// rows. Readers never load a workspace, or a whole database, to change a row.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
)

const namespace = "work_records"
const PageSize = 10
const MaxDepth = 4
const MaxImpact = 50

var name = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
var ErrInvalid = errors.New("invalid record")
var ErrLimit = errors.New("record graph exceeds the traversal limit")

type Store struct{ db state.Store }

func Open(db state.Store) *Store {
	if db == nil {
		db = state.NewMemory()
	}
	return &Store{db}
}

// Addresses use a project name (~ for the root), database and stable local ID.
func Project(path string, parts int) (string, error) {
	s := strings.Split(path, "/")
	if len(s) != parts || (s[0] != "~" && !projects.ValidName(s[0])) {
		return "", fmt.Errorf("%w: expected %d path components starting with a project", ErrInvalid, parts)
	}
	for _, v := range s[1:] {
		if !name.MatchString(v) {
			return "", fmt.Errorf("%w: use lowercase identifiers of at most 64 characters", ErrInvalid)
		}
	}
	return s[0], nil
}

type Fields map[string]any
type Database struct {
	Path    string            `json:"path"`
	Version int64             `json:"version"`
	Fields  map[string]string `json:"fields"`
	Views   map[string]Fields `json:"views,omitempty"`
	// Workflows post the specified next step when a row enters the named view.
	Workflows map[string]string `json:"workflows,omitempty"`
}

type Row struct {
	Path      string            `json:"path"`
	Version   int64             `json:"version"`
	Values    Fields            `json:"values"`
	Owner     string            `json:"owner,omitempty"`
	UpdatedBy string            `json:"updated_by"`
	UpdatedAt time.Time         `json:"updated_at"`
	Actions   map[string]string `json:"actions,omitempty"`
}

func (d Database) validate(f Fields) error {
	for k, v := range f {
		valid := false
		switch d.Fields[k] {
		case "text":
			_, valid = v.(string)
		case "number":
			_, valid = v.(float64)
		case "boolean":
			_, valid = v.(bool)
		case "date":
			val, _ := v.(string)
			_, err := time.Parse(time.DateOnly, val)
			valid = err == nil
		}
		if !valid {
			return fmt.Errorf("%w: unknown field or wrong type for %q", ErrInvalid, k)
		}
	}
	return nil
}

func (s *Store) Database(ctx context.Context, tenant, path string) (Database, error) {
	if _, err := Project(path, 2); err != nil {
		return Database{}, err
	}
	rec, err := s.db.Lookup(ctx, namespace, tenant, "db/"+path)
	if err != nil {
		return Database{}, err
	}
	var d Database
	err = json.Unmarshal(rec.Value, &d)
	return d, err
}

// Define replaces the schema with an additive revision. Existing fields
// cannot disappear or change type, even during a concurrent row write.
func (s *Store) Define(ctx context.Context, tenant string, d Database) (Database, error) {
	if _, err := Project(d.Path, 2); err != nil {
		return Database{}, err
	}
	if len(d.Fields) == 0 || len(d.Fields) > 64 || len(d.Views) > 16 || d.Version < 0 {
		return Database{}, ErrInvalid
	}
	for field, kind := range d.Fields {
		if !name.MatchString(field) || (kind != "text" && kind != "number" && kind != "boolean" && kind != "date") {
			return Database{}, fmt.Errorf("%w: field %q must have type text, number, boolean or date", ErrInvalid, field)
		}
	}
	for view, f := range d.Views {
		if !name.MatchString(view) || len(f) == 0 {
			return Database{}, ErrInvalid
		}
		if err := d.validate(f); err != nil {
			return Database{}, err
		}
	}
	for view, action := range d.Workflows {
		if d.Views[view] == nil || strings.TrimSpace(action) == "" || len(action) > 500 {
			return Database{}, fmt.Errorf("%w: workflow needs a view and a next step", ErrInvalid)
		}
	}
	prev := state.Missing
	if d.Version != 0 {
		old, err := s.Database(ctx, tenant, d.Path)
		if err != nil {
			return Database{}, err
		}
		if old.Version != d.Version {
			return Database{}, state.ErrConflict
		}
		for k, v := range old.Fields {
			if d.Fields[k] != v {
				return Database{}, fmt.Errorf("%w: keep existing field %s and its type", ErrInvalid, k)
			}
		}
		prev = d.Version
	}
	d.Version++
	data, err := json.Marshal(d)
	if err != nil || len(data) > 8192 {
		return Database{}, ErrInvalid
	}
	if err = s.db.Write(ctx, namespace, state.PutAt(tenant, "db/"+d.Path, data, prev)); err != nil {
		return Database{}, err
	}
	return d, nil
}

func (s *Store) Get(ctx context.Context, tenant, path string) (Row, error) {
	if _, err := Project(path, 3); err != nil {
		return Row{}, err
	}
	r, err := s.db.Lookup(ctx, namespace, tenant, "row/"+path)
	if err != nil {
		return Row{}, err
	}
	var row Row
	err = json.Unmarshal(r.Value, &row)
	return row, err
}

func matches(values, filter Fields) bool {
	for k, v := range filter {
		if values[k] != v {
			return false
		}
	}
	return true
}

// Save is a compare-and-swap replacement. An exact replay of a write is
// safe, including after a crash between committing and raising the inbox item.
func (s *Store) Save(ctx context.Context, tenant, actor string, now time.Time, row Row) (Row, error) {
	if _, err := Project(row.Path, 3); err != nil {
		return Row{}, err
	}
	d, err := s.Database(ctx, tenant, row.Path[:strings.LastIndex(row.Path, "/")])
	if err != nil {
		return Row{}, err
	}
	if row.Version < 0 || len(row.Values) == 0 || actor == "" || len(row.Owner) > 256 {
		return Row{}, ErrInvalid
	}
	if err = d.validate(row.Values); err != nil {
		return Row{}, err
	}
	old, err := s.Get(ctx, tenant, row.Path)
	prev := state.Missing
	if err == nil {
		if old.UpdatedBy == actor && old.Owner == row.Owner && maps.Equal(old.Values, row.Values) && (old.Version == row.Version+1 || old.Version == row.Version) {
			return old, nil
		}
		if old.Version != row.Version {
			return Row{}, state.ErrConflict
		}
		prev = old.Version
	} else if !errors.Is(err, state.ErrNotFound) {
		return Row{}, err
	} else if row.Version != 0 {
		return Row{}, state.ErrConflict
	}
	row.Actions = map[string]string{}
	for view, action := range d.Workflows {
		if matches(row.Values, d.Views[view]) && !matches(old.Values, d.Views[view]) {
			row.Actions[view] = action
		}
	}
	row.UpdatedAt = now.UTC()
	row.UpdatedBy = actor
	row.Version++
	data, err := json.Marshal(row)
	if err != nil || len(data) > 4096 {
		return Row{}, fmt.Errorf("%w: maximum 4096 bytes per row", ErrInvalid)
	}
	if err = s.db.Write(ctx, namespace, state.PutAt(tenant, "row/"+row.Path, data, prev)); err != nil {
		return Row{}, err
	}
	return row, nil
}

type Page struct {
	Rows []Row  `json:"rows"`
	Next string `json:"next,omitempty"`
}

// Find scans one bounded window. A filtered page may have a cursor even
// when it has no matches. A cursor never changes the project or table.
func (s *Store) Find(ctx context.Context, tenant, path, view, after string, filter Fields) (Page, error) {
	d, err := s.Database(ctx, tenant, path)
	if err != nil {
		return Page{}, err
	}
	if view != "" && d.Views[view] == nil || after != "" && !name.MatchString(after) {
		return Page{}, ErrInvalid
	}
	if err = d.validate(filter); err != nil {
		return Page{}, err
	}
	prefix := "row/" + path + "/"
	rows, next, err := s.db.List(ctx, namespace, tenant, state.Query{Prefix: prefix, After: prefix + after, Limit: 100})
	if err != nil {
		return Page{}, err
	}
	page := Page{Rows: []Row{}, Next: strings.TrimPrefix(next, prefix)}
	for i, r := range rows {
		var row Row
		if err = json.Unmarshal(r.Value, &row); err != nil {
			return Page{}, err
		}
		if matches(row.Values, d.Views[view]) && matches(row.Values, filter) {
			page.Rows = append(page.Rows, row)
			if len(page.Rows) == PageSize && i < len(rows)-1 {
				page.Next = strings.TrimPrefix(r.Key, prefix)
				break
			}
		}
	}
	return page, nil
}
