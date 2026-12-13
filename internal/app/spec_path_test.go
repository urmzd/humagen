package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// specHome is a home directory for specPathIn: its environment, its older
// config location (the macOS one) and the two spec files.
type specHome struct {
	env            map[string]string
	shared, legacy string
}

func newSpecHome(t *testing.T) specHome {
	home := t.TempDir()
	return specHome{
		env:    map[string]string{"HOME": home},
		shared: filepath.Join(home, ".config", "humagen", "humagen.yaml"),
		legacy: filepath.Join(home, "Library", "Application Support", "humagen", "humagen.yaml"),
	}
}

func (h specHome) path() string {
	return specPathIn(func(k string) string { return h.env[k] }, func() (string, error) {
		return filepath.Dir(filepath.Dir(h.legacy)), nil
	})
}

func TestSpecPathIsInTheSharedConfigHome(t *testing.T) {
	t.Run("no file anywhere", func(t *testing.T) {
		h := newSpecHome(t)
		if got := h.path(); got != h.shared {
			t.Fatalf("got %s, want %s", got, h.shared)
		}
	})
	t.Run("a file only in the older location is kept there", func(t *testing.T) {
		h := newSpecHome(t)
		writeSpecFile(t, h.legacy)
		if got := h.path(); got != h.legacy {
			t.Fatalf("got %s, want %s", got, h.legacy)
		}
	})
	t.Run("a file in both reads the shared one", func(t *testing.T) {
		h := newSpecHome(t)
		writeSpecFile(t, h.legacy)
		writeSpecFile(t, h.shared)
		if got := h.path(); got != h.shared {
			t.Fatalf("got %s, want %s", got, h.shared)
		}
	})
	t.Run("XDG_CONFIG_HOME", func(t *testing.T) {
		h := newSpecHome(t)
		xdg := t.TempDir()
		h.env["XDG_CONFIG_HOME"] = xdg
		if got, want := h.path(), filepath.Join(xdg, "humagen", "humagen.yaml"); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	})
	t.Run("a relative XDG_CONFIG_HOME is ignored", func(t *testing.T) {
		h := newSpecHome(t)
		h.env["XDG_CONFIG_HOME"] = "relative/dir"
		if got := h.path(); got != h.shared {
			t.Fatalf("got %s, want %s", got, h.shared)
		}
	})
	t.Run("HUMAGEN_HOME wins", func(t *testing.T) {
		h := newSpecHome(t)
		writeSpecFile(t, h.legacy)
		writeSpecFile(t, h.shared)
		h.env["HUMAGEN_HOME"] = filepath.Join(h.env["HOME"], "elsewhere")
		if got, want := h.path(), filepath.Join(h.env["HUMAGEN_HOME"], "humagen.yaml"); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	})
}

func TestSpecPathWithoutAnOperatingSystemConfigDirectory(t *testing.T) {
	home := t.TempDir()
	getenv := func(k string) string { return map[string]string{"HOME": home}[k] }
	none := func() (string, error) { return "", errors.New("no config directory") }
	if got, want := specPathIn(getenv, none), filepath.Join(home, ".config", "humagen", "humagen.yaml"); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func writeSpecFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBlockedSpecDoesNotRedirectToLegacy(t *testing.T) {
	h := newSpecHome(t)
	writeSpecFile(t, h.legacy)
	// A file in place of the shared directory makes lookup fail even as root.
	writeSpecFile(t, filepath.Dir(h.shared))
	if got := h.path(); got != h.shared {
		t.Fatalf("selected %s instead of surfacing the blocked path %s", got, h.shared)
	}
	t.Setenv("HUMAGEN_HOME", filepath.Dir(h.shared))
	if path, err := defaultSpec(); err == nil || path != "" {
		t.Fatalf("blocked default returned %q, %v", path, err)
	}
}

func TestBrokenConfigDirectoryDoesNotRedirectToLegacy(t *testing.T) {
	h := newSpecHome(t)
	writeSpecFile(t, h.legacy)
	if err := os.Symlink("missing", filepath.Join(h.env["HOME"], ".config")); err != nil {
		t.Fatal(err)
	}
	if got := h.path(); got != h.shared {
		t.Fatalf("dangling parent redirected lookup to %s", got)
	}
	t.Setenv("HUMAGEN_HOME", filepath.Dir(h.shared))
	if _, err := specPath(); err == nil {
		t.Fatal("expected an error for the dangling parent")
	}
}
