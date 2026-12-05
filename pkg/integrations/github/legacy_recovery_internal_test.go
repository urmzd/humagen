package github

import (
	"strings"
	"testing"

	"github.com/urmzd/saige/orchestration/address"
	transport "github.com/urmzd/saige/orchestration/connectors/github"
	"github.com/urmzd/saige/orchestration/deliverystate"
	"github.com/urmzd/saige/orchestration/event"
)

// A review posted by the code from before reviews read as prose, whose
// receipt was not kept, is recovered in that layout after the deploy: it is
// receipted, its finding stays mapped, and nothing is posted again.
func TestAReviewPostedInTheEarlierLayoutIsRecovered(t *testing.T) {
	api := transport.NewFake()
	ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 7}
	sha := strings.Repeat("a", 40)
	snapshot := transport.Context{Files: []transport.ContextFile{{Filename: "a.go", Patch: "@@ -1 +1 @@\n-old\n+new"}}}
	snapshot.Subject.Head.SHA = sha
	if err := api.SeedContext(ref, snapshot); err != nil {
		t.Fatal(err)
	}
	target := address.MustParse("github://acme/repo/pull/7").WithParam("head_sha", sha)
	text := `{"format":"humagen.review.v2","title":"Review","verdict":"request_changes","scope":{"commit":"` + sha + `"},"summary":"One bug.","findings":[{"id":"f1","severity":"error","title":"Wrong value","suggestion":"Return the old value","evidence":[{"observation":"It returns new","source":"a.go:1","step":"test-1"}],"prompt":"Fix it","location":{"path":"a.go","line":1}}]}`
	env := event.Envelope{Tenant: "tenant", Run: "run", Seq: 1, Channel: target.String(), Type: event.TypeCompleted, Data: event.Completed{Text: text}}
	store := deliverystate.NewMemory()
	deliver := func(scope string, legacy bool) error {
		c, err := New(Config{DeliveredReview: answerReviewIn, API: api, Tenant: "tenant", Login: "humagen[bot]", AppID: 9001, DeliveryState: store, DeliveryScope: scope, legacyPosts: legacy})
		if err != nil {
			t.Fatal(err)
		}
		return c.Deliver(t.Context(), target, env)
	}
	if err := deliver("before-deploy", true); err != nil {
		t.Fatal(err)
	}
	posted := api.SubmittedReviews()
	if len(posted) != 1 || !strings.Contains(posted[0].Review.Body, "| Level |") {
		t.Fatalf("the earlier layout was not posted: %+v", posted)
	}
	if err := deliver("after-deploy", false); err != nil {
		t.Fatalf("the earlier review was not recovered: %v", err)
	}
	if n := len(api.SubmittedReviews()); n != 1 {
		t.Fatalf("recovery posted again: %d reviews", n)
	}
	// Recorded as posted in the current layout, the same review no longer
	// matches: the record, not a guess, picks the layout.
	if _, _, err := newLayouts(Config{DeliveryState: store}).markArrow(transport.View{Tenant: "tenant", RunID: "run", Channel: target.String()}, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := deliver("after-deploy-again", false); err == nil {
		t.Fatal("a review in the earlier layout was recovered as the current one")
	}
}

// A review posted in the prose layout from before reviews carried the
// agent's mark is recovered without the mark, and the record picks which.
func TestAReviewPostedBeforeTheAgentMarkIsRecovered(t *testing.T) {
	api := transport.NewFake()
	ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 7}
	sha := strings.Repeat("a", 40)
	snapshot := transport.Context{Files: []transport.ContextFile{{Filename: "a.go", Patch: "@@ -1 +1 @@\n-old\n+new"}}}
	snapshot.Subject.Head.SHA = sha
	if err := api.SeedContext(ref, snapshot); err != nil {
		t.Fatal(err)
	}
	target := address.MustParse("github://acme/repo/pull/7").WithParam("head_sha", sha)
	text := `{"format":"humagen.review.v2","title":"Review","verdict":"comment","scope":{"commit":"` + sha + `"},"summary":"Looked.","findings":[]}`
	env := event.Envelope{Tenant: "tenant", Agent: "gatekeeper", Run: "run", Seq: 1, Channel: target.String(), Type: event.TypeCompleted, Data: event.Completed{Text: text}}
	store := deliverystate.NewMemory()
	deliver := func(scope string, unmarked bool) error {
		c, err := New(Config{DeliveredReview: answerReviewIn, API: api, Tenant: "tenant", Login: "humagen[bot]", AppID: 9001, DeliveryState: store, DeliveryScope: scope, unmarkedPosts: unmarked})
		if err != nil {
			t.Fatal(err)
		}
		return c.Deliver(t.Context(), target, env)
	}
	if err := deliver("before-deploy", true); err != nil {
		t.Fatal(err)
	}
	if posted := api.SubmittedReviews(); len(posted) != 1 || strings.Contains(posted[0].Review.Body, "humagen.review.agent") {
		t.Fatalf("the unmarked layout was not posted: %+v", posted)
	}
	if err := deliver("after-deploy", false); err != nil {
		t.Fatalf("the unmarked review was not recovered: %v", err)
	}
	if n := len(api.SubmittedReviews()); n != 1 {
		t.Fatalf("recovery posted again: %d reviews", n)
	}
	if _, _, err := newLayouts(Config{DeliveryState: store}).markArrow(transport.View{Tenant: "tenant", RunID: "run", Channel: target.String()}, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := deliver("after-deploy-again", false); err == nil {
		t.Fatal("an unmarked review was recovered as a marked one")
	}
}

// A review posted with the session footer under it, from before reviews
// linked by arrow, is recovered after the deploy with the link it was
// posted with, even when GitHub posts no longer link to the console. A
// review posted with the arrow is recovered with the link its record
// names, whatever the link is by then.
func TestAReviewPostedWithTheFooterIsRecovered(t *testing.T) {
	sha := strings.Repeat("a", 40)
	target := address.MustParse("github://acme/repo/pull/7").WithParam("head_sha", sha)
	text := `{"format":"humagen.review.v2","title":"Review","verdict":"comment","scope":{"commit":"` + sha + `"},"summary":"Looked.","findings":[]}`
	env := event.Envelope{Tenant: "tenant", Agent: "gatekeeper", Run: "run", Seq: 1, Channel: target.String(), Type: event.TypeCompleted, Data: event.Completed{Text: text}}
	console := func(transport.View) string { return "https://humagen.example/sessions/s_1" }
	none := func(transport.View) string { return "" }
	for name, c := range map[string]struct {
		footer        bool
		before, after Config
		want          string
	}{
		"the footer, links now off": {footer: true, before: Config{SessionLink: console}, after: Config{SessionLink: none, PostedSessionLink: console}, want: "<sub>[View the session in Humagen ↗](https://humagen.example/sessions/s_1)</sub>"},
		"the arrow, links now off":  {before: Config{SessionLink: console}, after: Config{SessionLink: none, PostedSessionLink: console}, want: "Looked. [↗](https://humagen.example/sessions/s_1)"},
		"no arrow, links now on":    {before: Config{SessionLink: none}, after: Config{SessionLink: console}, want: "Looked."},
	} {
		t.Run(name, func(t *testing.T) {
			api := transport.NewFake()
			ref := transport.Ref{Owner: "acme", Repo: "repo", Number: 7}
			snapshot := transport.Context{Files: []transport.ContextFile{{Filename: "a.go", Patch: "@@ -1 +1 @@\n-old\n+new"}}}
			snapshot.Subject.Head.SHA = sha
			if err := api.SeedContext(ref, snapshot); err != nil {
				t.Fatal(err)
			}
			store := deliverystate.NewMemory()
			deliver := func(scope string, cfg Config, footer bool) error {
				cfg.API, cfg.Tenant, cfg.Login, cfg.AppID, cfg.DeliveryState, cfg.DeliveryScope, cfg.footerPosts, cfg.DeliveredReview = api, "tenant", "humagen[bot]", 9001, store, scope, footer, answerReviewIn
				conn, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				return conn.Deliver(t.Context(), target, env)
			}
			if err := deliver("before-deploy", c.before, c.footer); err != nil {
				t.Fatal(err)
			}
			posted := api.SubmittedReviews()
			if len(posted) != 1 || !strings.Contains(posted[0].Review.Body, c.want) || (c.want == "Looked." && strings.Contains(posted[0].Review.Body, "↗")) {
				t.Fatalf("posted %+v, want %q in it", posted, c.want)
			}
			if err := deliver("after-deploy", c.after, false); err != nil {
				t.Fatalf("the review was not recovered: %v", err)
			}
			if n := len(api.SubmittedReviews()); n != 1 {
				t.Fatalf("recovery posted again: %d reviews", n)
			}
		})
	}
}
