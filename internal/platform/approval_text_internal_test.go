package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeSpanHoldsAnyBackticks(t *testing.T) {
	for in, want := range map[string]string{
		"ls **":       "`ls **`",
		"echo `date`": "`` echo `date` ``",
		"a ``b`` c":   "```a ``b`` c```",
	} {
		if got := codeSpan(in); got != want {
			t.Errorf("codeSpan(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHidesText(t *testing.T) {
	for _, s := range []string{"echo ok\u3164\u3164; rm x", "a\u202eb", "a\u200bb", "a\u00a0b", "a\u2800b", "a\ufe0fb", "a\rb", "a\x1b[2Kb", "echo {{time:2026-01-01T00:00:00Z}}"} {
		if !hidesText(s) {
			t.Errorf("%q was taken", s)
		}
	}
	for _, s := range []string{"git commit -m 'Ünïcode 日本語'", "a\n\tb", "helm template {{ .Values }}"} {
		if hidesText(s) {
			t.Errorf("%q was refused", s)
		}
	}
}

// An approved command runs no program a sandboxed command could have written.
func TestOutsidePathLeavesOutTheSessionDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, tools := filepath.Join(root, "project"), filepath.Join(root, "tools")
	for _, d := range []string{filepath.Join(dir, "node_modules", ".bin"), tools} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(dir, "node_modules", ".bin"), link); err != nil {
		t.Fatal(err)
	}
	in := strings.Join([]string{"node_modules/.bin", ".", "", dir, filepath.Join(dir, "node_modules", ".bin"), link, filepath.Join(root, "missing"), tools}, string(os.PathListSeparator))
	if got := outsidePath(in, dir); got != tools {
		t.Fatalf("outsidePath = %q, want %q", got, tools)
	}
	for _, none := range []string{"", ".", dir, "bin" + string(os.PathListSeparator) + link} {
		if got := outsidePath(none, dir); got != systemPath {
			t.Errorf("outsidePath(%q) = %q, want the system's own", none, got)
		}
	}
}
