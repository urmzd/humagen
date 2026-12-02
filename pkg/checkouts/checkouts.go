// Package checkouts keeps checked-out commits of repositories on this
// host's disk, so a commit is downloaded once and every later run of the
// same tenant copies it from here.
//
// One entry is one (tenant, repository, commit): a directory holding the
// commit's files as plain files and a small record of what it holds. An
// entry is filled once, by the caller's fill function writing through an
// *os.Root, into a directory of its own that is renamed into place only
// when the fill succeeded, so a reader never sees a partial tree. Callers
// asking for an entry being filled wait for that one fill; a waiter whose
// filler gave up fills on its own context.
//
// The whole is bounded by what it takes on disk: each file is charged its
// size rounded up to a block, and every file and directory a block more for
// its inode. A fill in flight is charged Options.Reserve until it ends, at
// most Options.MaxFills run at once, and each tenant holds at most
// Options.TenantBytes. When a fill takes a tenant over its share, that
// tenant's least recently used entries go first; when the whole is over,
// entries of the tenant holding most go first. So one busy tenant cannot
// evict every other tenant's commits. An entry in use is never removed. A
// commit is immutable, so an entry never goes stale.
//
// One process holds a cache directory (ErrLocked for a second), so fills
// and evictions never race across processes.
//
// The cache vouches for nothing. A caller checks that the tenant may read
// the repository, and resolves the commit, before it asks for an entry.
package checkouts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// What the cache charges for what it keeps.
const (
	// BlockBytes is the block a file's size is rounded up to.
	BlockBytes = 4096
	// EntryBytes is charged for each file and directory, for its inode.
	EntryBytes = 4096
)

// Defaults of a cache whose Options leave a field zero.
const (
	DefaultMaxBytes = 4 << 30
	DefaultMaxFills = 4
)

var (
	// ErrLocked reports a cache directory another process holds.
	ErrLocked = errors.New("checkouts: another process holds this cache directory")
	// ErrTooLarge reports a filled entry larger than a tenant's share.
	ErrTooLarge = errors.New("checkouts: the commit is larger than a tenant's share of the cache")
)

const (
	treeDir   = "tree"
	metaFile  = "meta.json"
	tmpPrefix = "tmp-"
	lockFile  = ".lock"
)

// Options bound a cache. A zero field takes its default.
type Options struct {
	// MaxBytes bounds everything kept, as charged. Zero is
	// DefaultMaxBytes.
	MaxBytes int64
	// TenantBytes bounds one tenant's entries. Zero is a quarter of
	// MaxBytes.
	TenantBytes int64
	// Reserve is what a fill in flight is charged until it ends: the most
	// a caller's fill may write. Zero charges nothing.
	Reserve int64
	// MaxFills is how many fills run at once. Zero is DefaultMaxFills.
	MaxFills int
}

func (o Options) withDefaults() Options {
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.TenantBytes <= 0 {
		o.TenantBytes = o.MaxBytes / 4
	}
	if o.MaxFills <= 0 {
		o.MaxFills = DefaultMaxFills
	}
	return o
}

// Key names one entry. Repo is "owner/name" and Commit a full SHA; both are
// matched without case.
type Key struct {
	Tenant, Repo, Commit string
}

func (k Key) id() string {
	h := sha256.Sum256([]byte(k.Tenant + "\x00" + strings.ToLower(k.Repo) + "\x00" + strings.ToLower(k.Commit)))
	return hex.EncodeToString(h[:])
}

// Meta is what an entry holds. Files, Bytes and Skipped are as its fill
// reported them; Tenant and Charged are the cache's own.
type Meta struct {
	Tenant  string    `json:"tenant"`
	Repo    string    `json:"repo"`
	Commit  string    `json:"commit"`
	Files   int       `json:"files"`
	Bytes   int64     `json:"bytes"`
	Skipped []string  `json:"skipped,omitempty"`
	Charged int64     `json:"charged"`
	At      time.Time `json:"at"`
}

// Fill writes one commit's files into root and says what it wrote. It must
// write regular files and directories only.
type Fill func(ctx context.Context, root *os.Root) (Meta, error)

// Cache is checked-out commits in one directory, held by one process. It is
// safe for concurrent use.
type Cache struct {
	dir  string
	opts Options
	now  func() time.Time
	lock *os.File
	sem  chan struct{}

	mu       sync.Mutex
	filling  map[string]*filling
	inUse    map[string]int
	reserved map[string]int64 // by tenant, for fills in flight
}

type filling struct {
	done chan struct{}
	err  error
	// gaveUp says the filler's own caller was done when the fill ended,
	// so its failure is no answer for a waiter whose caller is not.
	gaveUp bool
}

// Open returns the cache in dir, made if missing, and holds it until
// Close. Leftovers of fills a stopped process never finished are removed.
func Open(dir string, o Options) (*Cache, error) {
	if dir == "" {
		return nil, errors.New("checkouts: a cache needs a directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("checkouts: %w", err)
	}
	lock, err := lockDir(filepath.Join(dir, lockFile))
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		_ = unlockDir(lock)
		return nil, fmt.Errorf("checkouts: %w", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	o = o.withDefaults()
	return &Cache{
		dir: dir, opts: o, now: time.Now, lock: lock, sem: make(chan struct{}, o.MaxFills),
		filling: map[string]*filling{}, inUse: map[string]int{}, reserved: map[string]int64{},
	}, nil
}

// Close lets another process open the directory. Entries still held stay
// readable until they are closed.
func (c *Cache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lock == nil {
		return nil
	}
	err := unlockDir(c.lock)
	c.lock = nil
	return err
}

// Entry is one cached commit, held in use until Close. Its files are not
// removed while it is held.
type Entry struct {
	Meta Meta
	// Cached says the entry was on disk before this Get.
	Cached bool

	root    *os.Root
	release func()
	once    sync.Once
}

// FS reads the entry's files. Nothing in it is a link: a fill writes plain
// files only, and os.Root refuses a path that leaves the tree.
func (e *Entry) FS() fs.FS { return e.root.FS() }

// Close ends the hold. It is safe to call more than once.
func (e *Entry) Close() error {
	var err error
	e.once.Do(func() {
		err = e.root.Close()
		e.release()
	})
	return err
}

// Get returns the entry for k, filling it with fill when it is not on disk.
// A fill that fails leaves nothing behind, and the next Get fills again. A
// fill that failed while its caller's context was done is filled again by
// a waiter whose own context is live; a fill that failed on its own (its
// timeout included) fails every waiter.
func (c *Cache) Get(ctx context.Context, k Key, fill Fill) (*Entry, error) {
	id := k.id()
	for {
		if e, err := c.open(id); err == nil {
			e.Cached = true
			return e, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		c.mu.Lock()
		if f, ok := c.filling[id]; ok {
			c.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if f.err != nil {
				if f.gaveUp && ctx.Err() == nil {
					continue
				}
				return nil, f.err
			}
			continue
		}
		f := &filling{done: make(chan struct{})}
		c.filling[id] = f
		c.mu.Unlock()

		f.err = c.fill(ctx, id, k, fill)
		f.gaveUp = f.err != nil && ctx.Err() != nil

		c.mu.Lock()
		delete(c.filling, id)
		c.mu.Unlock()
		close(f.done)
		if f.err != nil {
			return nil, f.err
		}
		e, err := c.open(id)
		if err != nil {
			return nil, err
		}
		c.evict(k.Tenant)
		return e, nil
	}
}

// Usage is what the cache holds, as charged, and what its fills in flight
// reserve.
func (c *Cache) Usage() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var total int64
	for _, h := range c.scan() {
		total += h.charged
	}
	for _, r := range c.reserved {
		total += r
	}
	return total
}

// TenantUsage is what one tenant's entries hold, as charged, and what its
// fills in flight reserve.
func (c *Cache) TenantUsage(tenant string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	total := c.reserved[tenant]
	for _, h := range c.scan() {
		if h.tenant == tenant {
			total += h.charged
		}
	}
	return total
}

// open holds the entry id on disk, if it is there.
func (c *Cache) open(id string) (*Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := filepath.Join(c.dir, id)
	raw, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(raw, &m); err != nil {
		// A record that cannot be read is an entry that is not there.
		_ = os.RemoveAll(dir)
		return nil, fs.ErrNotExist
	}
	root, err := os.OpenRoot(filepath.Join(dir, treeDir))
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fs.ErrNotExist
	}
	now := c.now()
	_ = os.Chtimes(filepath.Join(dir, metaFile), now, now)
	c.inUse[id]++
	return &Entry{Meta: m, root: root, release: func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.inUse[id]--; c.inUse[id] <= 0 {
			delete(c.inUse, id)
		}
	}}, nil
}

// fill writes the entry id in a directory of its own, under one of the
// cache's fill slots and its reserve, and renames it into place.
func (c *Cache) fill(ctx context.Context, id string, k Key, fill Fill) error {
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.sem }()

	c.mu.Lock()
	c.reserved[k.Tenant] += c.opts.Reserve
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.reserved[k.Tenant] -= c.opts.Reserve; c.reserved[k.Tenant] <= 0 {
			delete(c.reserved, k.Tenant)
		}
		c.mu.Unlock()
	}()
	// Room for the reserve is made before the fill writes.
	c.evict(k.Tenant)

	tmp, err := os.MkdirTemp(c.dir, tmpPrefix)
	if err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	tree := filepath.Join(tmp, treeDir)
	if err := os.Mkdir(tree, 0o700); err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	m, err := fill(ctx, root)
	if err != nil {
		_ = root.Close()
		return err
	}
	charged, err := charge(root.FS())
	_ = root.Close()
	if err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	if charged > c.opts.TenantBytes {
		return fmt.Errorf("%w: it takes %d bytes, a share is %d", ErrTooLarge, charged, c.opts.TenantBytes)
	}
	m.Tenant, m.Repo, m.Commit, m.Charged = k.Tenant, k.Repo, strings.ToLower(k.Commit), charged
	if m.At.IsZero() {
		m.At = c.now()
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, metaFile), raw, 0o600); err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(c.dir, id)); err != nil {
		return fmt.Errorf("checkouts: %w", err)
	}
	ok = true
	return nil
}

// charge is what a tree takes on disk: each file rounded up to a block,
// and a block more for every file and directory.
func charge(tree fs.FS) (int64, error) {
	var total int64
	err := fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		total += EntryBytes
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += (info.Size() + BlockBytes - 1) / BlockBytes * BlockBytes
		}
		return nil
	})
	return total, err
}

// held is one entry on disk, as eviction sees it.
type held struct {
	id      string
	tenant  string
	charged int64
	used    time.Time
}

// scan lists the entries on disk. c.mu is held.
func (c *Cache) scan() []held {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return nil
	}
	var all []held
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), tmpPrefix) {
			continue
		}
		path := filepath.Join(c.dir, e.Name(), metaFile)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(path)
		var m Meta
		if err != nil || json.Unmarshal(raw, &m) != nil {
			continue
		}
		all = append(all, held{id: e.Name(), tenant: m.Tenant, charged: m.Charged, used: info.ModTime()})
	}
	slices.SortFunc(all, func(a, b held) int { return a.used.Compare(b.used) })
	return all
}

// evict brings tenant within its share, then the whole within its bound,
// removing entries not in use, least recently used first. Past the bound
// the tenant holding most gives first.
func (c *Cache) evict(tenant string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := c.scan()
	byTenant := map[string]int64{}
	var total int64
	for _, h := range all {
		byTenant[h.tenant] += h.charged
		total += h.charged
	}
	for t, r := range c.reserved {
		byTenant[t] += r
		total += r
	}
	removed := map[string]bool{}
	remove := func(h held) bool {
		if removed[h.id] || c.inUse[h.id] > 0 || os.RemoveAll(filepath.Join(c.dir, h.id)) != nil {
			return false
		}
		removed[h.id] = true
		byTenant[h.tenant] -= h.charged
		total -= h.charged
		return true
	}
	for _, h := range all {
		if byTenant[tenant] <= c.opts.TenantBytes {
			break
		}
		if h.tenant == tenant {
			remove(h)
		}
	}
	for total > c.opts.MaxBytes {
		tenants := make([]string, 0, len(byTenant))
		for t := range byTenant {
			tenants = append(tenants, t)
		}
		slices.SortFunc(tenants, func(a, b string) int {
			if byTenant[a] != byTenant[b] {
				if byTenant[a] > byTenant[b] {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		progressed := false
		for _, t := range tenants {
			for _, h := range all {
				if h.tenant == t && remove(h) {
					progressed = true
					break
				}
			}
			if progressed {
				break
			}
		}
		if !progressed {
			return
		}
	}
}
