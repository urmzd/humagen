package drive_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/drive"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

func TestWorkingFilesPersistAndRebaseAcrossStores(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		ctx := context.Background()
		one, two := openOn(t, a), openOn(t, b)
		tree := drive.Files("shared-room")
		base, err := one.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
			Base: 0, Changes: []drive.Change{put("same.txt", "original")},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := two.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
			Base: base.N, Changes: []drive.Change{put("other.txt", "second process")},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := one.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
			Base: base.N, Changes: []drive.Change{put("same.txt", "first process")},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := two.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
			Base: base.N, Changes: []drive.Change{put("same.txt", "stale write")},
		}); !errors.Is(err, drive.ErrConflict) {
			t.Fatalf("stale write = %v", err)
		}
		fresh := openOn(t, b)
		if got := read(t, fresh, "acme", drive.System, tree, 0, "same.txt"); got != "first process" {
			t.Fatalf("same.txt = %q", got)
		}
		if got := read(t, fresh, "acme", drive.System, tree, 0, "other.txt"); got != "second process" {
			t.Fatalf("other.txt = %q", got)
		}
		if _, _, err := fresh.ReadFile(ctx, "acme", drive.System, drive.Conversation("shared-room"), 0, "same.txt"); !errors.Is(err, drive.ErrNotFound) {
			t.Fatalf("room memory exposes working files: %v", err)
		}
		if _, _, err := fresh.ReadFile(ctx, "another", drive.System, tree, 0, "same.txt"); !errors.Is(err, drive.ErrNotFound) {
			t.Fatalf("another tenant exposes working files: %v", err)
		}
	})
}

func TestWorkingCopyCannotPublishIntoAReplacedTree(t *testing.T) {
	ctx := t.Context()
	d := openOn(t, state.NewMemory())
	tree := drive.Files("room")
	write := func(text string) {
		t.Helper()
		if _, err := d.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{Base: drive.Head, Changes: []drive.Change{put("note", text)}}); err != nil {
			t.Fatal(err)
		}
	}
	write("before")
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	target := drive.RootTarget(root)
	copy, err := d.InstallWorkingCopy(ctx, "acme", "room", target)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.WriteFile("work/result", []byte("stale")); err != nil {
		t.Fatal(err)
	}
	if err := d.Drop(ctx, "acme", tree, "test"); err != nil {
		t.Fatal(err)
	}
	write("after")
	if _, err := d.SaveWorkingCopy(ctx, copy, target); !errors.Is(err, drive.ErrConflict) {
		t.Fatalf("save into a replaced working tree = %v", err)
	}
	if _, _, err := d.ReadFile(ctx, "acme", drive.System, tree, 0, "result"); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("stale working file became visible: %v", err)
	}
}

func TestWorkingCopyFromEmptyTreeRebasesOverTheFirstWrite(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		ctx := t.Context()
		one, two := openOn(t, a), openOn(t, b)
		tree := drive.Files("room")
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		target := drive.RootTarget(root)
		copy, err := one.InstallWorkingCopy(ctx, "acme", "room", target)
		if err != nil {
			t.Fatal(err)
		}
		if err := target.WriteFile("work/command", []byte("from command")); err != nil {
			t.Fatal(err)
		}
		if _, err := two.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{Base: 0, Changes: []drive.Change{put("other", "from another writer")}}); err != nil {
			t.Fatal(err)
		}
		out, err := one.SaveWorkingCopy(ctx, copy, target)
		if err != nil || len(out.Applied) != 1 || len(out.Refused) != 0 {
			t.Fatalf("working copy outcome = %+v, %v", out, err)
		}
		if got := read(t, one, "acme", drive.System, tree, 0, "other"); got != "from another writer" {
			t.Fatalf("other writer's file = %q", got)
		}
	})
}

func TestWorkingFilesHaveTheirOwnBounds(t *testing.T) {
	ctx := context.Background()
	d, err := drive.Open(state.NewMemory(), blob.NewMemory(), drive.WithScreen(func(drive.Tree, string, []byte) error {
		return errors.New("refuse in memory")
	}))
	if err != nil {
		t.Fatal(err)
	}
	tree := drive.Files("room")
	commit := func(changes ...drive.Change) error {
		_, err := d.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{Base: drive.Head, Changes: changes})
		return err
	}
	full := make([]byte, drive.MaxWorkingFileBytes)
	for i := range drive.MaxWorkingBytes / drive.MaxWorkingFileBytes {
		if err := commit(drive.Change{Path: fmt.Sprintf("chunk-%d", i), Data: full}); err != nil {
			t.Fatal(err)
		}
	}
	data, _, err := d.ReadFile(ctx, "acme", drive.System, tree, 0, "chunk-0")
	if err != nil || !bytes.Equal(data, full) {
		t.Fatalf("read at file limit = %d bytes, %v", len(data), err)
	}
	if err := commit(put("overflow", "x")); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("total byte limit = %v", err)
	}
	if err := commit(drive.Change{Path: "chunk-0", Data: make([]byte, len(full)+1)}); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("per-file limit = %v", err)
	}
	if err := commit(put(strings.Repeat("a", drive.MaxWorkingPathBytes+1), "")); !errors.Is(err, drive.ErrInvalid) {
		t.Fatalf("path limit = %v", err)
	}
	if _, err := d.Commit(ctx, "acme", drive.System, drive.Project(""), drive.CommitInput{
		Base: drive.Head, Changes: []drive.Change{put("note", "text")},
	}); !errors.Is(err, drive.ErrRefused) {
		t.Fatalf("shared memory screen = %v", err)
	}
	if _, err := d.Propose(ctx, "acme", drive.System, tree, drive.ProposeInput{
		Base: drive.Head, Changes: []drive.Change{put("note", "text")},
	}); !errors.Is(err, drive.ErrForbidden) {
		t.Fatalf("working files proposal = %v", err)
	}

	tree = drive.Files("many-files")
	changes := make([]drive.Change, 0, drive.MaxWorkingFiles*2)
	for i := range drive.MaxWorkingFiles {
		changes = append(changes, put(fmt.Sprintf("file-%d", i), "content"))
	}
	if err := commit(changes...); err != nil {
		t.Fatal(err)
	}
	if err := commit(put("one-too-many", "")); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("file count limit = %v", err)
	}
	changes = changes[:0]
	for i := range drive.MaxWorkingFiles {
		changes = append(changes, drive.Change{Path: fmt.Sprintf("file-%d", i), Delete: true})
		changes = append(changes, put(fmt.Sprintf("new-%d", i), "content"))
	}
	if err := commit(changes...); err != nil {
		t.Fatalf("replace entire manifest: %v", err)
	}
	if err := commit(drive.Change{Path: "new-0", Delete: true}, put("new-1/child", "x")); !errors.Is(err, drive.ErrConflict) {
		t.Fatalf("file and directory at one path = %v", err)
	}
}

func TestWorkingFilesRoundTripExecutableChanges(t *testing.T) {
	ctx := context.Background()
	d := openOn(t, state.NewMemory())
	tree := drive.Files("room")
	v, err := d.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
		Base: 0, Changes: []drive.Change{{Path: "run.sh", Data: []byte("#!/bin/sh\n"), Executable: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	target := drive.RootTarget(root)
	installed, err := d.Install(ctx, "acme", drive.System, drive.Mount{Tree: tree, Dir: tree.Mount()}, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	const script = "work/run.sh"
	info, err := root.Stat(script)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("installed script = %v, %v", info, err)
	}
	if err := root.Chmod(script, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Finish(ctx, drive.System, installed, target, "ada", "run", at); err != nil {
		t.Fatal(err)
	}
	latest, err := d.Head(ctx, "acme", drive.System, tree)
	if err != nil || latest.N != v.N+1 || latest.Entries[0].Executable || latest.Entries[0].Hash != v.Entries[0].Hash {
		t.Fatalf("mode-only change = %+v, %v", latest, err)
	}
	if _, err := d.Restore(ctx, "acme", drive.System, tree, v.N, "ada", at); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Install(ctx, "acme", drive.System, installed.Mount, target, nil); err != nil {
		t.Fatal(err)
	}
	info, err = root.Stat(script)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("restored script = %v, %v", info, err)
	}
}

func TestWorkingFileReplacesAnInstalledDirectory(t *testing.T) {
	ctx := context.Background()
	d := openOn(t, state.NewMemory())
	tree := drive.Files("room")
	first, err := d.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
		Base: 0, Changes: []drive.Change{put("docs/index", "nested file")},
	})
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	target := drive.RootTarget(root)
	mount := drive.Mount{Tree: tree, Dir: tree.Mount()}
	if _, err := d.Install(ctx, "acme", drive.System, mount, target, nil); err != nil {
		t.Fatal(err)
	}
	if err := root.MkdirAll("work/docs/leftover/empty", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Commit(ctx, "acme", drive.System, tree, drive.CommitInput{
		Base: first.N, Changes: []drive.Change{{Path: "docs/index", Delete: true}, put("docs", "new file")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Install(ctx, "acme", drive.System, mount, target, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile("work/docs"); err != nil || string(data) != "new file" {
		t.Fatalf("installed file = %q, %v", data, err)
	}
}

type staleWorkingFileSize struct {
	drive.Target
}

func (t staleWorkingFileSize) Walk(dir string, fn func(string, int64) error) error {
	return t.Target.Walk(dir, func(name string, _ int64) error { return fn(name, 1) })
}

func (t staleWorkingFileSize) ReadWorkingFile(name string, limit int64) ([]byte, bool, error) {
	return t.Target.(interface {
		ReadWorkingFile(string, int64) ([]byte, bool, error)
	}).ReadWorkingFile(name, limit)
}

func TestWorkingDiffBoundsTheOpenedFileDespiteStaleListing(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	target := drive.RootTarget(root)
	if err := target.WriteFile("work/oversized", make([]byte, drive.MaxWorkingFileBytes+1)); err != nil {
		t.Fatal(err)
	}
	in := drive.Installed{Mount: drive.Mount{Tree: drive.Files("room"), Dir: "work"}}
	if _, err := drive.Diff(in, staleWorkingFileSize{Target: target}); !errors.Is(err, drive.ErrTooLarge) {
		t.Fatalf("oversized file after stale listing = %v", err)
	}
}

func TestWorkingFilesImportIsSharedAndSurvivesRetention(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		ctx := context.Background()
		one, two := openOn(t, a), openOn(t, b)
		empty := workingSource(t, "")
		first := workingSource(t, "first pod")
		second := workingSource(t, "second pod")
		if imported, err := one.ImportWorkingFiles(ctx, "acme", "room", empty); err != nil || imported {
			t.Fatalf("empty directory import = %t, %v", imported, err)
		}
		var wg sync.WaitGroup
		var imported [2]bool
		for i, store := range []*drive.Store{one, two} {
			wg.Go(func() {
				source := []drive.Target{first, second}[i]
				var err error
				imported[i], err = store.ImportWorkingFiles(ctx, "acme", "room", source)
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if imported[0] == imported[1] {
			t.Fatalf("two imports = %v, want only one winner", imported)
		}
		want := "second pod"
		if imported[0] {
			want = "first pod"
		}
		tree := drive.Files("room")
		data, entry, err := two.ReadFile(ctx, "acme", drive.System, tree, 0, ".command")
		if err != nil || string(data) != want || !entry.Executable {
			t.Fatalf("imported executable = %q, %+v, %v", data, entry, err)
		}
		if _, _, err := one.ReadFile(ctx, "acme", drive.System, tree, 0, "link"); !errors.Is(err, drive.ErrNotFound) {
			t.Fatalf("scratch link import = %v", err)
		}
		if err := two.Drop(ctx, "acme", tree, "retention"); err != nil {
			t.Fatal(err)
		}
		if imported, err := one.ImportWorkingFiles(ctx, "acme", "room", first); err != nil || imported {
			t.Fatalf("old files imported after retention = %t, %v", imported, err)
		}
		head, err := two.Head(ctx, "acme", drive.System, tree)
		if err != nil || len(head.Entries) != 0 {
			t.Fatalf("head after retention = %+v, %v", head, err)
		}
	})
}

type pausedWorkingImport struct {
	state.Store
	before, resume chan struct{}
	once           sync.Once
}

func (s *pausedWorkingImport) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	for _, op := range ops {
		if strings.HasSuffix(op.Key, "#imported") {
			s.once.Do(func() {
				close(s.before)
				<-s.resume
			})
			break
		}
	}
	return s.Store.Write(ctx, namespace, ops...)
}

func TestSlowImportCannotRecreateAConcurrentWorkingTreeAfterDrop(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		ctx := context.Background()
		paused := &pausedWorkingImport{Store: a, before: make(chan struct{}), resume: make(chan struct{})}
		one, two := openOn(t, paused), openOn(t, b)
		first, second := workingSource(t, "first pod"), workingSource(t, "second pod")
		done := make(chan error, 1)
		go func() {
			imported, err := one.ImportWorkingFiles(ctx, "acme", "room", first)
			if err == nil && imported {
				err = errors.New("slow import recreated an expired tree")
			}
			done <- err
		}()
		select {
		case <-paused.before:
		case err := <-done:
			t.Fatalf("first import skipped its write: %v", err)
		}
		imported, err := two.ImportWorkingFiles(ctx, "acme", "room", second)
		dropErr := two.Drop(ctx, "acme", drive.Files("room"), "retention")
		close(paused.resume)
		slowErr := <-done
		if err != nil || !imported || dropErr != nil || slowErr != nil {
			t.Fatalf("import race: winner %t (%v), drop %v, resumed import %v", imported, err, dropErr, slowErr)
		}
	})
}

func workingSource(t *testing.T, data string) drive.Target {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	if data != "" {
		if err := root.WriteFile(".command", []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := root.Symlink(".command", "link"); err != nil {
			t.Fatal(err)
		}
	}
	return drive.RootTarget(root)
}

// One conversation's files start another's. Neither sees what the other
// changes afterwards, and a tree already written is never replaced.
func TestCopyWorkingFilesStartsATreeOfItsOwn(t *testing.T) {
	ctx := t.Context()
	d := openOn(t, state.NewMemory())
	write := func(thread, path, text string) {
		t.Helper()
		if _, err := d.Commit(ctx, "acme", drive.System, drive.Files(thread), drive.CommitInput{Base: drive.Head, Changes: []drive.Change{put(path, text)}}); err != nil {
			t.Fatal(err)
		}
	}
	if copied, err := d.CopyWorkingFiles(ctx, "acme", "room", "branch"); err != nil || copied {
		t.Fatalf("copying no files = %t, %v", copied, err)
	}
	write("room", "plan.md", "first")
	write("room", "plan.md", "second")
	if copied, err := d.CopyWorkingFiles(ctx, "other", "room", "branch"); err != nil || copied {
		t.Fatalf("another tenant copied %t, %v", copied, err)
	}
	if copied, err := d.CopyWorkingFiles(ctx, "acme", "room", "branch"); err != nil || !copied {
		t.Fatalf("copying = %t, %v", copied, err)
	}
	write("branch", "plan.md", "aside")
	write("room", "plan.md", "third")
	if copied, err := d.CopyWorkingFiles(ctx, "acme", "room", "branch"); err != nil || copied {
		t.Fatalf("copying over a written tree = %t, %v", copied, err)
	}
	for thread, want := range map[string]string{"room": "third", "branch": "aside"} {
		if got := read(t, d, "acme", drive.System, drive.Files(thread), 0, "plan.md"); got != want {
			t.Errorf("%s holds %q, want %q", thread, got, want)
		}
	}
	if _, err := d.CopyWorkingFiles(ctx, "acme", "room", "room"); !errors.Is(err, drive.ErrInvalid) {
		t.Errorf("copying a tree onto itself = %v", err)
	}
}
