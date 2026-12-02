package runs

import (
	"slices"
	"strings"
)

// Bounds on what a run's repository record keeps.
const (
	// MaxRepoCheckouts is the most repositories one run's record names: a
	// session chooses at most this many.
	MaxRepoCheckouts = 10
	// MaxRepoSkipped is the most skipped paths one checkout's record names.
	MaxRepoSkipped = 16
)

// What became of one repository a run's session works on.
const (
	// RepoCheckedOut: the commit is in the instance, read only.
	RepoCheckedOut = "checked_out"
	// RepoFailed: it could not be checked out; Reason says why. The run went
	// on without it.
	RepoFailed = "failed"
	// RepoRefused: no client of the workspace may read it for this run.
	RepoRefused = "refused"
)

// RepoCheckout is one repository a run's instance was given (or not): its
// name, the ref asked for and the commit it named, where it is, and how
// much it held. Commit is kept once known, so a retried attempt checks out
// the same commit.
type RepoCheckout struct {
	Repo   string `json:"repo"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Files  int    `json:"files,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	// Cached says the commit's files were already on this host.
	Cached  bool     `json:"cached,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// RecordRepos keeps what became of a run's repositories, one record per
// repository, the latest replacing an earlier one. A run with no record is
// skipped.
func (x *Index) RecordRepos(tenant, runID string, checkouts []RepoCheckout) error {
	if len(checkouts) == 0 {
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
		next := slices.Clone(r.Repos)
		for _, c := range checkouts {
			c.Reason = clipSandbox(c.Reason)
			if len(c.Skipped) > MaxRepoSkipped {
				c.Skipped = c.Skipped[:MaxRepoSkipped]
			}
			c.Skipped = slices.Clone(c.Skipped)
			i := slices.IndexFunc(next, func(o RepoCheckout) bool { return strings.EqualFold(o.Repo, c.Repo) })
			if i >= 0 {
				next[i] = c
				continue
			}
			if len(next) < MaxRepoCheckouts {
				next = append(next, c)
			}
		}
		r.Repos = next
		t.touch(r)
		return nil
	})
}
