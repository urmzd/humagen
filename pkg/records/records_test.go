package records

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func TestRecordsAcrossStores(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		db := open(t)
		s := Open(db)
		ctx := t.Context()
		const tenant = "acme"
		d, err := s.Define(ctx, tenant, Database{Path: "Sales/issues", Fields: map[string]string{"done": "boolean", "due": "date", "cost": "number", "name": "text"}, Views: map[string]Fields{"fixed": {"done": true}}, Workflows: map[string]string{"fixed": "Notify the account owner"}})
		if err != nil {
			t.Fatal(err)
		}
		row := Row{Path: d.Path + "/a", Owner: "ada"}
		for _, bad := range []Fields{{"done": "true"}, {"no": true}, {"due": "2026-02-30"}, {"name": 1}, {"cost": false}} {
			row.Values = bad
			if _, err := s.Save(ctx, tenant, "ada", time.Now(), row); !errors.Is(err, ErrInvalid) {
				t.Fatalf("accepted %v: %v", bad, err)
			}
		}
		row.Values = Fields{"done": false}
		created, err := s.Save(ctx, tenant, "ada", time.Now(), row)
		if err != nil || created.Version != 1 || len(created.Actions) != 0 {
			t.Fatalf("created %+v: %v", created, err)
		}
		row.Values["done"] = true
		if _, err := s.Save(ctx, tenant, "ada", time.Now(), row); !errors.Is(err, state.ErrConflict) {
			t.Fatalf("stale update: %v", err)
		}
		row.Version = 1
		for range 2 {
			r, err := Open(db).Save(ctx, tenant, "ada", time.Now(), row)
			if err != nil || r.Version != 2 || r.Actions["fixed"] == "" {
				t.Fatalf("replay %+v: %v", r, err)
			}
		}
		if _, err := s.Get(ctx, "other", row.Path); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("cross-tenant read: %v", err)
		}
		row.Version = 2
		row.Values["cost"] = 2.0
		if r, err := s.Save(ctx, tenant, "ada", time.Now(), row); err != nil || len(r.Actions) != 0 {
			t.Fatalf("duplicate workflow: %v %v", r, err)
		}
		d.Fields["name"] = "boolean"
		if _, err := s.Define(ctx, tenant, d); !errors.Is(err, ErrInvalid) {
			t.Fatalf("changed types: %v", err)
		}
		d.Fields["name"] = "text"
		d.Fields["note"] = "text"
		if _, err := s.Define(ctx, tenant, d); err != nil {
			t.Fatal(err)
		}
		for i := range 110 {
			_, err := s.Save(ctx, tenant, "ada", time.Now(), Row{Path: fmt.Sprintf("%s/b%03d", d.Path, i), Values: Fields{"done": i >= 95}})
			if err != nil {
				t.Fatal(err)
			}
		}
		var paths []string
		after := ""
		for range 5 {
			page, err := s.Find(ctx, tenant, d.Path, "fixed", after, nil)
			if err != nil || len(page.Rows) > PageSize {
				t.Fatalf("find %d: %v", len(page.Rows), err)
			}
			for _, r := range page.Rows {
				paths = append(paths, r.Path)
			}
			after = page.Next
			if after == "" {
				break
			}
		}
		if len(paths) != 16 || after != "" || paths[15] != d.Path+"/b109" {
			t.Fatalf("paging: %v", paths)
		}
	})
}

func TestImpactStopsAtHiddenProjectsAndCycles(t *testing.T) {
	s := Open(nil)
	ctx := t.Context()
	const tenant = "acme"
	var paths []string
	for _, project := range []string{"Sales", "Eng", "Marketing"} {
		d, err := s.Define(ctx, tenant, Database{Path: project + "/work", Fields: map[string]string{"title": "text"}})
		if err != nil {
			t.Fatal(err)
		}
		path := d.Path + "/one"
		_, err = s.Save(ctx, tenant, "ada", time.Now(), Row{Path: path, Values: Fields{"title": "example"}, Owner: project})
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	for i := range 2 {
		if err := s.Link(ctx, tenant, Link{From: paths[i], Relation: "blocks", To: paths[i+1]}, false); err != nil {
			t.Fatal(err)
		}
	}
	impact, err := s.Impact(ctx, tenant, paths[0], func(p string) bool { return p != "Eng" })
	if err != nil || len(impact.Records) != 1 || len(impact.Owners) != 1 || len(impact.Links) != 0 {
		t.Fatalf("private link: %+v %v", impact, err)
	}
	cycle := Link{From: paths[2], Relation: "affects", To: paths[0]}
	for _, remove := range []bool{false, false, true} {
		if err := s.Link(ctx, tenant, cycle, remove); err != nil {
			t.Fatal(err)
		}
		impact, err = s.Impact(ctx, tenant, paths[2], func(string) bool { return true })
		want := 3
		if remove {
			want = 2
		}
		if err != nil || len(impact.Records) != 3 || len(impact.Links) != want || impact.Truncated {
			t.Fatalf("cycle: %+v %v", impact, err)
		}
	}
}

func TestWatchPaginationAndPriorReplays(t *testing.T) {
	ctx := t.Context()
	s := Open(nil)
	d, err := s.Define(ctx, "acme", Database{Path: "Field/accounts", Fields: map[string]string{"name": "text"}})
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.Save(ctx, "acme", "ada", time.Now(), Row{Path: d.Path + "/alpha", Values: Fields{"name": "Alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	w := Watch{Path: row.Path, Event: "change/" + row.Path, Agent: "humagen"}
	for i := range 102 {
		w.Owner = fmt.Sprintf("operator-%03d", i)
		if err := s.Watch(ctx, "acme", w, false); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	if err := s.EachWatch(ctx, "acme", w.Event, func(x Watch) error { seen[x.Owner] = true; return nil }); err != nil || len(seen) != 102 {
		t.Fatalf("subscribers %d: %v", len(seen), err)
	}
	if yes, err := s.Watching(ctx, "acme", w, row.Version); err != nil || yes {
		t.Fatalf("retroactive subscription: %v %v", yes, err)
	}
	if yes, err := s.Watching(ctx, "acme", w, row.Version+1); err != nil || !yes {
		t.Fatalf("new event: %v %v", yes, err)
	}
}
