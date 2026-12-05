package drive_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"

	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/saige/orchestration/isolation"
	"github.com/urmzd/saige/orchestration/isolation/isolationtest"
)

func TestWorkingCheckpointRestoresAReplacementInTheSameAttempt(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		ctx := t.Context()
		one, restarted := openOn(t, a), openOn(t, b)
		tree := drive.Files("room")
		if _, err := one.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
			Base: 0, Changes: []drive.Change{put("plan.md", "original"), put("remove.md", "remove this")},
		}); err != nil {
			t.Fatal(err)
		}
		activity := drive.WorkingActivity{Tenant: "acme", Thread: "room", Run: "run", Key: "run:agent", Attempt: 1}
		first := workingTarget(t)
		if err := one.InstallWorkingActivity(ctx, activity, first); err != nil {
			t.Fatal(err)
		}
		if err := first.WriteFile("work/plan.md", []byte("checkpointed change")); err != nil {
			t.Fatal(err)
		}
		if err := first.Remove("work/remove.md"); err != nil {
			t.Fatal(err)
		}
		if err := first.WriteFile("work/added.md", []byte("checkpointed creation")); err != nil {
			t.Fatal(err)
		}
		if err := one.CheckpointWorkingActivity(ctx, activity, first); err != nil {
			t.Fatal(err)
		}
		if err := first.WriteFile("work/lost.md", []byte("lost after the last checkpoint")); err != nil {
			t.Fatal(err)
		}
		replacement := workingTarget(t)
		if err := restarted.RestoreWorkingCheckpoint(ctx, activity, replacement); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"plan.md": "checkpointed change", "added.md": "checkpointed creation"} {
			data, err := replacement.ReadFile("work/" + name)
			if err != nil || string(data) != want {
				t.Fatalf("replacement %s = %q, %v", name, data, err)
			}
		}
		for _, name := range []string{"remove.md", "lost.md"} {
			if _, err := replacement.ReadFile("work/" + name); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("replacement %s = %v", name, err)
			}
		}
		if got := read(t, restarted, "acme", drive.System, tree, 0, "plan.md"); got != "original" {
			t.Fatalf("a checkpoint altered the shared tree: %q", got)
		}
		retry := activity
		retry.Attempt++
		retryTarget := workingTarget(t)
		if err := restarted.InstallWorkingActivity(ctx, retry, retryTarget); err != nil {
			t.Fatal(err)
		}
		if data, err := retryTarget.ReadFile("work/plan.md"); err != nil || string(data) != "original" {
			t.Fatalf("new attempt did not start at the pinned base: %q, %v", data, err)
		}
		if err := restarted.StageWorkingCheckpoint(ctx, retry); !errors.Is(err, state.ErrNotFound) {
			t.Fatalf("new attempt staged the earlier checkpoint: %v", err)
		}
		if err := restarted.StageWorkingCheckpoint(ctx, activity); err != nil {
			t.Fatal(err)
		}
		out, err := restarted.PublishWorkingActivity(ctx, activity)
		if err != nil || len(out.Applied) != 3 {
			t.Fatalf("publish staged checkpoint = %+v, %v", out, err)
		}
		if got := read(t, restarted, "acme", drive.System, tree, 0, "plan.md"); got != "checkpointed change" {
			t.Fatalf("durable result = %q", got)
		}
	})
}

type checkpointFilesForLease struct {
	store    *drive.Store
	activity drive.WorkingActivity
	loaded   bool
}

func (f *checkpointFilesForLease) Load(ctx context.Context, inst isolation.Instance) error {
	root, err := os.OpenRoot(inst.(*isolationtest.Instance).HostDir())
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if f.loaded {
		return f.store.RestoreWorkingCheckpoint(ctx, f.activity, drive.RootTarget(root))
	}
	f.loaded = true
	return f.store.InstallWorkingActivity(ctx, f.activity, drive.RootTarget(root))
}

func (f *checkpointFilesForLease) Save(ctx context.Context, inst isolation.Instance) error {
	root, err := os.OpenRoot(inst.(*isolationtest.Instance).HostDir())
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return f.store.StageWorkingActivity(ctx, f.activity, drive.RootTarget(root))
}

func TestWorkingCheckpointLoadsIntoAReplacementLease(t *testing.T) {
	ctx := t.Context()
	store := openOn(t, state.NewMemory())
	activity := drive.WorkingActivity{Tenant: "acme", Thread: "room", Run: "run", Key: "run:agent", Attempt: 1}
	files := &checkpointFilesForLease{store: store, activity: activity}
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	run := isolation.NewRun(leaser, isolation.Request{Tenant: activity.Tenant, Run: activity.Run}, files)
	defer func() { _ = run.Release(context.Background()) }()
	first, err := run.Instance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cmd := isolation.Command{Argv: []string{"sh", "-c", "printf '#!/bin/sh\\nprintf restored' > note.sh && chmod +x note.sh"}, Env: map[string]string{"PATH": "/bin:/usr/bin"}}
	if status, err := first.Exec(ctx, cmd, isolation.Stdio{}); err != nil || status.Code != 0 {
		t.Fatalf("first tool = %+v, %v", status, err)
	}
	root, err := os.OpenRoot(first.(*isolationtest.Instance).HostDir())
	if err != nil {
		t.Fatal(err)
	}
	err = store.CheckpointWorkingActivity(ctx, activity, drive.RootTarget(root))
	_ = root.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := run.RetireDeadInstance(ctx, first.ID()); err != nil {
		t.Fatal(err)
	}
	replacement, err := run.Instance(ctx)
	if err != nil || replacement.ID() == first.ID() {
		t.Fatalf("replacement = %v, %v", replacement, err)
	}
	rc, err := replacement.Files().Read(ctx, "note.sh")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || string(data) != "#!/bin/sh\nprintf restored" {
		t.Fatalf("the next tool read %q, %v", data, err)
	}
	var output bytes.Buffer
	if status, err := replacement.Exec(ctx, isolation.Command{Argv: []string{"sh", "-c", "./note.sh"}}, isolation.Stdio{Stdout: &output}); err != nil || status.Code != 0 || output.String() != "restored" {
		t.Fatalf("restored executable returned %q, %+v, %v", output.String(), status, err)
	}
	if err := run.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ReadFile(ctx, activity.Tenant, drive.System, drive.Files(activity.Thread), 0, "note.sh"); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("release exposed the checkpoint before publication: %v", err)
	}
	if _, err := store.PublishWorkingActivity(ctx, activity); err != nil {
		t.Fatal(err)
	}
	if _, entry, err := store.ReadFile(ctx, activity.Tenant, drive.System, drive.Files(activity.Thread), 0, "note.sh"); err != nil || !entry.Executable {
		t.Fatalf("published checkpoint file = %+v, %v", entry, err)
	}
}
