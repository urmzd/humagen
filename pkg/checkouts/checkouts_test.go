package checkouts_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{})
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
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{})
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
	c, err := checkouts.Open(dir, checkouts.Options{})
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
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != ".lock" {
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
	c, err := checkouts.Open(dir, checkouts.Options{MaxBytes: 5 * checkouts.BlockBytes, TenantBytes: 5 * checkouts.BlockBytes})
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
	if _, err := checkouts.Open(dir, checkouts.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tmp-123")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an unfinished fill was kept")
	}
}

// An entry is charged what it takes on disk: each file rounded up to a
// block, and a block for each file and directory, so many tiny files cost
// what they really use.
func TestAnEntryIsChargedItsBlocksAndEntries(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{MaxBytes: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	files := map[string]string{}
	for i := range 10 {
		files[fmt.Sprintf("d/f%d", i)] = "x"
	}
	e, err := c.Get(context.Background(), checkouts.Key{Tenant: "t", Repo: "o/r", Commit: sha}, write(files))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	// 10 files of one block each, and 11 entries (10 files and d).
	if want := int64(10*checkouts.BlockBytes + 11*checkouts.EntryBytes); e.Meta.Charged != want {
		t.Fatalf("charged %d, want %d", e.Meta.Charged, want)
	}
}

// A fill in flight counts against the cache at what its caller may write,
// so fills started side by side cannot together pass the bound.
func TestAFillInFlightIsCounted(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{MaxBytes: 1 << 30, Reserve: 5 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		e, err := c.Get(context.Background(), checkouts.Key{Tenant: "t", Repo: "o/r", Commit: sha}, func(ctx context.Context, root *os.Root) (checkouts.Meta, error) {
			close(started)
			<-release
			return write(map[string]string{"f": "x"})(ctx, root)
		})
		if err == nil {
			_ = e.Close()
		}
	}()
	<-started
	if got := c.Usage(); got < 5<<20 {
		t.Fatalf("usage while a fill runs = %d, want its reserve counted", got)
	}
	close(release)
	<-finished // the fill ends before the test's directory is removed
}

// At most MaxFills fills run at once; the next waits for one to end.
func TestFillsAreCapped(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{MaxFills: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		e, err := c.Get(context.Background(), checkouts.Key{Tenant: "t", Repo: "o/r", Commit: sha}, func(ctx context.Context, root *os.Root) (checkouts.Meta, error) {
			close(started)
			<-release
			return write(map[string]string{"f": "x"})(ctx, root)
		})
		if err == nil {
			_ = e.Close()
		}
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var second atomic.Bool
	_, err = c.Get(ctx, checkouts.Key{Tenant: "t", Repo: "o/other", Commit: sha}, func(ctx context.Context, root *os.Root) (checkouts.Meta, error) {
		second.Store(true)
		return write(map[string]string{"f": "x"})(ctx, root)
	})
	if second.Load() || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second fill ran beside the first: ran %v, err %v", second.Load(), err)
	}
	close(release)
	<-finished // the fill ends before the test's directory is removed
}

// One tenant filling the cache evicts its own commits, never all of
// another's: each tenant keeps a fair share.
func TestOneTenantCannotEvictTheOthers(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{MaxBytes: 64 * checkouts.BlockBytes, TenantBytes: 16 * checkouts.BlockBytes})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	one := func(tenant, commit string) *checkouts.Entry {
		t.Helper()
		e, err := c.Get(context.Background(), checkouts.Key{Tenant: tenant, Repo: "o/r", Commit: commit}, write(map[string]string{"f": strings.Repeat("x", 3*checkouts.BlockBytes)}))
		if err != nil {
			t.Fatal(err)
		}
		_ = e.Close()
		return e
	}
	one("quiet", strings.Repeat("a", 40))
	for i := range 40 {
		one("loud", fmt.Sprintf("%040x", i+1))
	}
	if again := one("quiet", strings.Repeat("a", 40)); !again.Cached {
		t.Fatal("one tenant's fills evicted another's only commit")
	}
	if got := c.TenantUsage("loud"); got > 16*checkouts.BlockBytes {
		t.Fatalf("loud holds %d, over its share", got)
	}
}

// A waiter on a fill whose caller gave up fills on its own context instead
// of failing with the other caller's cancellation.
func TestAWaiterRefillsOnItsOwnContext(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	k := checkouts.Key{Tenant: "t", Repo: "o/r", Commit: sha}
	first, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := c.Get(first, k, func(ctx context.Context, _ *os.Root) (checkouts.Meta, error) {
			close(started)
			<-ctx.Done()
			return checkouts.Meta{}, ctx.Err()
		})
		done <- err
	}()
	<-started
	waiter := make(chan error, 1)
	go func() {
		e, err := c.Get(context.Background(), k, write(map[string]string{"f": "x"}))
		if err == nil {
			_ = e.Close()
		}
		waiter <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("first = %v", err)
	}
	if err := <-waiter; err != nil {
		t.Fatalf("the waiter inherited the first caller's cancellation: %v", err)
	}
}

// One process holds a cache directory; a second is refused until the first
// closes it.
func TestOneProcessHoldsACacheDirectory(t *testing.T) {
	dir := t.TempDir()
	a, err := checkouts.Open(dir, checkouts.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := checkouts.Open(dir, checkouts.Options{}); !errors.Is(err, checkouts.ErrLocked) {
		t.Fatalf("a second open = %v, want locked", err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := checkouts.Open(dir, checkouts.Options{})
	if err != nil {
		t.Fatalf("open after close = %v", err)
	}
	_ = b.Close()
}

// A fill that fails on its own timeout, while its caller still waits, is a
// failure for every waiter too: only a filler whose caller gave up hands
// the fill to a waiter.
func TestAFillsOwnTimeoutIsNotRetriedByWaiters(t *testing.T) {
	c, err := checkouts.Open(t.TempDir(), checkouts.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	k := checkouts.Key{Tenant: "t", Repo: "o/r", Commit: sha}
	started, release := make(chan struct{}), make(chan struct{})
	var fills atomic.Int32
	timedOut := func(context.Context, *os.Root) (checkouts.Meta, error) {
		if fills.Add(1) == 1 {
			close(started)
			<-release
		}
		return checkouts.Meta{}, fmt.Errorf("download: %w", context.DeadlineExceeded)
	}
	first := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), k, timedOut)
		first <- err
	}()
	<-started
	waiter := make(chan error, 1)
	go func() {
		_, err := c.Get(context.Background(), k, timedOut)
		waiter <- err
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	if err := <-first; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first = %v", err)
	}
	if err := <-waiter; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter = %v", err)
	}
	if n := fills.Load(); n != 1 {
		t.Fatalf("the fill ran %d times; a waiter refilled after the fill's own timeout", n)
	}
}
