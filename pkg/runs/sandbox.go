package runs

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/state"
)

// Bounds on what a run's sandbox record keeps.
const (
	// MaxSandboxFiles is the most files one run's record names. Past it,
	// More counts the rest.
	MaxSandboxFiles = 64
	// MaxSandboxConflicts is the most copyback refusals one run's record keeps.
	MaxSandboxConflicts = 16
	maxSandboxText      = 512
)

// SandboxFile is a file a run wrote or removed in its conversation's files.
type SandboxFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Revision is the sha256 of the content the run left, empty when it
	// removed the file.
	Revision string `json:"revision,omitempty"`
	Removed  bool   `json:"removed,omitempty"`
}

// Sandbox is what a run did in its own sandbox (RFC 0004): the files it
// left in its conversation's files when its instance was released, or, in an
// unisolated deployment, the files its tools wrote there directly. Conflicts
// are the changes copyback refused because a person or another run changed
// the same file after this run loaded it.
type Sandbox struct {
	Isolated  bool          `json:"isolated"`
	Files     []SandboxFile `json:"files"`
	More      int           `json:"more,omitempty"`
	Conflicts []string      `json:"conflicts,omitempty"`
}

func clipSandbox(s string) string {
	if len(s) <= maxSandboxText {
		return s
	}
	s = s[:maxSandboxText]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// merged folds files and conflicts into a copy of s, the latest write of a
// path replacing an earlier one, within the record's bounds.
func (s *Sandbox) merged(isolated bool, files []SandboxFile, conflicts []string) Sandbox {
	out := Sandbox{Isolated: isolated, Files: []SandboxFile{}}
	if s != nil {
		out.Isolated = s.Isolated || isolated
		out.Files = slices.Clone(s.Files)
		out.More = s.More
		out.Conflicts = slices.Clone(s.Conflicts)
	}
	for _, f := range files {
		f.Path = clipSandbox(f.Path)
		if f.Removed {
			f.Revision, f.Size = "", 0
		}
		if i := slices.IndexFunc(out.Files, func(g SandboxFile) bool { return g.Path == f.Path }); i >= 0 {
			out.Files[i] = f
			continue
		}
		if len(out.Files) >= MaxSandboxFiles {
			out.More++
			continue
		}
		out.Files = append(out.Files, f)
	}
	for _, c := range conflicts {
		if len(out.Conflicts) >= MaxSandboxConflicts {
			break
		}
		out.Conflicts = append(out.Conflicts, clipSandbox(c))
	}
	return out
}

// RecordSandbox keeps what a run wrote and removed in its sandbox, and what
// copyback refused. It is recorded after the run ended too: an instance is
// released once the turn is over. A run with no record is skipped.
func (x *Index) RecordSandbox(tenant, runID string, isolated bool, files []SandboxFile, conflicts []string) error {
	return x.RecordSandboxActivity(tenant, runID, "", isolated, files, conflicts)
}

// RecordSandboxActivity projects a recorded activity's file publication once.
// An empty activity records a write from outside the durable file lifecycle.
func (x *Index) RecordSandboxActivity(tenant, runID, activity string, isolated bool, files []SandboxFile, conflicts []string) error {
	if len(files) == 0 && len(conflicts) == 0 {
		return nil
	}
	return x.do(tenant, func(t *txn) error {
		r, err := t.run(runID)
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNotFound
		}
		if activity != "" {
			if slices.Contains(r.sandboxActivities, activity) {
				return nil
			}
			r.sandboxActivities = append(slices.Clone(r.sandboxActivities), activity)
		}
		next := r.Sandbox.merged(isolated, files, conflicts)
		r.Sandbox = &next
		t.touch(r)
		return nil
	})
}

// SandboxRuns returns the newest runs in a conversation's call trees.
// A child can start after a later turn. Keep the newest results across
// pages instead of stopping after the first large tree.
func (x *Index) SandboxRuns(ctx context.Context, tenant, thread string, limit int) ([]Run, error) {
	if limit <= 0 {
		return nil, nil
	}
	var latest []*Run
	seen := map[string]bool{}
	pages := func(prefix string, visit func([]*Run) error) error {
		q := state.Query{Prefix: prefix, Desc: true, Limit: state.MaxList}
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			recs, next, err := x.page(tenant, q)
			if err != nil {
				return err
			}
			seqs := make([]int64, len(recs))
			for i, r := range recs {
				seqs[i] = seqOf(r.Key)
			}
			rows, err := x.all(tenant, seqs)
			if err != nil {
				return err
			}
			if err := visit(rows); err != nil {
				return err
			}
			if next == "" {
				return nil
			}
			q.After = next
		}
	}
	err := pages(turnPrefix(thread), func(turns []*Run) error {
		for _, turn := range turns {
			if seen[turn.Root] {
				continue
			}
			seen[turn.Root] = true
			err := pages(treePrefix(turn.Root), func(tree []*Run) error {
				latest = append(latest, tree...)
				slices.SortStableFunc(latest, func(a, b *Run) int { return b.CreatedAt.Compare(a.CreatedAt) })
				if len(latest) > limit {
					clear(latest[limit:])
					latest = latest[:limit]
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]Run, len(latest))
	for i, r := range latest {
		out[i] = citationSnapshot(r)
	}
	return out, nil
}
