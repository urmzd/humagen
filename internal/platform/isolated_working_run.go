package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen/pkg/drive"
)

const (
	workingSnapshotTimeout = time.Minute
	shellSnapshotInterval  = 5 * time.Second
)

// isolatedWorkingFiles follows a single attempt across its leases. All file
// and shell tool operations share the tools lock, including their snapshots.
type isolatedWorkingFiles struct {
	store    *drive.Store
	activity drive.WorkingActivity
	tools    chan struct{}
	// Guarded by the tool lock.
	recovered    bool
	lastSnapshot time.Time

	mu          sync.Mutex
	loaded      bool
	loadErr     error
	saveAttempt bool
	saveErr     error
}

func newIsolatedWorkingFiles(store *drive.Store, activity drive.WorkingActivity) *isolatedWorkingFiles {
	return &isolatedWorkingFiles{store: store, activity: activity, tools: make(chan struct{}, 1)}
}

func (f *isolatedWorkingFiles) lock(ctx context.Context) (func(), error) {
	select {
	case f.tools <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-f.tools
			return nil, err
		}
		return func() { <-f.tools }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *isolatedWorkingFiles) Load(ctx context.Context, inst isolation.Instance) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	loadCtx, cancel := context.WithTimeout(ctx, workingSnapshotTimeout)
	defer cancel()
	target := isolatedWorkingTarget{ctx: loadCtx, inst: inst}
	if f.loaded {
		f.loadErr = f.store.RestoreWorkingCheckpoint(loadCtx, f.activity, target)
	} else {
		f.loadErr = f.store.InstallWorkingActivity(loadCtx, f.activity, target)
	}
	if f.loadErr == nil {
		f.loaded = true
	}
	return f.loadErr
}

func (f *isolatedWorkingFiles) Save(ctx context.Context, inst isolation.Instance) (err error) {
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.saveAttempt, f.saveErr = true, err
	}()
	snapshotCtx, cancel := context.WithTimeout(ctx, workingSnapshotTimeout)
	defer cancel()
	unlock, err := f.lock(snapshotCtx)
	if err != nil {
		return err
	}
	defer unlock()
	err = probeWorkingInstance(snapshotCtx, inst)
	if err == nil {
		target := isolatedWorkingTarget{ctx: snapshotCtx, inst: inst}
		if f.recovered {
			err = f.store.StageRecoveredWorkingActivity(snapshotCtx, f.activity, target)
		} else {
			err = f.store.StageWorkingActivity(snapshotCtx, f.activity, target)
		}
	}
	if errors.Is(err, isolate.ErrInstanceDied) {
		err = f.store.StageWorkingCheckpoint(snapshotCtx, f.activity)
	}
	return err
}

// stageResult lets the host runtime fail the activity when the sandbox logs
// a release error. If a turn never needed an instance, record an empty stage.
func (f *isolatedWorkingFiles) stageResult(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveAttempt {
		return f.saveErr
	}
	if f.loadErr != nil {
		return f.loadErr
	}
	if f.loaded {
		return fmt.Errorf("workspace files: the isolated working copy was not staged")
	}
	return f.store.StageUnchangedWorkingActivity(ctx, f.activity)
}

// stage records target as what the attempt leaves, for a turn that gives its
// sandbox away. A later sandbox's Save replaces it.
func (f *isolatedWorkingFiles) stage(ctx context.Context, target drive.Target) error {
	stage := f.store.StageWorkingActivity
	if f.recovered {
		stage = f.store.StageRecoveredWorkingActivity
	}
	if err := stage(ctx, f.activity, target); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveAttempt, f.saveErr = true, nil
	return nil
}

func (f *isolatedWorkingFiles) checkpoint(ctx context.Context, inst isolation.Instance, everyWrite bool, now time.Time) error {
	if !everyWrite && now.Sub(f.lastSnapshot) < shellSnapshotInterval {
		return nil
	}
	snapshotCtx, cancel := context.WithTimeout(ctx, workingSnapshotTimeout)
	defer cancel()
	if err := f.store.CheckpointWorkingActivity(snapshotCtx, f.activity, isolatedWorkingTarget{ctx: snapshotCtx, inst: inst}); err != nil {
		return err
	}
	f.lastSnapshot = now
	return nil
}

func probeWorkingInstance(ctx context.Context, inst isolation.Instance) error {
	status, err := inst.Exec(ctx, isolation.Command{Argv: []string{"sh", "-c", "true"}, Timeout: workingFileCommandTimeout}, isolation.Stdio{})
	if err == nil && status.Code != 0 {
		err = fmt.Errorf("working sandbox probe exited %d", status.Code)
	}
	return err
}

func (f *isolatedWorkingFiles) instance(ctx context.Context, claim *isolation.Run) (isolation.Instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inst, err := claim.Instance(ctx)
	if err != nil {
		return nil, err
	}
	err = probeWorkingInstance(ctx, inst)
	if !errors.Is(err, isolate.ErrInstanceDied) {
		return inst, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := claim.RetireDeadInstance(ctx, inst.ID()); err != nil {
		return nil, err
	}
	f.recovered = true
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return claim.Instance(ctx)
}

func (p *Platform) isolatedFiles(req runtime.Request) *isolatedWorkingFiles {
	value, ok := p.workingRuns.Load(workingRunKey{req.Tenant, req.RunID, req.Attempt})
	if !ok {
		return nil
	}
	return value.(*workingRunArea).isolated
}

func (p *Platform) workingInstance(ctx context.Context, req runtime.Request, claim *isolation.Run) (isolation.Instance, *isolatedWorkingFiles, func(), error) {
	files := p.isolatedFiles(req)
	if files == nil {
		inst, err := claim.Instance(ctx)
		return inst, nil, func() {}, err
	}
	unlock, err := files.lock(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	inst, err := files.instance(ctx, claim)
	if err != nil {
		unlock()
		return nil, nil, nil, err
	}
	return inst, files, unlock, nil
}

type checkpointWorkingArea struct {
	files  *isolatedWorkingFiles
	inst   isolation.Instance
	unlock func()
	now    func() time.Time
}

func (a checkpointWorkingArea) close() error {
	a.unlock()
	return nil
}

func (a checkpointWorkingArea) list(ctx context.Context) ([]sandboxFile, error) {
	target := isolatedWorkingTarget{ctx: ctx, inst: a.inst}
	names, err := target.keys()
	if err != nil {
		return nil, err
	}
	files := make([]sandboxFile, 0, len(names))
	var total int64
	for _, name := range names {
		limit := min(int64(MaxFileBytes), MaxSandboxBytes-total)
		data, _, err := target.ReadWorkingFile("work/"+name, limit)
		if err != nil {
			return nil, err
		}
		size := int64(len(data))
		files = append(files, sandboxFile{Path: name, Size: size})
		total += size
	}
	return files, nil
}

func (a checkpointWorkingArea) read(ctx context.Context, name string) ([]byte, error) {
	data, err := (isolatedWorkingTarget{ctx: ctx, inst: a.inst}).ReadFile("work/" + name)
	if err != nil {
		return nil, fmt.Errorf("%w: read %s: %w", ErrSandbox, name, err)
	}
	return data, nil
}

func (a checkpointWorkingArea) write(ctx context.Context, name, content string) error {
	if err := (isolatedWorkingTarget{ctx: ctx, inst: a.inst}).WriteFile("work/"+name, []byte(content)); err != nil {
		return fmt.Errorf("%w: write %s: %w", ErrSandbox, name, err)
	}
	if err := a.files.checkpoint(ctx, a.inst, true, a.now()); err != nil {
		return fmt.Errorf("%w: file written in the instance but checkpointing failed: %w", ErrSandbox, err)
	}
	return nil
}
