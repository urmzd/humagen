package platform

import "testing"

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
