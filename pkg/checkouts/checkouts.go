// Package checkouts keeps checked-out commits of repositories on this
// host's disk, so a commit is downloaded once and every later run of the
// same tenant copies it from here.
//
// One entry is one (tenant, repository, commit): a directory holding the
// commit's files as plain files and a small record of what it holds. An
// entry is filled once, by the caller's fill function writing through an
// *os.Root, into a directory of its own that is renamed into place only
// when the fill succeeded, so a reader never sees a partial tree. Callers
// asking for an entry being filled wait for that one fill.
//
// The whole is bounded in bytes: when a new entry takes it over, the
// entries used least recently and not in use are removed. A commit is
// immutable, so an entry never goes stale; it is only ever removed.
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

// DefaultMaxBytes bounds a cache whose Open names no bound.
const DefaultMaxBytes = 4 << 30

const (
	treeDir   = "tree"
	metaFile  = "meta.json"
	tmpPrefix = "tmp-"
)

// Key names one entry. Repo is "owner/name" and Commit a full SHA; both are
// matched without case.
type Key struct {
	Tenant, Repo, Commit string
}

func (k Key) id() string {
	h := sha256.Sum256([]byte(k.Tenant + "\x00" + strings.ToLower(k.Repo) + "\x00" + strings.ToLower(k.Commit)))
	return hex.EncodeToString(h[:])
}

// Meta is what an entry holds, as its fill reported it.
type Meta struct {
	Repo    string    `json:"repo"`
	Commit  string    `json:"commit"`
	Files   int       `json:"files"`
	Bytes   int64     `json:"bytes"`
	Skipped []string  `json:"skipped,omitempty"`
	At      time.Time `json:"at"`
}

// Fill writes one commit's files into root and says what it wrote. It must
// write regular files and directories only.
type Fill func(ctx context.Context, root *os.Root) (Meta, error)

// Cache is checked-out commits in one directory. It is safe for concurrent
// use within one process; two processes keep two directories.
type Cache struct {
	dir string
	max int64
	now func() time.Time

	mu      sync.Mutex
	filling map[string]*filling
	inUse   map[string]int
}

type filling struct {
	done chan struct{}
	err  error
}

// Open returns the cache in dir, made if missing. Leftovers of fills a
// stopped process never finished are removed. maxBytes zero or less is
// DefaultMaxBytes.
func Open(dir string, maxBytes int64) (*Cache, error) {
	if dir == "" {
		return nil, errors.New("checkouts: a cache needs a directory")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("checkouts: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("checkouts: %w", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return &Cache{dir: dir, max: maxBytes, now: time.Now, filling: map[string]*filling{}, inUse: map[string]int{}}, nil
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
// A fill that fails leaves nothing behind, and the next Get fills again.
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
				return nil, f.err
			}
			continue
		}
		f := &filling{done: make(chan struct{})}
		c.filling[id] = f
		c.mu.Unlock()

		f.err = c.fill(ctx, id, k, fill)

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
		c.evict()
		return e, nil
	}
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

// fill writes the entry id in a directory of its own and renames it into
// place.
func (c *Cache) fill(ctx context.Context, id string, k Key, fill Fill) error {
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
	_ = root.Close()
	if err != nil {
		return err
	}
	m.Repo, m.Commit = k.Repo, strings.ToLower(k.Commit)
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

// evict removes the entries used least recently, and not in use, until the
// whole is within its bound.
func (c *Cache) evict() {
	c.mu.Lock()
	defer c.mu.Unlock()
	type held struct {
		id    string
		bytes int64
		used  time.Time
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	var all []held
	var total int64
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
		all = append(all, held{id: e.Name(), bytes: m.Bytes, used: info.ModTime()})
		total += m.Bytes
	}
	slices.SortFunc(all, func(a, b held) int { return a.used.Compare(b.used) })
	for _, h := range all {
		if total <= c.max {
			return
		}
		if c.inUse[h.id] > 0 {
			continue
		}
		if os.RemoveAll(filepath.Join(c.dir, h.id)) == nil {
			total -= h.bytes
		}
	}
}
