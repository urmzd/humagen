package platform_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
	"github.com/urmzd/saige/orchestration/isolation"
	"github.com/urmzd/saige/orchestration/isolation/isolationtest"
)

func TestWorkspaceFileRevisionsPreventConcurrentLostEdits(t *testing.T) {
	p := start(t, call.Limits{})
	th := startThread(t, p, operator, platform.ThreadInput{Title: "File edits", Text: "Notes", PostOnly: true, Visibility: threads.Private}).Thread
	file, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: "notes/scratch.md", Content: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, text := range []string{"left", "right"} {
		wg.Go(func() {
			_, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: file.Path, Revision: file.Revision, Content: text})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	won, conflicted := 0, 0
	for err := range results {
		if err == nil {
			won++
		} else if errors.Is(err, platform.ErrWorkspaceConflict) {
			conflicted++
		} else {
			t.Fatal(err)
		}
	}
	if won != 1 || conflicted != 1 {
		t.Fatalf("saved=%d conflicted=%d", won, conflicted)
	}
	for _, path := range []string{"../outside", "/absolute", "dir\\file"} {
		if _, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: path, Content: "no"}); !errors.Is(err, platform.ErrSandbox) {
			t.Errorf("unsafe path %q: %v", path, err)
		}
	}
	dir := p.SandboxDir(tenant, th.ID)
	if err := os.Symlink("notes", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WorkspaceFile(t.Context(), operator, th.ID, "link/scratch.md"); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("internal symlink followed: %v", err)
	}
	if err := p.PutFile(tenant, th.ID, "binary.bin", "\x00\xff"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WorkspaceFile(t.Context(), operator, th.ID, "binary.bin"); !errors.Is(err, platform.ErrSandbox) || !errors.Is(err, platform.ErrNotText) {
		t.Fatalf("binary text read: %v", err)
	}
	// A file whose name says "binary" and is missing is not one that is not text.
	if _, err := p.WorkspaceFile(t.Context(), operator, th.ID, "binary-notes.md"); !errors.Is(err, platform.ErrSandbox) || errors.Is(err, platform.ErrNotText) {
		t.Fatalf("missing file read: %v", err)
	}
	// The bytes of a file that is not text are still given whole, to a reader
	// of the conversation, and no link is followed to reach them.
	if raw, err := p.WorkspaceFileBytes(t.Context(), operator, th.ID, "binary.bin"); err != nil || string(raw.Data) != "\x00\xff" || raw.Path != "binary.bin" || raw.Mime != "application/octet-stream" || len(raw.Revision) != 64 {
		t.Fatalf("binary bytes: %+v %v", raw, err)
	}
	if _, err := p.WorkspaceFileBytes(t.Context(), operator, th.ID, "link/scratch.md"); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("internal symlink followed for bytes: %v", err)
	}
	// A file past the bound is refused the same way as text and as bytes.
	if err := os.WriteFile(filepath.Join(dir, "huge.bin"), make([]byte, platform.MaxFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	_, asText := p.WorkspaceFile(t.Context(), operator, th.ID, "huge.bin")
	_, asBytes := p.WorkspaceFileBytes(t.Context(), operator, th.ID, "huge.bin")
	if !errors.Is(asText, platform.ErrSandbox) || !errors.Is(asBytes, platform.ErrSandbox) || errors.Is(asText, platform.ErrNotText) || asText.Error() != asBytes.Error() {
		t.Fatalf("a file past the bound: as text %v, as bytes %v", asText, asBytes)
	}
	if err := os.Remove(filepath.Join(dir, "huge.bin")); err != nil {
		t.Fatal(err)
	}
	outsider := auth.Principal{Subject: "vi", Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Operator}}
	if _, err := p.WorkspaceFileBytes(t.Context(), outsider, th.ID, "binary.bin"); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("a private conversation's bytes for someone outside it: %v", err)
	}
	if _, err := p.ArchiveThread(operator, th.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: "new.md", Content: "no"}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("archived mutation: %v", err)
	}
}

func TestWorkspaceFileCopybackPreservesChangesMadeAfterLoad(t *testing.T) {
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	p := startWith(t, platform.Config{Sandbox: isolation.Sandbox{Leaser: leaser, Name: "test"}})
	run, req := turn(t, p, "file-cas", "")
	for _, name := range []string{"edit.md", "delete.md"} {
		if err := p.PutFile(tenant, run.Thread, name, "original"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, claim := p.Claim(t.Context(), req)
	if _, err := useIn(t, ctx, p, req, platform.ToolFileRead, map[string]any{"path": "edit.md"}); err != nil {
		t.Fatal(err)
	}
	if _, err := useIn(t, ctx, p, req, platform.ToolShell, map[string]any{"command": "echo agent > edit.md; rm delete.md"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"edit.md", "delete.md"} {
		if err := p.PutFile(tenant, run.Thread, name, "concurrent edit"); err != nil {
			t.Fatal(err)
		}
	}
	if err := claim.Release(t.Context()); err == nil {
		t.Fatal("copyback conflict was hidden")
	}
	for _, name := range []string{"edit.md", "delete.md"} {
		data, err := os.ReadFile(filepath.Join(p.SandboxDir(tenant, run.Thread), name))
		if err != nil || string(data) != "concurrent edit" {
			t.Errorf("%s = %q %v", name, data, err)
		}
	}
	// An accepted turn with no ledger ending cannot be edited under it.
	tag := wire.NewEvent(wire.Raise{ID: "workspace-busy", Tenant: tenant, Agent: "lead", Origin: runs.OriginAPI, Text: "Work", Context: map[string]string{runs.MetaThread: run.Thread}, At: time.Now()})
	if err := p.Runs.Record("workspace-busy", tag, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WriteWorkspaceFile(t.Context(), operator, run.Thread, platform.WorkspaceFileWrite{Path: "blocked.md", Content: "no"}); !errors.Is(err, platform.ErrWorkspaceConflict) {
		t.Fatalf("active mutation = %v", err)
	}
}

func TestWorkspaceFilesAreBoundToPublicationConsent(t *testing.T) {
	p := start(t, call.Limits{})
	th := startThread(t, p, operator, platform.ThreadInput{Title: "Private files", Text: "Draft", PostOnly: true, Visibility: threads.Private}).Thread
	file, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: "notes.md", Content: "Reviewed"})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := p.PreviewPlacement(t.Context(), operator, th.ID, "~", "general")
	if err != nil {
		t.Fatal(err)
	}
	if preview.WorkspaceFiles != 1 {
		t.Fatalf("file disclosure = %d", preview.WorkspaceFiles)
	}
	if _, err := p.Share(t.Context(), operator, th.ID, platform.ThreadShare{}); err == nil {
		t.Fatal("private files shared without consent")
	}
	if _, err := p.WriteWorkspaceFile(t.Context(), operator, th.ID, platform.WorkspaceFileWrite{Path: file.Path, Revision: file.Revision, Content: "Unreviewed private edit"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Share(t.Context(), operator, th.ID, platform.ThreadShare{PlacementToken: preview.Token}); err == nil {
		t.Fatal("stale scratch consent accepted")
	}
	preview, err = p.PreviewPlacement(t.Context(), operator, th.ID, "~", "general")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Share(t.Context(), operator, th.ID, platform.ThreadShare{PlacementToken: preview.Token}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceFileListingBoundsFilesCreatedOutsideFileTools(t *testing.T) {
	p := start(t, call.Limits{})
	th := startThread(t, p, operator, platform.ThreadInput{Title: "Bounded files", Text: "Draft", PostOnly: true, Visibility: threads.Private}).Thread
	if _, err := p.WorkspaceFiles(t.Context(), operator, th.ID); err != nil {
		t.Fatal(err)
	}
	// A sandbox shell may create more files than file_write allows.
	for i := range platform.MaxSandboxFiles + 1 {
		if err := os.WriteFile(filepath.Join(p.SandboxDir(tenant, th.ID), fmt.Sprintf("%03d.txt", i)), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.WorkspaceFiles(t.Context(), operator, th.ID); err == nil {
		t.Fatal("listing returned more than the bounded file set")
	}
}

func TestRunSandboxesRecordWhatEachRunLeft(t *testing.T) {
	leaser := &isolationtest.Leaser{Dir: t.TempDir()}
	p := startWith(t, platform.Config{Sandbox: isolation.Sandbox{Leaser: leaser, Name: "test"}})
	run, req := turn(t, p, "sandbox-record", "")
	if err := p.PutFile(tenant, run.Thread, "keep.md", "kept"); err != nil {
		t.Fatal(err)
	}
	ctx, claim := p.Claim(t.Context(), req)
	if _, err := useIn(t, ctx, p, req, platform.ToolShell, map[string]any{"command": "echo made > made.txt; rm keep.md"}); err != nil {
		t.Fatal(err)
	}
	if err := claim.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := p.Runs.Get(tenant, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sandbox == nil || !got.Sandbox.Isolated || len(got.Sandbox.Files) != 2 {
		t.Fatalf("sandbox record = %+v", got.Sandbox)
	}
	byPath := map[string]runs.SandboxFile{}
	for _, f := range got.Sandbox.Files {
		byPath[f.Path] = f
	}
	if f := byPath["made.txt"]; f.Removed || len(f.Revision) != 64 || f.Size != 5 {
		t.Errorf("made.txt = %+v", f)
	}
	if f := byPath["keep.md"]; !f.Removed {
		t.Errorf("keep.md = %+v", f)
	}
	view, err := p.Sandboxes(t.Context(), operator, run.Thread)
	if err != nil {
		t.Fatal(err)
	}
	if !view.Session.Isolated || view.Session.Files != 1 || len(view.Runs) == 0 {
		t.Fatalf("view = %+v", view)
	}
	rs := view.Runs[0]
	if rs.Run != run.ID || len(rs.Files) != 2 || len(rs.Mounts) == 0 || rs.Mounts[0].Dir != "/work" {
		t.Fatalf("run sandbox = %+v", rs)
	}
	// Another workspace's person sees no such conversation.
	other := auth.Principal{Subject: "vi", Tenant: "elsewhere", Kind: auth.User, Roles: []auth.Role{auth.Operator}}
	if _, err := p.Sandboxes(t.Context(), other, run.Thread); !errors.Is(err, threads.ErrNotFound) {
		t.Fatalf("outsider = %v", err)
	}
}

func TestUnisolatedFileWritesAreRecordedOnTheRun(t *testing.T) {
	p := start(t, call.Limits{})
	run, req := turn(t, p, "sandbox-unisolated", "")
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "out/report.md", "content": "# Report"}); err != nil {
		t.Fatal(err)
	}
	got, err := p.Runs.Get(tenant, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sandbox == nil || got.Sandbox.Isolated || len(got.Sandbox.Files) != 1 || got.Sandbox.Files[0].Path != "out/report.md" {
		t.Fatalf("sandbox record = %+v", got.Sandbox)
	}
}
