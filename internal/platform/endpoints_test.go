package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/spec"
)

func TestAnyOfAServersAddressesIsItsRoot(t *testing.T) {
	for _, c := range [][3]string{
		{KindOpenAI, "http://h:8000/v1/", "http://h:8000/v1"},
		{KindOpenAI, "http://h:8000/v1/chat/completions", "http://h:8000/v1"},
		{KindAnthropic, "http://h:11434", "http://h:11434"},
		{KindAnthropic, "https://h/api/v1", "https://h/api"},
		{KindAnthropic, "https://h/api/v1/messages", "https://h/api"},
		{KindGoogle, "http://h:4000/v1beta/", "http://h:4000"},
		{KindGoogle, "http://h:4000/gemini", "http://h:4000/gemini"},
		{KindOpenAI, "", ""},
	} {
		if got := apiRoot(c[0], c[1]); got != c[2] {
			t.Errorf("%s %s = %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

// A workspace's own server is reached in each of the three APIs, at the path
// that API uses. The server's own vendor keys never go to it.
func TestACompatibleServerIsReachedWithoutTheServersKeys(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GOOGLE_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(name, "operator-secret")
	}
	var seen []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		http.Error(w, `{"error":{"message":"stop"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()
	for kind, want := range map[string]struct{ base, path string }{
		KindOpenAI:    {srv.URL + "/x/v1", "/x/v1/chat/completions"},
		KindAnthropic: {srv.URL + "/x", "/x/v1/messages"},
		KindGoogle:    {srv.URL + "/x", "/x/v1beta/models/qwen3:streamGenerateContent"},
	} {
		for _, key := range []string{"", "own-key"} {
			seen = nil
			build := NewUnprotectedModels(nil, nil).WorkspaceModel(kind, "local", spec.ModelBlock{BaseURL: want.base}, keyIs(key))
			p, err := build(native.Spec{Name: "a", Model: "qwen3"})
			if err != nil {
				t.Fatal(err)
			}
			if out, err := p.Stream(t.Context(), sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{sdktypes.UserMsg(sdktypes.TextPart{Text: "hi"})})}); err == nil {
				for range out {
				}
			}
			if len(seen) == 0 || seen[0].URL.Path != want.path {
				t.Fatalf("%s asked %v, want %s", kind, seen, want.path)
			}
			sent := ""
			for name, values := range seen[0].Header {
				sent += name + "=" + strings.Join(values, ",") + "\n"
			}
			sent += seen[0].URL.RawQuery
			if strings.Contains(sent, "operator-secret") || (key != "") != strings.Contains(sent, "own-key") {
				t.Errorf("%s with key %q sent:\n%s", kind, key, sent)
			}
		}
	}
}

func TestFindModelsAsksAServerBeforeItIsSaved(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch {
		case r.Header.Get("Authorization") == "Bearer bad":
			http.Error(w, "no", http.StatusUnauthorized)
		case strings.HasPrefix(r.URL.Path, "/v1beta"):
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemma"}]}`))
		case strings.HasPrefix(r.URL.Path, "/moved"):
			http.Redirect(w, r, "/v1/models", http.StatusFound)
		default:
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen3"},{"id":"llama"},{"id":"qwen3"}]}`))
		}
	}))
	defer srv.Close()
	p, _ := configured(t, Config{})
	who := admin("acme")
	for kind, want := range map[string][]string{KindOpenAI: {"llama", "qwen3"}, KindAnthropic: {"llama", "qwen3"}, KindGoogle: {"gemma"}} {
		base := srv.URL
		if kind == KindOpenAI {
			base += "/v1"
		}
		got, err := p.FindModels(t.Context(), who, "", ModelProviderInput{Kind: kind, BaseURL: base})
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s = %v, %v", kind, got, err)
		}
	}
	if _, err := p.FindModels(t.Context(), who, "", ModelProviderInput{Kind: KindOpenAI, BaseURL: srv.URL + "/v1", Key: "bad"}); err == nil || strings.Contains(err.Error(), "bad") {
		t.Fatalf("a refused key: %v", err)
	}
	if _, err := p.FindModels(t.Context(), who, "", ModelProviderInput{Kind: KindOpenAI, BaseURL: srv.URL + "/moved"}); err == nil {
		t.Fatal("a redirect was followed")
	}
	if got := p.ModelProviders("acme"); len(got) != 0 {
		t.Fatalf("saved %v", got)
	}
	// A saved key is not sent to another address.
	if _, err := p.SetModelProvider(t.Context(), who, "local", ModelProviderInput{Kind: KindOpenAI, BaseURL: srv.URL + "/v1", Key: "bad"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.FindModels(t.Context(), who, "local", ModelProviderInput{Kind: KindOpenAI, BaseURL: srv.URL + "/v1"}); err == nil {
		t.Fatal("the saved key was not used")
	}
	if _, err := p.FindModels(t.Context(), who, "local", ModelProviderInput{Kind: KindOpenAI, BaseURL: srv.URL + "/other/v1"}); err != nil {
		t.Fatalf("the saved key was sent elsewhere: %v", err)
	}
}

func keyIs(key string) KeyFunc {
	return func(context.Context) (string, error) { return key, nil }
}
