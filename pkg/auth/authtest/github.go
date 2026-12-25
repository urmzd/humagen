package authtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// GitHub is a fake GitHub Enterprise Server: the token endpoint and the parts
// of the API a sign-in reads.
type GitHub struct {
	URL string

	mu sync.Mutex
	// ID, Login, Name and Type are who signs in next.
	ID                int64
	Login, Name, Type string
	// Memberships are their organizations, by login, with the state of each.
	Memberships map[string]string
	// Emails is the body of GET /user/emails, 403 when empty.
	Emails string
	// Codes the server gave, and what the client sent with each.
	Exchanged []map[string]string
	// Revoked are the tokens the client ended.
	Revoked []string
	issued  int
}

// NewGitHub starts a GitHub that stops when the test ends. Octocat, in the
// organization acme, signs in.
func NewGitHub(t testing.TB) *GitHub {
	t.Helper()
	g := &GitHub{ID: 583231, Login: "octocat", Name: "The Octocat", Type: "User", Memberships: map[string]string{"Acme": "active"}}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	g.URL = srv.URL

	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		_ = r.ParseForm()
		form := map[string]string{}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		g.Exchanged = append(g.Exchanged, form)
		if form["code"] != "the-code" || form["code_verifier"] == "" || form["client_secret"] == "" {
			writeJSON(w, map[string]string{"error": "bad_verification_code"})
			return
		}
		g.issued++
		writeJSON(w, map[string]string{"access_token": "ghu_" + strconv.Itoa(g.issued), "token_type": "bearer"})
	})
	api := func(pattern string, answer func(w http.ResponseWriter, r *http.Request)) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api/v3"+path, func(w http.ResponseWriter, r *http.Request) {
			g.mu.Lock()
			defer g.mu.Unlock()
			if token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); r.Method == http.MethodGet &&
				(!strings.HasPrefix(token, "ghu_") || contains(g.Revoked, token)) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			answer(w, r)
		})
	}
	api("GET /user", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"id": g.ID, "login": g.Login, "name": g.Name, "type": g.Type})
	})
	api("GET /user/memberships/orgs", func(w http.ResponseWriter, _ *http.Request) {
		out := []any{}
		for org, state := range g.Memberships {
			out = append(out, map[string]any{"state": state, "organization": map[string]string{"login": org}})
		}
		writeJSON(w, out)
	})
	api("GET /user/emails", func(w http.ResponseWriter, _ *http.Request) {
		if g.Emails == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(g.Emails))
	})
	api("DELETE /applications/{client}/token", func(w http.ResponseWriter, r *http.Request) {
		if _, secret, ok := r.BasicAuth(); !ok || secret == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Token string `json:"access_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.Revoked = append(g.Revoked, body.Token)
		w.WriteHeader(http.StatusNoContent)
	})
	return g
}

// Set changes who signs in next.
func (g *GitHub) Set(change func(*GitHub)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change(g)
}

func contains(list []string, s string) bool {
	for _, have := range list {
		if have == s {
			return true
		}
	}
	return false
}
