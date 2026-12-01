package github

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	transport "github.com/urmzd/saige/flow/connectors/github"
)

func transportLimits() transport.CheckoutLimits { return transport.CheckoutLimits{} }

const (
	repoSHA      = "abcdefabcdefabcdefabcdefabcdefabcdefabcd"
	broadToken   = "ghs_installation_wide"
	narrowToken  = "ghs_one_repository_read_only"
	installation = "987654"
)

// mintServer is GitHub minting installation tokens and serving one
// repository's archive. answer, when set, replaces the narrow token's
// response body.
type mintServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []map[string]any
	answer   string
	status   int
	seen     []string // Authorization of each repository request
}

func newMintServer(t *testing.T) *mintServer {
	s := &mintServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/"+installation+"/access_tokens":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			s.requests = append(s.requests, body)
			if body["repositories"] == nil {
				_, _ = io.WriteString(w, `{"token":"`+broadToken+`","expires_at":"2099-01-01T00:00:00Z"}`)
				return
			}
			if s.status != 0 {
				w.WriteHeader(s.status)
				_, _ = io.WriteString(w, `{"message":"There is at least one repository that does not exist or is not accessible to the parent installation."}`)
				return
			}
			if s.answer != "" {
				_, _ = io.WriteString(w, s.answer)
				return
			}
			_, _ = io.WriteString(w, `{"token":"`+narrowToken+`","expires_at":"2099-01-01T00:00:00Z","permissions":{"contents":"read","metadata":"read"},"repository_selection":"selected","repositories":[{"name":"web"}]}`)
		case r.URL.Path == "/repos/acme/web":
			s.seen = append(s.seen, r.Header.Get("Authorization"))
			_, _ = io.WriteString(w, `{"default_branch":"main"}`)
		case strings.HasPrefix(r.URL.Path, "/repos/acme/web/"):
			s.seen = append(s.seen, r.Header.Get("Authorization"))
			switch {
			case strings.HasPrefix(r.URL.Path, "/repos/acme/web/commits/"):
				_, _ = io.WriteString(w, repoSHA)
			case r.URL.Path == "/repos/acme/web/tarball/"+repoSHA:
				http.Redirect(w, r, "/_codeload/acme/web/"+repoSHA+"?token=signed", http.StatusFound)
			default:
				http.NotFound(w, r)
			}
		case strings.HasPrefix(r.URL.Path, "/_codeload/"):
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			_ = tw.WriteHeader(&tar.Header{Name: "top/README.md", Typeflag: tar.TypeReg, Mode: 0o644, Size: 6})
			_, _ = io.WriteString(tw, "# web\n")
			_ = tw.Close()
			_ = gz.Close()
			_, _ = w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func appAPI(t *testing.T, s *mintServer) *HTTPAPI {
	t.Helper()
	_, key := generateTestRSAKeyPEM(t, false)
	api, err := NewAppHTTPAPIAt(s.URL, AppConfig{AppID: "42", InstallationID: installation, PrivateKey: key, HTTPClient: s.Client(), Clock: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return api
}

// A repository reader's token is asked for one repository, with read
// permissions alone, and the reader sends that token, never the
// installation's own. What it checks out holds no token.
func TestARepositoryReaderHoldsATokenForThatRepositoryAlone(t *testing.T) {
	s := newMintServer(t)
	reader, err := appAPI(t, s).RepoReader(t.Context(), "acme", "web")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.requests) != 1 {
		t.Fatalf("minted %d tokens", len(s.requests))
	}
	got, _ := json.Marshal(s.requests[0])
	if string(got) != `{"permissions":{"contents":"read","metadata":"read"},"repositories":["web"]}` {
		t.Fatalf("asked for %s", got)
	}
	if strings.Contains(string(got), "write") {
		t.Fatal("a repository reader asked for a write permission")
	}
	sha, err := reader.ResolveCommit(t.Context(), "acme", "web", "")
	if err != nil || sha != repoSHA {
		t.Fatalf("resolve = %q, %v", sha, err)
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if _, err := reader.Checkout(t.Context(), "acme", "web", sha, root, transportLimits()); err != nil {
		t.Fatal(err)
	}
	for _, a := range s.seen {
		if a != "Bearer "+narrowToken {
			t.Fatalf("a repository request was sent %q", a)
		}
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(narrowToken)) || bytes.Contains(b, []byte(broadToken)) {
				t.Errorf("%s holds a token", p)
			}
		}
		return nil
	})
}

// GitHub never widens a token it was asked to narrow; if an answer ever
// did, the token is not used.
func TestATokenWiderThanAskedIsRefused(t *testing.T) {
	for name, answer := range map[string]string{
		"write":         `{"token":"x","permissions":{"contents":"write","metadata":"read"},"repositories":[{"name":"web"}]}`,
		"more":          `{"token":"x","permissions":{"contents":"read","metadata":"read","pull_requests":"read"},"repositories":[{"name":"web"}]}`,
		"all":           `{"token":"x","permissions":{"contents":"read"},"repository_selection":"all","repositories":[{"name":"web"}]}`,
		"another":       `{"token":"x","permissions":{"contents":"read"},"repositories":[{"name":"api"}]}`,
		"two":           `{"token":"x","permissions":{"contents":"read"},"repositories":[{"name":"web"},{"name":"api"}]}`,
		"none":          `{"token":"x","permissions":{"contents":"read"}}`,
		"expired":       `{"token":"x","expires_at":"2001-01-01T00:00:00Z","permissions":{"contents":"read"},"repositories":[{"name":"web"}]}`,
		"empty":         `{"token":"","repositories":[{"name":"web"}]}`,
		"malformed":     `{"token":`,
		"spaced tokens": `{"token":"a b","permissions":{"contents":"read"},"repositories":[{"name":"web"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newMintServer(t)
			s.answer = answer
			if _, err := appAPI(t, s).RepoReader(t.Context(), "acme", "web"); err == nil {
				t.Fatal("the token was used")
			}
		})
	}
}

func TestARepositoryTheInstallationDoesNotCoverIsRefused(t *testing.T) {
	s := newMintServer(t)
	s.status = http.StatusUnprocessableEntity
	if _, err := appAPI(t, s).RepoReader(t.Context(), "acme", "secret"); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("err = %v, want not covered", err)
	}
}

func TestAClientThatIsNoAppHasNoRepositoryReader(t *testing.T) {
	if _, err := NewHTTPAPI("ghp_person", nil).RepoReader(context.Background(), "acme", "web"); !errors.Is(err, ErrNotApp) {
		t.Fatalf("err = %v, want not an App", err)
	}
}
