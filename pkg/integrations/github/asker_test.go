package github_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/connectors/mention"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/integrations/github"
)

// The login the host admitted a delivery for rides on the event it raises,
// and only that login: a delivery the host named nobody for raises an event
// that names nobody.
func TestTheAdmittedAskerRidesOnTheEvent(t *testing.T) {
	c, tags := start(t, github.Config{Agents: mention.NewNames("docs-bot")})
	for _, tc := range []struct{ delivery, asker string }{
		{"a1f2e3c4-0000-1111-2222-333344445555", "maintainer"},
		{"a1f2e3c4-0000-1111-2222-333344445556", ""},
	} {
		r := deliver(t, "issue_comment", tc.delivery, issueComment)
		if tc.asker != "" {
			r = r.WithContext(github.WithAsker(r.Context(), tc.asker))
		}
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %q", w.Code, w.Body.String())
		}
		if got := wire.Meta(receive(t, tags))[wire.MetaGitHubAsker]; got != tc.asker {
			t.Fatalf("the event names %q as its asker, want %q", got, tc.asker)
		}
	}
}
