package drive

import (
	"context"
	"encoding/json"
	"fmt"
)

type workingCopyRecord struct {
	Base       Installed `json:"base"`
	Generation string    `json:"generation"`
}

// MarshalJSON keeps a copy for another process to save.
func (c WorkingCopy) MarshalJSON() ([]byte, error) {
	return json.Marshal(workingCopyRecord{Base: c.base, Generation: c.generation})
}

// UnmarshalJSON reads what MarshalJSON wrote.
func (c *WorkingCopy) UnmarshalJSON(b []byte) error {
	var r workingCopyRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	c.base, c.generation = r.Base, r.Generation
	return nil
}

// CaptureWorkingCopy takes what target holds now as the base of a copy, so
// that SaveWorkingCopy later saves only what changed after this. Whoever
// owns the files as they are now publishes them.
func (s *Store) CaptureWorkingCopy(ctx context.Context, tenant, thread string, target Target) (WorkingCopy, error) {
	tree := Files(thread)
	if err := tree.Valid(); err != nil {
		return WorkingCopy{}, err
	}
	h, _, err := s.head(ctx, tenant, tree)
	if err != nil {
		return WorkingCopy{}, err
	}
	if h.Gen == "" {
		return WorkingCopy{}, fmt.Errorf("%w: the conversation's files were never opened", ErrInvalid)
	}
	base := Installed{Tenant: tenant, Mount: Mount{Tree: tree, Dir: tree.Mount()}, Version: h.Version}
	changes, err := Diff(base, target)
	if err != nil {
		return WorkingCopy{}, err
	}
	if len(changes) > 0 {
		if changes, err = s.upload(ctx, tenant, tree, changes); err != nil {
			return WorkingCopy{}, err
		}
	}
	base.Entries = applyChanges(nil, changes)
	return WorkingCopy{base: base, generation: h.Gen}, nil
}
