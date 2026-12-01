package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/sessionlinks"
)

// page reports a request a browser makes to open a page outside the API,
// such as a link posted outside the console (GET /go/...): one that
// accepts HTML. Without a sign-in it is sent to sign in (signIn), where a
// request of the API, or of a script, is answered 401.
func page(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		!strings.HasPrefix(r.URL.Path, "/api/") && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// signIn sends a browser to sign in, and back to the page it asked for
// after.
func signIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/auth/login?return_to="+url.QueryEscape(r.URL.Path), http.StatusFound)
}

// openLink opens a link of kind posted outside the console: to the
// console's page of the session or alert its token names, for a caller who
// may read it. Anything else is not found, alike, so the link says nothing
// of whether what it names exists. The answer is never cached: it depends
// on who asks.
func (s *Server) openLink(kind sessionlinks.Kind) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		to, err := s.P.OpenLink(who, kind, r.PathValue("token"))
		if err != nil {
			notFound(w)
			return
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
}
