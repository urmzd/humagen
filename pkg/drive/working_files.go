package drive

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

func workingFilesImportedKey(tree Tree) string { return tree.Key() + "#imported" }

func (s *Store) workingFilesImported(ctx context.Context, tenant string, tree Tree) (bool, error) {
	_, err := s.st.Lookup(ctx, nsTrees, tenant, workingFilesImportedKey(tree))
	if errors.Is(err, state.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// OpenWorkingFiles returns the current working files and records their use.
// An expired tree with no active pins is dropped before it can be reopened.
func (s *Store) OpenWorkingFiles(ctx context.Context, tenant, thread string, expiresBefore time.Time) (Version, error) {
	tree := Files(thread)
	if !expiresBefore.IsZero() {
		if err := s.drop(ctx, tenant, tree, "retention", expiresBefore); err != nil {
			return Version{}, err
		}
	}
	var current Version
	err := state.Retry(func() error {
		h, rev, err := s.head(ctx, tenant, tree)
		if err != nil {
			return err
		}
		current, err = s.version(ctx, tenant, h, h.Version)
		if err != nil || rev == state.Missing {
			return err
		}
		h.Touched = s.now().UTC()
		raw, _ := json.Marshal(h)
		return s.st.Write(ctx, nsTrees, state.PutAt(tenant, headKey(tree), raw, rev))
	})
	return current, err
}

// WorkingCopy is an installed base for one non-replayed command. It holds no
// durable pin, so a process that dies midway leaves no active attempt.
type WorkingCopy struct {
	base       Installed
	generation string
}

// InstallWorkingCopy loads the current files and establishes the generation
// for an empty conversation before other processes can write its first file.
func (s *Store) InstallWorkingCopy(ctx context.Context, tenant, thread string, target Target) (WorkingCopy, error) {
	tree := Files(thread)
	if err := tree.Valid(); err != nil {
		return WorkingCopy{}, err
	}
	var copy WorkingCopy
	if err := state.Retry(func() error {
		h, rev, err := s.head(ctx, tenant, tree)
		if err != nil {
			return err
		}
		v, err := s.version(ctx, tenant, h, h.Version)
		if err != nil {
			return err
		}
		if rev == state.Missing {
			h.Indexed, h.Gen, h.Touched = true, rand.Text(), s.now().UTC()
			if err := s.mark(ctx, tenant, tree); err != nil {
				return err
			}
			raw, _ := json.Marshal(h)
			if err := s.st.Write(ctx, nsTrees, state.Create(tenant, headKey(tree), raw)); err != nil {
				return err
			}
		}
		copy = WorkingCopy{
			base:       Installed{Tenant: tenant, Mount: Mount{Tree: tree, Dir: tree.Mount()}, Version: v.N, Entries: v.Entries},
			generation: h.Gen,
		}
		return nil
	}); err != nil {
		return WorkingCopy{}, err
	}
	return copy, s.install(ctx, copy.base, target, nil)
}

// SaveWorkingCopy publishes a standalone command's changes after diffing its
// instance. A replaced tree rejects the copy, and concurrent edits to paths
// in the same generation are reported to the caller.
func (s *Store) SaveWorkingCopy(ctx context.Context, copy WorkingCopy, target Target) (WorkingOutcome, error) {
	tenant, tree := copy.base.Tenant, copy.base.Mount.Tree
	changes, err := Diff(copy.base, target)
	if err != nil || len(changes) == 0 {
		return WorkingOutcome{}, err
	}
	changes, err = s.upload(ctx, tenant, tree, changes)
	if err != nil {
		return WorkingOutcome{}, err
	}
	var out WorkingOutcome
	r, err := s.mutate(ctx, tenant, tree, func(t treeState) (change, error) {
		if copy.generation != t.head.Gen {
			return change{}, fmt.Errorf("%w: working files were replaced during the command", ErrConflict)
		}
		entries, applied, refused := rebaseWorkingFiles(tree, copy.base.Entries, t.cur, changes)
		out = WorkingOutcome{Applied: applied, Refused: refused}
		return change{entries: entries, meta: Version{Origin: "person command"}}, nil
	})
	if err != nil {
		return WorkingOutcome{}, err
	}
	out.Version = r.version.N
	if r.wrote {
		s.notify(Event{Tenant: tenant, Tree: tree, Version: r.version.N, Origin: r.version.Origin})
	}
	return out, nil
}

// ImportWorkingFiles copies the regular files from the root of an old scratch
// directory into a conversation's working tree. An empty source does not claim
// the import, so a process with an existing local copy can still perform it.
// Once a durable writer or importer starts the tree, old copies cannot change
// it, even after Drop removes the files and history. The caller owns access
// checks and must supply a source that is no longer being written.
func (s *Store) ImportWorkingFiles(ctx context.Context, tenant, thread string, source Target) (bool, error) {
	tree := Files(thread)
	if err := tree.Valid(); err != nil {
		return false, err
	}
	if tenant == "" {
		return false, fmt.Errorf("%w: importing working files requires a tenant", ErrInvalid)
	}
	if imported, err := s.workingFilesImported(ctx, tenant, tree); imported || err != nil {
		return false, err
	}
	changes, err := Diff(Installed{Mount: Mount{Tree: tree, Dir: "."}}, source)
	if err != nil || len(changes) == 0 {
		return false, err
	}
	changes, err = s.upload(ctx, tenant, tree, changes)
	if err != nil {
		return false, err
	}
	r, err := s.mutate(ctx, tenant, tree, func(t treeState) (change, error) {
		if t.head.Version != 0 {
			return change{}, nil
		}
		if imported, err := s.workingFilesImported(ctx, tenant, tree); imported || err != nil {
			return change{}, err
		}
		return change{entries: applyChanges(nil, changes), meta: Version{Origin: "scratch import"}, importingFiles: true}, nil
	})
	if err != nil || !r.wrote {
		return false, err
	}
	s.notify(Event{Tenant: tenant, Tree: tree, Version: r.version.N, Origin: r.version.Origin})
	return true, nil
}

// CopyWorkingFiles starts one conversation's working tree as a copy of
// another's current files. Nothing links the two afterwards: a change in
// either is never seen in the other. It copies nothing, and reports false,
// when there are no files to copy or the tree copied to was written before,
// so a caller that is unsure whether an earlier copy finished may call it
// again. The caller owns access checks.
func (s *Store) CopyWorkingFiles(ctx context.Context, tenant, from, to string) (bool, error) {
	source, tree := Files(from), Files(to)
	if err := source.Valid(); err != nil {
		return false, err
	}
	if err := tree.Valid(); err != nil {
		return false, err
	}
	if tenant == "" || from == to {
		return false, fmt.Errorf("%w: copying working files requires a tenant and two conversations", ErrInvalid)
	}
	h, _, err := s.head(ctx, tenant, source)
	if err != nil {
		return false, err
	}
	cur, err := s.version(ctx, tenant, h, h.Version)
	if err != nil || len(cur.Entries) == 0 {
		return false, err
	}
	// Content is kept once per tenant by its hash, so the new tree names what
	// the other already holds.
	r, err := s.mutate(ctx, tenant, tree, func(t treeState) (change, error) {
		if t.head.Version != 0 {
			return change{}, nil
		}
		if imported, err := s.workingFilesImported(ctx, tenant, tree); imported || err != nil {
			return change{}, err
		}
		return change{entries: slices.Clone(cur.Entries), meta: Version{Origin: "conversation copy"}, importingFiles: true}, nil
	})
	if err != nil || !r.wrote {
		return false, err
	}
	s.notify(Event{Tenant: tenant, Tree: tree, Version: r.version.N, Origin: r.version.Origin})
	return true, nil
}
