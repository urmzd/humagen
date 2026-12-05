package repoguidance

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/saige/agent/projectcontext"
	"github.com/urmzd/saige/orchestration/connectors/github"
)

const defaultCommit = "0123456789abcdef0123456789abcdef01234567"

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDiscoverGitHubPinsDefaultBranch(t *testing.T) {
	const content = "Use the default branch guidance."
	const repo = "/repos/Acme/Web"
	blobID := strings.Repeat("a", 40)
	wantPaths := []string{
		repo,
		repo + "/git/ref/heads/trunk",
		repo + "/git/trees/" + defaultCommit + "?recursive=1",
		repo + "/git/blobs/" + blobID,
	}
	responses := map[string]any{
		wantPaths[0]: map[string]string{"default_branch": "trunk"},
		wantPaths[1]: map[string]any{"object": map[string]string{"sha": defaultCommit}},
		wantPaths[2]: github.Tree{Entries: []github.TreeEntry{
			{Path: "AGENTS.md", Mode: "100644", Type: "blob", SHA: blobID, Size: int64(len(content))},
			{Path: "CLAUDE.md", Mode: "100644", Type: "blob", SHA: strings.Repeat("b", 40), Size: 6},
		}},
		wantPaths[3]: map[string]any{"size": len(content), "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))},
	}
	for _, n := range []int{0, 42} {
		t.Run(fmt.Sprintf("issue number %d", n), func(t *testing.T) {
			var paths []string
			var deadline time.Time
			api := github.NewHTTPAPIAt("https://github.test", "test-token", &http.Client{
				Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
					path := req.URL.RequestURI()
					paths = append(paths, path)
					got, ok := req.Context().Deadline()
					if !ok || time.Until(got) > githubReadTimeout {
						t.Errorf("request %s has no bounded deadline", path)
					}
					if deadline.IsZero() {
						deadline = got
					} else if !deadline.Equal(got) {
						t.Errorf("request %s changed the discovery deadline", path)
					}
					v, ok := responses[path]
					if !ok || req.Method != http.MethodGet {
						return nil, fmt.Errorf("unexpected request %s %s", req.Method, path)
					}
					data, err := json.Marshal(v)
					if err != nil {
						return nil, err
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
				}),
			})
			ref := github.Ref{Owner: "Acme", Repo: "Web", Number: n}
			m, err := DiscoverGitHub(t.Context(), api, ref, projectcontext.WithFormats(projectcontext.FormatAgentsMD))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(paths, wantPaths) {
				t.Fatalf("requests = %v, want %v", paths, wantPaths)
			}
			if m.Origin != (projectcontext.Origin{Repository: "github.com/acme/web", Ref: defaultCommit, Reader: "github-tree"}) ||
				len(m.Instructions) != 1 || m.Instructions[0].Text != content || m.Digest == "" {
				t.Fatalf("manifest = %+v", m)
			}
		})
	}
}

func fixtureCheckout(t *testing.T) projectcontext.Manifest {
	t.Helper()
	files := fstest.MapFS{
		"AGENTS.md": {Data: []byte("Use the checked-out guidance.")},
		".agents/skills/example/SKILL.md": {
			Data: []byte("---\nname: example\ndescription: Example skill.\n---\nUse the reference."),
		},
		".agents/skills/example/references/guide.md": {Data: []byte("Pinned reference.")},
	}
	m, err := DiscoverCheckout(t.Context(), files, projectcontext.Origin{
		Repository: "github.com/acme/web", Ref: defaultCommit, Reader: "caller value",
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Origin.Reader != "checkout" || len(m.Instructions) != 1 || len(m.Skills) != 1 || m.Skills[0].Package.Trusted {
		t.Fatalf("checkout manifest = %+v", m)
	}
	return m
}

func TestDiscoverCheckoutNeedsImmutableCommit(t *testing.T) {
	origin := projectcontext.Origin{Repository: "github.com/acme/web", Ref: "main"}
	if _, err := DiscoverCheckout(t.Context(), fstest.MapFS{}, origin); err == nil {
		t.Fatal("checkout accepted a moving reference")
	}
}

func TestSnapshotRoundTripAndTenantIsolation(t *testing.T) {
	store := blob.NewMemory()
	m := fixtureCheckout(t)
	pin, err := Save(t.Context(), store, "tenant-a", m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load(t.Context(), store, "tenant-a", pin)
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := got.Skills[0].Package.ReadResource("references/guide.md", 100)
	if err != nil || string(data) != "Pinned reference." {
		t.Fatalf("resource = %q, err = %v", data, err)
	}
	if got.Origin != m.Origin || got.Digest != m.Digest || got.Skills[0].Package.Trusted {
		t.Fatalf("loaded manifest = %+v", got)
	}
	if again, err := Save(t.Context(), store, "tenant-a", got); err != nil || again != pin {
		t.Fatalf("round-trip pin = %+v, err = %v, want %+v", again, err, pin)
	}
	if _, err := Load(t.Context(), store, "tenant-b", pin); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("cross-tenant load err = %v, want not found", err)
	}

	m.Origin.Ref = strings.Repeat("b", 40)
	other, err := Save(t.Context(), store, "tenant-a", m)
	if err != nil || other.SHA256 == pin.SHA256 {
		t.Fatalf("different ref pin = %+v, err = %v", other, err)
	}
	if _, err := Load(t.Context(), store, "tenant-a", pin); err != nil {
		t.Fatalf("a second ref displaced the original pin: %v", err)
	}
}

func TestSnapshotRejectsCorruptionAndMismatchedPins(t *testing.T) {
	store := blob.NewMemory()
	m := fixtureCheckout(t)
	pin, err := Save(t.Context(), store, "tenant-a", m)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := store.Get(t.Context(), "tenant-a", pin.key())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	badDigest := pin
	badDigest.Digest = "sha256:" + strings.Repeat("d", 64)
	if _, err := store.Put(t.Context(), "tenant-a", badDigest.key(), bytes.NewReader(saved), maxSnapshotBytes); err != nil {
		t.Fatal(err)
	}
	badRepo := pin
	badRepo.Repository = "github.com/acme/elsewhere"
	badRef := pin
	badRef.Ref = strings.Repeat("a", 40)
	for _, mismatched := range []Pin{badDigest, badRepo, badRef} {
		if _, err := Load(t.Context(), store, "tenant-a", mismatched); !errors.Is(err, ErrIntegrity) {
			t.Fatalf("load with pin %+v: %v, want integrity error", mismatched, err)
		}
	}

	// The returned metadata may match even if the bytes do not.
	if _, err := Load(t.Context(), damagedStore{Store: store}, "tenant-a", pin); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("load corrupt bytes: %v, want integrity error", err)
	}
}

type damagedStore struct{ blob.Store }

func (s damagedStore) Get(ctx context.Context, tenant, key string) (io.ReadCloser, blob.Info, error) {
	r, info, err := s.Store.Get(ctx, tenant, key)
	if err != nil {
		return nil, blob.Info{}, err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, blob.Info{}, err
	}
	data[0] = ' '
	return io.NopCloser(bytes.NewReader(data)), info, nil
}
