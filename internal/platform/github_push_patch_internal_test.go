package platform

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The patch a refused push gives is a unified diff patch -p1 and git apply
// take: one hunk with three lines of context, /dev/null for a new or a
// deleted file, and the marker for a last line without a newline.
func TestARefusedPushsPatchIsAUnifiedDiff(t *testing.T) {
	for name, c := range map[string]struct {
		before, after    string
		created, deleted bool
		want             string
	}{
		"changed": {
			before: "a\nb\nc\nd\ne\nf\ng\nh\n", after: "a\nb\nc\nd\nE\nf\ng\nh\n",
			want: "--- a/f.txt\n+++ b/f.txt\n@@ -2,7 +2,7 @@\n b\n c\n d\n-e\n+E\n f\n g\n h\n",
		},
		"added at the end": {
			before: "a\n", after: "a\nb\n",
			want: "--- a/f.txt\n+++ b/f.txt\n@@ -1,1 +1,2 @@\n a\n+b\n",
		},
		"created": {
			after: "new\n", created: true,
			want: "--- /dev/null\n+++ b/f.txt\n@@ -0,0 +1,1 @@\n+new\n",
		},
		"deleted": {
			before: "old\nline\n", deleted: true,
			want: "--- a/f.txt\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-old\n-line\n",
		},
		"newline added": {
			before: "a\nb", after: "a\nb\n",
			want: "--- a/f.txt\n+++ b/f.txt\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+b\n",
		},
		"unchanged": {before: "same\n", after: "same\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := filePatch("f.txt", c.before, c.after, c.created, c.deleted); got != c.want {
				t.Fatalf("patch =\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// A push names repository paths: an array, or that array as JSON text, each
// a clean relative path, at most 20.
func TestAPushsPathsAreCleanRepositoryPaths(t *testing.T) {
	got, err := pushPaths([]any{"ci/check.sh", "ci/check.sh", "README.md"}, "paths")
	if err != nil || len(got) != 2 || got[0] != "ci/check.sh" || got[1] != "README.md" {
		t.Fatalf("paths = %v, %v", got, err)
	}
	if got, err := pushPaths(`["a.go"]`, "paths"); err != nil || len(got) != 1 {
		t.Fatalf("JSON paths = %v, %v", got, err)
	}
	for _, bad := range []any{[]any{"../secret"}, []any{"/etc/passwd"}, []any{"a/../b"}, []any{"."}, []any{3}, "not json", map[string]any{}} {
		if _, err := pushPaths(bad, "paths"); err == nil {
			t.Fatalf("%v was taken", bad)
		}
	}
	many := make([]any, 21)
	for i := range many {
		many[i] = "f" + string(rune('a'+i))
	}
	if _, err := pushPaths(many, "paths"); err == nil {
		t.Fatal("21 paths were taken")
	}
}

// Git needs a mode header to represent the creation or removal of an empty
// file. A reader can apply both directions, including paths with spaces.
func TestPatchFallbackAppliesEmptyFileChanges(t *testing.T) {
	dir := t.TempDir()
	name := "empty marker"
	for _, create := range []bool{true, false} {
		cmd := exec.CommandContext(t.Context(), "git", "apply", "-")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(filePatch(name, "", "", create, !create))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("apply empty file change: %s: %v", out, err)
		}
		_, err := os.Stat(filepath.Join(dir, name))
		if (create && err != nil) || (!create && !os.IsNotExist(err)) {
			t.Fatalf("file after create=%t: %v", create, err)
		}
	}
}

func TestLargeFallbackCanBeReadBackForPublication(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	area := rootArea{root}
	for _, size := range []int{maxPushPatch + 1, MaxFileBytes + 1} {
		patch := strings.Repeat("x", size)
		message := savePushPatch(t.Context(), area, patch)
		_, paths, ok := strings.Cut(message, ": ")
		if !ok {
			t.Fatalf("missing paths: %s", message)
		}
		var got bytes.Buffer
		for _, path := range strings.Split(paths, ", ") {
			data, _, err := readSandbox(t.Context(), area, path)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(data)
		}
		if got.String() != patch {
			t.Fatalf("reassembled %d bytes, want %d", got.Len(), size)
		}
	}
}
