package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
)

// A development server that asks for its token is no longer anyone's who can
// reach the port.
func TestADevServerWithATokenAsksForIt(t *testing.T) {
	a := &Authn{Dev: &auth.Principal{Subject: "dev", Tenant: "default", Kind: auth.User}, DevToken: "s3cret"}
	ask := func(mod func(*http.Request)) error {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/me", nil)
		mod(r)
		_, err := a.verified(r)
		return err
	}
	for name, mod := range map[string]func(*http.Request){
		"nothing":        func(*http.Request) {},
		"a wrong token":  func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") },
		"a wrong cookie": func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "humagen_dev_8080", Value: "nope"}) },
		"another port's": func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "humagen_dev_9000", Value: "s3cret"}) },
	} {
		if err := ask(mod); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if err := ask(func(r *http.Request) { r.Header.Set("Authorization", "Bearer s3cret") }); err != nil {
		t.Errorf("the token: %v", err)
	}

	login := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.handleLogin(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/auth/login"+query, nil))
		return w
	}
	if w := login(""); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Errorf("a login with no token: %d, %v", w.Code, w.Result().Cookies())
	}
	if w := login("?token=nope"); w.Code != http.StatusUnauthorized {
		t.Errorf("a login with a wrong token: %d", w.Code)
	}
	w := login("?token=s3cret&return_to=https://elsewhere.example")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("the sign-in link: %d to %q", w.Code, w.Header().Get("Location"))
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v", cookie)
	}
	if err := ask(func(r *http.Request) { r.AddCookie(cookie) }); err != nil {
		t.Errorf("the cookie: %v", err)
	}
}
