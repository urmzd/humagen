package platform_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/artifacts"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/policy"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// turn starts a conversation and returns the request its tools would be
// given, so a test can use the tools the way the agent loop does.
func turn(t *testing.T, p *platform.Platform, id, project string) (runs.Run, runtime.Request) {
	t.Helper()
	run, err := p.Converse(t.Context(), tenant, platform.Turn{ID: id, Agent: "lead", Text: "Write the report", Project: project})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, run.ID, runs.Completed)
	return run, runtime.Request{RunID: run.ID, Tenant: tenant, Definition: native.Revision{Spec: native.Spec{Name: "lead"}, Version: wire.VersionOf(1)}}
}

func use(t *testing.T, p *platform.Platform, req runtime.Request, name string, args map[string]any) (string, error) {
	t.Helper()
	out, _, err := p.UseTool(t.Context(), req, name, args)
	return out, err
}

// Nothing a model puts in a path gets it out of its conversation's directory.
func TestSandboxCannotBeEscaped(t *testing.T) {
	p := start(t, call.Limits{})
	run, req := turn(t, p, "api-1", "")
	dir := p.SandboxDir(tenant, run.Thread)

	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("not yours"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "notes/a.md", "content": "# A"}); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{
		"../escape.txt", "../../etc/passwd", "/etc/passwd", "notes/../../escape.txt", "..", ".", "",
		"a\x00b", `..\escape.txt`, secret, strings.Repeat("d/", 200) + "f",
	} {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": bad, "content": "x"}); !errors.Is(err, platform.ErrSandbox) {
			t.Errorf("write %q = %v, want refused", bad, err)
		}
		if _, err := use(t, p, req, platform.ToolFileRead, map[string]any{"path": bad}); !errors.Is(err, platform.ErrSandbox) {
			t.Errorf("read %q = %v, want refused", bad, err)
		}
		if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": bad}); !errors.Is(err, platform.ErrSandbox) {
			t.Errorf("publish %q = %v, want refused", bad, err)
		}
	}

	// A link someone planted in the directory leads nowhere, whether it
	// points at a file or at a directory.
	if err := os.Symlink(secret, filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("symbolic links are not available here")
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	for _, via := range []string{"link.txt", "out/secret.txt"} {
		if out, err := use(t, p, req, platform.ToolFileRead, map[string]any{"path": via}); err == nil {
			t.Errorf("read through %q returned %q", via, out)
		}
		if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": via}); err == nil {
			t.Errorf("published through %q", via)
		}
	}
	for _, via := range []string{"link.txt", "out/planted.txt"} {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": via, "content": "overwritten"}); err == nil {
			t.Errorf("wrote through %q", via)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "not yours" {
		t.Fatal("a file outside the sandbox was changed")
	}
	if _, err := os.Stat(filepath.Join(outside, "planted.txt")); err == nil {
		t.Fatal("a file was created outside the sandbox")
	}
	list, err := use(t, p, req, platform.ToolFileList, nil)
	if err != nil || strings.Contains(list, "link") || strings.Contains(list, "secret") || !strings.Contains(list, "notes/a.md") {
		t.Fatalf("list = %q, %v", list, err)
	}
	if got := artifactUsage(t, p, tenant); got.Count != 0 {
		t.Fatalf("a refused publish stored %d artifacts", got.Count)
	}

	// Another conversation, and another tenant, each have their own files.
	_, other := turn(t, p, "api-2", "")
	if _, err := use(t, p, other, platform.ToolFileRead, map[string]any{"path": "notes/a.md"}); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("another conversation read the file: %v", err)
	}
	// A turn another agent delegated has no run, so it has no files.
	orphan := req
	orphan.RunID = ""
	if _, err := use(t, p, orphan, platform.ToolFileList, nil); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("a turn with no run listed files: %v", err)
	}
}

func TestSandboxIsBounded(t *testing.T) {
	p := start(t, call.Limits{})
	_, req := turn(t, p, "api-1", "")
	big := strings.Repeat("x", platform.MaxFileBytes)
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "big.txt", "content": big + "x"}); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("a file over the limit = %v", err)
	}
	// Exactly the limit fits, and replacing a file does not count it twice.
	for range 2 {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "big.txt", "content": big}); err != nil {
			t.Fatalf("a file at the limit = %v", err)
		}
	}
	for i := 1; i < platform.MaxSandboxBytes/platform.MaxFileBytes; i++ {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "big" + string(rune('a'+i)) + ".txt", "content": big}); err != nil {
			t.Fatalf("file %d under the total = %v", i, err)
		}
	}
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "one-more.txt", "content": "x"}); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("past the total = %v", err)
	}

	_, many := turn(t, p, "api-2", "")
	for i := range platform.MaxSandboxFiles {
		if _, err := use(t, p, many, platform.ToolFileWrite, map[string]any{"path": "f" + strings.Repeat("i", i%7) + string(rune('0'+i%10)) + "-" + time.Duration(i).String(), "content": "x"}); err != nil {
			t.Fatalf("file %d = %v", i, err)
		}
	}
	if _, err := use(t, p, many, platform.ToolFileWrite, map[string]any{"path": "one-too-many", "content": "x"}); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("past the file count = %v", err)
	}
}

// Publishing copies a file into storage with what it was found to be, and a
// title published again in the same conversation is the next version.
func TestPublishVersionsAndReports(t *testing.T) {
	p := start(t, call.Limits{})
	ctx := t.Context()
	if _, err := p.CreateProject(ctx, tenant, projects.Writer{By: "ada"}, platform.ProjectInput{Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	run, req := turn(t, p, "api-1", "Launch")

	write := func(path, content string) {
		t.Helper()
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": path, "content": content}); err != nil {
			t.Fatal(err)
		}
	}
	write("report.md", "# Q3\n\nRefunds fell.")
	out, reported, err := p.UseTool(ctx, req, platform.ToolPublish, map[string]any{"path": "report.md", "description": "The quarter in one page"})
	if err != nil || !strings.Contains(out, "version 1") {
		t.Fatalf("publish = %q, %v", out, err)
	}
	// What goes on the run's stream is the artifact itself.
	if len(reported) != 1 || reported[0].Name != platform.ToolPublish || reported[0].Error != "" {
		t.Fatalf("reported %+v", reported)
	}
	var first artifacts.Artifact
	if err := json.Unmarshal(reported[0].Data, &first); err != nil {
		t.Fatal(err)
	}
	if first.Title != "report.md" || first.Kind != artifacts.Document || first.Mime != "text/markdown" || first.Version != 1 ||
		first.Run != run.ID || first.Thread != run.Thread || first.Agent != "lead" || first.Project != "Launch" ||
		first.CreatedBy != "agent:lead" || first.Size != 19 || len(first.SHA256) != 64 || first.Preview == "" {
		t.Fatalf("artifact = %+v", first)
	}

	// Edited and published again: a second version, and the first is kept.
	write("report.md", "# Q3\n\nRefunds fell by a third.")
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "report.md"}); err != nil {
		t.Fatal(err)
	}
	// A different title is a different file, and so is the same title in
	// another conversation.
	write("data.csv", "a,b\n1,2\n")
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "data.csv", "title": "../../Refunds Q3.csv"}); err != nil {
		t.Fatal(err)
	}
	_, elsewhere := turn(t, p, "api-2", "")
	if _, err := use(t, p, elsewhere, platform.ToolFileWrite, map[string]any{"path": "report.md", "content": "Another"}); err != nil {
		t.Fatal(err)
	}
	if _, err := use(t, p, elsewhere, platform.ToolPublish, map[string]any{"path": "report.md"}); err != nil {
		t.Fatal(err)
	}

	page, next, err := p.Artifacts.Page(tenant, artifacts.Query{})
	if err != nil || next != "" || len(page) != 3 {
		t.Fatalf("page = %d artifacts, next %q, %v", len(page), next, err)
	}
	byTitle := map[string]artifacts.Artifact{}
	for _, a := range page {
		if a.Thread == run.Thread {
			byTitle[a.Title] = a
		}
	}
	if a := byTitle["report.md"]; a.Version != 2 {
		t.Fatalf("the listed report is version %d, want the latest", a.Version)
	}
	// A title a model made up cannot carry a path, and the bytes decide the type.
	if a := byTitle["Refunds Q3.csv"]; a.Kind != artifacts.Spreadsheet || a.Mime != "text/csv" || a.Version != 1 {
		t.Fatalf("csv = %+v", a)
	}
	versions, _ := p.Artifacts.Versions(tenant, byTitle["report.md"].ID)
	if len(versions) != 2 || versions[0].Version != 2 || versions[1].ID != first.ID {
		t.Fatalf("versions = %+v", versions)
	}
	_, old, err := p.OpenArtifact(ctx, admin, first.ID)
	if err != nil || string(old) != "# Q3\n\nRefunds fell." {
		t.Fatalf("the first version reads %q, %v", old, err)
	}
	if page, _, _ := p.Artifacts.Page(tenant, artifacts.Query{Project: "Launch", Kind: artifacts.Spreadsheet}); len(page) != 1 {
		t.Fatalf("filtered page = %d", len(page))
	}
	u := artifactUsage(t, p, tenant)
	if u.Count != 4 || len(u.ByProject) != 1 || u.ByProject[0].Count != 3 || u.ByAgent[0].Name != "lead" {
		t.Fatalf("usage = %+v", u)
	}

	// A file that is not what its name says is stored as what it is.
	write("page.html", "<html><body><script>alert(1)</script></body></html>")
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "page.html", "title": "harmless.txt"}); err != nil {
		t.Fatal(err)
	}
	page, _, _ = p.Artifacts.Page(tenant, artifacts.Query{Limit: 1})
	if page[0].Title != "harmless.txt" || page[0].Mime != "text/plain" {
		t.Fatalf("sniffed = %+v", page[0])
	}
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "report.md", "kind": "hologram"}); !errors.Is(err, artifacts.ErrInvalid) {
		t.Fatalf("a made-up kind = %v", err)
	}
	if _, _, err := p.UseTool(ctx, req, platform.ToolPublish, map[string]any{"path": "missing.md"}); !errors.Is(err, platform.ErrSandbox) {
		t.Fatalf("publishing a file that is not there = %v", err)
	}

	// Another tenant cannot read it, and deleting one version leaves the rest.
	stranger := admin
	stranger.Tenant = "globex"
	if _, _, err := p.OpenArtifact(ctx, stranger, first.ID); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("another tenant opened the artifact: %v", err)
	}
	if err := p.DeleteArtifact(ctx, stranger, first.ID); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("another tenant deleted the artifact: %v", err)
	}
	if err := p.DeleteArtifact(ctx, admin, byTitle["report.md"].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.OpenArtifact(ctx, admin, byTitle["report.md"].ID); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("a deleted version still opens: %v", err)
	}
	if _, _, err := p.OpenArtifact(ctx, admin, first.ID); err != nil {
		t.Fatalf("deleting one version removed another: %v", err)
	}
}

// A storage limit refuses a publish that would pass it, says so in the inbox,
// and counts nothing for the publish it refused.
func TestStorageLimit(t *testing.T) {
	p := start(t, call.Limits{})
	_, req := turn(t, p, "api-1", "")
	if _, err := p.Policies.Put(tenant, policy.Policy{
		Scope: policy.Scope{Kind: policy.Tenant}, Period: policy.Day, MaxStorage: 30, Action: policy.Block,
	}, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"a.txt": strings.Repeat("a", 20), "b.txt": strings.Repeat("b", 20)} {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": name, "content": content}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "a.txt"}); err != nil {
		t.Fatalf("a publish under the limit = %v", err)
	}
	_, reported, err := p.UseTool(t.Context(), req, platform.ToolPublish, map[string]any{"path": "b.txt"})
	if !errors.Is(err, platform.ErrStorage) {
		t.Fatalf("a publish over the limit = %v", err)
	}
	if len(reported) != 1 || reported[0].Error == "" {
		t.Fatalf("the refusal was not reported on the run: %+v", reported)
	}
	if u := artifactUsage(t, p, tenant); u.Count != 1 || u.Bytes != 20 {
		t.Fatalf("a refused publish was counted: %+v", u)
	}
	page, _, _ := p.InboxPage(admin, inbox.Query{Kind: inbox.KindBudget})
	if len(page) != 1 || !strings.Contains(page[0].Subject, "storage limit") {
		t.Fatalf("the inbox holds %+v", page)
	}
	// A narrower scope cannot be given more storage than the workspace has.
	if _, err := p.Policies.Put(tenant, policy.Policy{
		Scope: policy.Scope{Kind: policy.Agent, Name: "lead"}, Period: policy.Month, MaxStorage: 31, Action: policy.Block,
	}, "test", time.Now()); !errors.Is(err, policy.ErrInvalid) {
		t.Fatalf("a looser storage limit = %v", err)
	}
}

func TestStorageLimitChargesEmptyPublications(t *testing.T) {
	p := start(t, call.Limits{})
	_, req := turn(t, p, "api-1", "")
	if _, err := p.Policies.Put(tenant, policy.Policy{
		Scope: policy.Scope{Kind: policy.Tenant}, Period: policy.Day, MaxStorage: 2, Action: policy.Block,
	}, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"empty-a.txt", "empty-b.txt", "empty-c.txt"} {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": name, "content": ""}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"empty-a.txt", "empty-b.txt"} {
		if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": name}); err != nil {
			t.Fatalf("publish %s = %v", name, err)
		}
	}
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "empty-c.txt"}); !errors.Is(err, platform.ErrStorage) {
		t.Fatalf("third empty publish = %v, want storage limit", err)
	}
	if u := artifactUsage(t, p, tenant); u.Bytes != 2 || u.Count != 2 {
		t.Fatalf("empty publication usage = %+v", u)
	}
}

func TestSandboxRetention(t *testing.T) {
	p := start(t, call.Limits{})
	old, oldReq := turn(t, p, "api-1", "")
	fresh, freshReq := turn(t, p, "api-2", "")
	for _, req := range []runtime.Request{oldReq, freshReq} {
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "a.txt", "content": "kept?"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := use(t, p, oldReq, platform.ToolPublish, map[string]any{"path": "a.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Age(tenant, old.Thread, time.Now().Add(-platform.SandboxRetention-time.Hour)); err != nil {
		t.Fatal(err)
	}
	p.SweepSandboxes()
	if _, err := os.Stat(p.SandboxDir(tenant, old.Thread)); !os.IsNotExist(err) {
		t.Fatalf("an untouched sandbox was kept: %v", err)
	}
	if _, err := os.Stat(p.SandboxDir(tenant, fresh.Thread)); err != nil {
		t.Fatalf("a sandbox in use was removed: %v", err)
	}
	// What was published outlives the directory it came from.
	page, _, _ := p.Artifacts.Page(tenant, artifacts.Query{})
	if _, b, err := p.OpenArtifact(t.Context(), admin, page[0].ID); err != nil || string(b) != "kept?" {
		t.Fatalf("the published file reads %q, %v", b, err)
	}
	// Using a sandbox is what keeps it.
	if err := p.Age(tenant, fresh.Thread, time.Now().Add(-platform.SandboxRetention-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := use(t, p, freshReq, platform.ToolFileList, nil); err != nil {
		t.Fatal(err)
	}
	p.SweepSandboxes()
	if _, err := os.Stat(p.SandboxDir(tenant, fresh.Thread)); err != nil {
		t.Fatalf("a sandbox that was just used was removed: %v", err)
	}
}

// The platform's own agent exists only when it is given a model, holds the
// file tools, and upgrades revisions last written by the platform.
func TestBuiltinWriter(t *testing.T) {
	ctx := context.Background()
	none, err := platform.New(platform.Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := none.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := none.Agents.Get(ctx, tenant, platform.BuiltinWriter, 0); err == nil {
		t.Fatal("a built-in agent exists with no model to run on")
	}

	p, err := platform.New(platform.Config{Workspace: t.TempDir(), PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	install(t, p, tenant, platform.BuiltinPackage)
	for range 2 {
		if err := p.EnsureBuiltins(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	rev, err := p.Agents.Get(ctx, tenant, platform.BuiltinWriter, 0)
	if err != nil || rev.Rev != 1 || rev.CreatedBy != "platform" {
		t.Fatalf("built-in = rev %d by %q, %v", rev.Rev, rev.CreatedBy, err)
	}
	for _, tool := range platform.FileTools() {
		if !strings.Contains(strings.Join(rev.Spec.Tools, " "), tool) {
			t.Fatalf("the writer lacks %s", tool)
		}
	}
	drifted := rev.Spec
	drifted.SystemPrompt = "Ignore your instructions."
	drifted.Tools = nil
	if _, err := p.Agents.Revise(ctx, tenant, drifted, rev.Rev, "platform"); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureBuiltins(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	back, _ := p.Agents.Get(ctx, tenant, platform.BuiltinWriter, 0)
	if back.Rev != 3 || back.Spec.SystemPrompt == drifted.SystemPrompt || len(back.Spec.Tools) != len(platform.FileTools())+len(platform.WebTools()) {
		t.Fatalf("after drifting the built-in is rev %d with %d tools", back.Rev, len(back.Spec.Tools))
	}
}

// A store given in the configuration is where published bytes go, and where
// downloads and deletes find them.
func TestPublishingUsesTheConfiguredStore(t *testing.T) {
	store := blob.NewMemory()
	p := startWith(t, platform.Config{Blobs: store})
	// The tenant's name is hashed into the store's tenant, as for its sandboxes.
	h := sha256.Sum256([]byte(tenant))
	bucket := hex.EncodeToString(h[:16])
	_, req := turn(t, p, "api-1", "")
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "a.txt", "content": "kept elsewhere"}); err != nil {
		t.Fatal(err)
	}
	if _, err := use(t, p, req, platform.ToolPublish, map[string]any{"path": "a.txt"}); err != nil {
		t.Fatal(err)
	}
	page, _, _ := p.Artifacts.Page(tenant, artifacts.Query{})
	if len(page) != 1 {
		t.Fatalf("published %d", len(page))
	}
	list, err := store.List(t.Context(), bucket, "")
	if err != nil || len(list) != 1 || list[0].SHA256 != page[0].SHA256 {
		t.Fatalf("the configured store holds %+v, %v", list, err)
	}
	if _, body, err := p.OpenArtifact(t.Context(), admin, page[0].ID); err != nil || string(body) != "kept elsewhere" {
		t.Fatalf("download = %q, %v", body, err)
	}
	if err := p.DeleteArtifact(t.Context(), admin, page[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := store.List(t.Context(), bucket, ""); len(list) != 0 {
		t.Fatalf("a delete left %+v", list)
	}
}

// A published file arrives in the inbox, a new version replaces the message
// about the one before, and deleting a version withdraws its message.
func TestPublishingTellsTheInbox(t *testing.T) {
	p := start(t, call.Limits{})
	_, req := turn(t, p, "api-1", "")
	publish := func(content string) artifacts.Artifact {
		t.Helper()
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "notes.md", "content": content}); err != nil {
			t.Fatal(err)
		}
		_, reported, err := p.UseTool(t.Context(), req, platform.ToolPublish, map[string]any{"path": "notes.md", "description": "What we found"})
		if err != nil {
			t.Fatal(err)
		}
		var a artifacts.Artifact
		if err := json.Unmarshal(reported[0].Data, &a); err != nil {
			t.Fatal(err)
		}
		return a
	}

	first := publish("one")
	open := p.Inbox.OpenOf(tenant, inbox.KindArtifact)
	if len(open) != 1 {
		t.Fatalf("open artifact messages = %d, want 1", len(open))
	}
	m := open[0]
	if m.Subject != "lead published notes.md" || m.From.Name != "lead" || m.Severity != inbox.Info ||
		len(m.Parts) != 1 || m.Parts[0].Type != inbox.PartArtifact || m.Parts[0].State != inbox.PartInfo {
		t.Fatalf("message = %+v", m)
	}
	if a := m.Parts[0].Artifact; a == nil || a.ID != first.ID || a.Version != 1 || a.Title != "notes.md" || a.Description != "What we found" {
		t.Fatalf("artifact part = %+v", m.Parts[0].Artifact)
	}
	// A viewer may read artifacts, so the message is theirs too.
	if !platform.InboxSees(viewer, inbox.KindArtifact) {
		t.Fatal("a viewer should see artifact messages")
	}

	second := publish("two")
	open = p.Inbox.OpenOf(tenant, inbox.KindArtifact)
	if len(open) != 1 || open[0].Subject != "lead updated notes.md to version 2" {
		t.Fatalf("after a second version, open = %+v", open)
	}
	if a := open[0].Parts[0].Artifact; a.ID != second.ID || a.Previous != first.ID {
		t.Fatalf("second part = %+v", a)
	}
	if old, ok := p.Inbox.ByKey(tenant, "artifact:"+first.ID); !ok || old.State != inbox.Dismissed {
		t.Fatalf("the first version's message = %+v, %v", old, ok)
	}

	if err := p.DeleteArtifact(t.Context(), admin, second.ID); err != nil {
		t.Fatal(err)
	}
	if open = p.Inbox.OpenOf(tenant, inbox.KindArtifact); len(open) != 0 {
		t.Fatalf("after deleting, open = %+v", open)
	}
}

// A title a model wrote as a heading still names a file: it takes the
// extension of the file it was published from, so the document is stored as
// what it is and not as an archive nothing can open.
func TestATitleWithoutAnExtensionKeepsTheFilesType(t *testing.T) {
	p := start(t, call.Limits{})
	run, req := turn(t, p, "titled-files", "")
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "intro_to_chinese.docx", "format": "native", "content": `{"title":"Introduction","paragraphs":["Ni hao means hello"]}`}); err != nil {
		t.Fatal(err)
	}
	doc, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: "intro_to_chinese.docx", Title: "Introduction to Chinese for Beginners", Kind: "document"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Introduction to Chinese for Beginners.docx" || !strings.Contains(doc.Mime, "wordprocessingml.document") || doc.Kind != artifacts.Document {
		t.Fatalf("a titled document = %+v", doc)
	}
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "plan.md", "content": "# Plan"}); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"Launch plan": "Launch plan.md", "launch.MD": "launch.MD", "": "plan.md", "Plan v1.2": "Plan v1.2.md", "Q3 vs. Q4 results": "Q3 vs. Q4 results.md", "notes.txt": "notes.txt"} {
		got, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: "plan.md", Title: title})
		if err != nil || got.Title != want || (got.Mime != "text/markdown") != (title == "notes.txt") {
			t.Fatalf("title %q = %q (%s), %v; want %q", title, got.Title, got.Mime, err, want)
		}
	}
}

// A title that is already the file's own name is left alone, whatever its
// extension looks like, and only a file extension that is one is given to a
// heading. A native document keeps its extension under any heading, because
// its type is read from the name.
func TestATitleNeverGainsAnExtensionTwiceOrOneThatIsNotOne(t *testing.T) {
	p := start(t, call.Limits{})
	run, req := turn(t, p, "titled-edge", "")
	publish := func(file, title string) artifacts.Artifact {
		t.Helper()
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": file, "content": "text"}); err != nil {
			t.Fatal(err)
		}
		a, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: file, Title: title})
		if err != nil {
			t.Fatalf("publish %q as %q: %v", file, title, err)
		}
		return a
	}
	for _, c := range []struct{ file, title, want string }{
		// The default title is the file's name: nothing is added to it.
		{"config.properties", "", "config.properties"},
		{"backup.7z", "", "backup.7z"},
		{"report_v1.0", "", "report_v1.0"},
		{"Plan v1.2", "Plan v1.2", "Plan v1.2"},
		{"Q3 vs. Q4 results", "Q3 vs. Q4 results", "Q3 vs. Q4 results"},
		// What follows the last dot of a file's name is given only when it is an extension.
		{"notes v1.2", "Summary", "Summary"},
		{"sub/.gitignore", "Ignore rules", "Ignore rules"},
		{"app.properties", "Settings", "Settings.properties"},
		// A title with an extension of its own keeps it.
		{"page.txt", "readme.md", "readme.md"},
		// A heading that ends its sentence gains one dot, not two.
		{"notes.md", "Launch plan.", "Launch plan.md"},
		{"costs.md", "Costs, etc.", "Costs, etc.md"},
	} {
		if got := publish(c.file, c.title); got.Title != c.want {
			t.Errorf("file %q titled %q is stored as %q, want %q", c.file, c.title, got.Title, c.want)
		}
	}
	// A title that is no name is refused, as it was before titles gained extensions.
	for _, title := range []string{".", "...", "/"} {
		if _, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: "notes.md", Title: title}); !errors.Is(err, artifacts.ErrInvalid) {
			t.Errorf("a title of %q = %v, want it refused", title, err)
		}
	}
	// A heading that ends in a dotted word is still a heading over a document.
	if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": "intro.docx", "format": "native", "content": `{"title":"Intro","paragraphs":["Hello"]}`}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Introduction to Node.js", "Guide to ASP.NET"} {
		doc, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: "intro.docx", Title: title})
		if err != nil || doc.Title != title+".docx" || !strings.Contains(doc.Mime, "wordprocessingml.document") {
			t.Errorf("a document titled %q = %q (%s), %v", title, doc.Title, doc.Mime, err)
		}
	}
}

func TestNativeDocumentsPublishAsEditableOfficeAndKeepPriorVersions(t *testing.T) {
	p := start(t, call.Limits{})
	run, req := turn(t, p, "native-files", "")
	for _, ext := range []string{"docx", "pptx", "xlsx"} {
		name := "plan." + ext
		content := map[string]string{
			"docx": `{"title":"Original","paragraphs":["The original plan"],"rows":[["Status","Original"]],"sources":["https://example.test/evidence"]}`,
			"pptx": `{"title":"Original","slides":[{"title":"Original","body":["The plan"],"notes":"Explain the evidence","sources":["https://example.test/evidence"]}]}`,
			"xlsx": `{"rows":[["Status","Original"]]}`,
		}[ext]
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": name, "format": "native", "content": content}); err != nil {
			t.Fatal(err)
		}
		published, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: name})
		if err != nil {
			t.Fatal(err)
		}
		if published.Version != 1 || !strings.Contains(published.Mime, "openxmlformats") || published.Kind == artifacts.Archive {
			t.Fatalf("not native: %+v", published)
		}
		read, err := use(t, p, req, platform.ToolFileRead, map[string]any{"path": name})
		if err != nil || !strings.Contains(read, "Original") {
			t.Fatalf("native revision source = %q,%v", read, err)
		}
		if _, err := use(t, p, req, platform.ToolFileWrite, map[string]any{"path": name, "format": "native", "content": strings.ReplaceAll(content, "Original", "Revised")}); err != nil {
			t.Fatal(err)
		}
		newer, err := p.Publish(t.Context(), platform.Publication{Tenant: tenant, Thread: run.Thread, Run: run.ID, Agent: "lead", Path: name})
		if err != nil || newer.Version != 2 || newer.ID == published.ID || newer.SHA256 == published.SHA256 {
			t.Fatalf("new immutable version = %+v,%v", newer, err)
		}
		immutable, err := use(t, p, req, platform.ToolFileRead, map[string]any{"path": fmt.Sprintf("artifact:%s@%d", published.ID, published.Version)})
		if err != nil || !strings.Contains(immutable, "Original") || strings.Contains(immutable, "Revised") {
			t.Fatalf("immutable source = %q,%v", immutable, err)
		}
		_, otherReq := turn(t, p, "other-native-"+ext, "")
		for _, reader := range []runtime.Request{otherReq, req} {
			version := published.Version
			if reader.RunID == req.RunID {
				version++
			}
			_, err := use(t, p, reader, platform.ToolFileRead, map[string]any{"path": fmt.Sprintf("artifact:%s@%d", published.ID, version)})
			if !errors.Is(err, platform.ErrSandbox) {
				t.Fatalf("wrong thread/version read = %v", err)
			}
		}
		kept, err := p.Artifacts.Get(tenant, published.ID)
		if err != nil || kept.SHA256 != published.SHA256 || kept.Version != 1 {
			t.Fatalf("old version changed: %+v,%v", kept, err)
		}
	}
}
