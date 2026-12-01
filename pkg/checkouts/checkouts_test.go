package checkouts_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/urmzd/humagen/pkg/checkouts"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func write(files map[string]string) checkouts.Fill {
	return func(_ context.Context, root *os.Root) (checkouts.Meta, error) {
		var m checkouts.Meta
		for name, body := range files {
			if dir := filepath.Dir(name); dir != "." {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return m, err
				}
			}
			if err := root.WriteFile(name, []byte(body), 0o644); err != nil {
				return m, err
			}
			m.Files++
			m.Bytes += int64(len(body))
		}
		return m, nil
	}
}

func TestAnEntryIsFilledOnceAndReadAfter(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var fills atomic.Int32
	fill := func(ctx context.Context, root *os.Root) (checkouts.Meta, error) {
		fills.Add(1)
		return write(map[string]string{"src/main.go": "package main\n"})(ctx, root)
	}
	k := checkouts.Key{Tenant: "acme", Repo: "acme/web", Commit: sha}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			e, err := c.Get(context.Background(), k, fill)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = e.Close() }()
			b, err := fs.ReadFile(e.FS(), "src/main.go")
			if err != nil || string(b) != "package main\n" {
				t.Errorf("read = %q, %v", b, err)
			}
		})
	}
	wg.Wait()
	if fills.Load() != 1 {
		t.Fatalf("filled %d times", fills.Load())
	}
	e, err := c.Get(context.Background(), k, fill)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	if !e.Cached || e.Meta.Files != 1 || e.Meta.Repo != "acme/web" || e.Meta.Commit != sha {
		t.Fatalf("entry = %+v", e)
	}
}

// One tenant's checkout is never another's: the key names the tenant.
func TestTenantsHaveEntriesOfTheirOwn(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Get(context.Background(), checkouts.Key{Tenant: "a", Repo: "acme/web", Commit: sha}, write(map[string]string{"x": "a"}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := c.Get(context.Background(), checkouts.Key{Tenant: "b", Repo: "acme/web", Commit: sha}, write(map[string]string{"x": "b"}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if b.Cached {
		t.Fatal("tenant b read tenant a's entry")
	}
}

func TestAFailedFillLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	c, err := checkouts.Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	k := checkouts.Key{Tenant: "acme", Repo: "acme/web", Commit: sha}
	boom := errors.New("over its bounds")
	_, err = c.Get(context.Background(), k, func(ctx context.Context, root *os.Root) (checkouts.Meta, error) {
		_, _ = write(map[string]string{"half": "written"})(ctx, root)
		return checkouts.Meta{}, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a failed fill left %v", entries)
	}
	e, err := c.Get(context.Background(), k, write(map[string]string{"whole": "tree"}))
	if err != nil || e.Cached {
		t.Fatalf("the next Get did not fill again: %+v %v", e, err)
	}
	_ = e.Close()
}

func TestTheLeastRecentlyUsedEntryIsRemovedPastTheBound(t *testing.T) {
	dir := t.TempDir()
	c, err := checkouts.Open(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	get := func(commit string) *checkouts.Entry {
		e, err := c.Get(context.Background(), checkouts.Key{Tenant: "t", Repo: "o/r", Commit: commit}, write(map[string]string{"f": "123456"}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	held := get(strings.Repeat("a", 40))
	_ = get(strings.Repeat("b", 40)).Close()
	// a is held, so b goes when c takes the cache past 10 bytes.
	_ = get(strings.Repeat("c", 40)).Close()
	if again := get(strings.Repeat("b", 40)); again.Cached {
		t.Fatal("b was kept past the bound")
	} else {
		_ = again.Close()
	}
	if b, err := fs.ReadFile(held.FS(), "f"); err != nil || string(b) != "123456" {
		t.Fatalf("an entry in use was removed: %q %v", b, err)
	}
	_ = held.Close()
}

func TestOpenRemovesUnfinishedFills(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tmp-123", "tree"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := checkouts.Open(dir, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tmp-123")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an unfinished fill was kept")
	}
}
