package github

import (
	"errors"
	"strings"
	"testing"

	render "github.com/urmzd/saige/orchestration/connectors/github"
)

// firstFormatBody is a review in the first format's fields, as an agent
// whose prompt asks for humagen.github.review.v1 writes it: a summary,
// comments, findings with evidence and a prompt, and related links. It
// has no title, verdict, scope or finding ids.
const firstFormatBody = `{
  "summary": "The change adds a retry to webhook delivery. One problem: the last error is lost.",
  "comments": ["Tests were not run."],
  "findings": [
    {"severity": "error", "title": "Retry drops the last error", "suggestion": "Return the last error when the loop ends.", "evidence": [{"observation": "The loop returns nil after the last attempt.", "source": "internal/retry/retry.go:45"}], "prompt": "Fix the retry loop"},
    {"severity": "info", "title": "Backoff is fixed", "suggestion": "Consider jitter.", "evidence": [{"observation": "The delay is constant.", "source": "internal/retry/retry.go:30"}], "prompt": "Add jitter"}
  ],
  "related": [{"title": "Retries", "url": "https://example.test/retries"}]
}`

// The shapes production answers take for an agent whose prompt asks for
// the first format: the body under the format id as its one key (how
// Gemini answered 36 times), the body with format as a field (what the
// prompt asks for), fenced, and under the format's id from before the
// rename.
func firstFormatAnswers() map[string]string {
	withFormat := `{"format": "humagen.github.review.v1",` + strings.TrimPrefix(firstFormatBody, "{")
	return map[string]string{
		"wrapped under the format id":         `{"humagen.github.review.v1": ` + firstFormatBody + `}`,
		"wrapped and fenced":                  "```json\n{\"humagen.github.review.v1\": " + firstFormatBody + "}\n```",
		"wrapped, the body naming its format": `{"humagen.github.review.v1": ` + withFormat + `}`,
		"format as a field":                   withFormat,
		"the id from before the rename":       `{"format": "humagen.github.review.v1",` + strings.TrimPrefix(firstFormatBody, "{"),
	}
}

// A model's review in the first format, on a pull request whose head the
// host pinned, is checked as the v2 report delivery makes of it: scoped to
// the head, a comment verdict, a title and an id for each finding.
// ParseReview, which delivery reads with, keeps it in the first format:
// only the provenance check converts it (reviewText), so a text it did not
// see is never a v2 review. Rendered, it is a review either way, never an
// incomplete one.
func TestTheFirstFormatIsReadAsV2(t *testing.T) {
	head := strings.Repeat("d", 40)
	for name, answer := range firstFormatAnswers() {
		t.Run(name, func(t *testing.T) {
			if kept, ok := ParseReview(answer, head); !ok || !IsFirstFormat(kept.Format) {
				t.Fatalf("delivery's read converted or lost it: %+v", kept)
			}
			r, err := ParseAnswer(answer, head)
			if err != nil {
				t.Fatal(err)
			}
			if r.Format != ReviewFormatV2 || r.Verdict != "comment" || r.Title == "" || r.Scope == nil || r.Scope.Commit != head {
				t.Fatalf("not converted to v2: %+v", r)
			}
			if len(r.Findings) != 2 || r.Findings[0].ID == "" || r.Findings[0].ID == r.Findings[1].ID || len(r.Related) != 1 || len(r.Comments) != 1 {
				t.Fatalf("fields lost: %+v", r)
			}
			if _, err := FormatReview(r); err != nil {
				t.Fatal(err)
			}
			v := render.View{Agent: "reviewer", Channel: "github://acme/webhooks/pull/7?head_sha=" + head, Status: render.StatusDone, Text: answer}
			if body := RenderReview(v); strings.Contains(body, "incomplete") || !strings.Contains(body, "Retry drops the last error") {
				t.Fatal(body)
			}
		})
	}
}

// Without a pinned head the first format stays as written and renders as
// it always did: there is no commit to scope a v2 report to.
func TestTheFirstFormatWithoutAHeadStaysAsWritten(t *testing.T) {
	for name, answer := range firstFormatAnswers() {
		t.Run(name, func(t *testing.T) {
			r, ok := ParseReview(answer, "")
			if !ok || !IsFirstFormat(r.Format) || r.Scope != nil {
				t.Fatalf("%+v", r)
			}
			if body := RenderReview(render.View{Agent: "reviewer", Status: render.StatusDone, Text: answer}); !strings.Contains(body, "Retry drops the last error") {
				t.Fatal(body)
			}
		})
	}
}

// Only the first format's id unwraps. Its fields without an id, an
// unknown wrapper, a wrapper beside other keys, and a body naming another
// format are not reviews.
func TestOnlyTheFirstFormatsIDUnwraps(t *testing.T) {
	head := strings.Repeat("d", 40)
	for name, answer := range map[string]string{
		"the fields without an id":        firstFormatBody,
		"the fields beside a version":     `{"version": "1",` + strings.TrimPrefix(firstFormatBody, "{"),
		"an unknown wrapper":              `{"review": ` + firstFormatBody + `}`,
		"the v2 id as a wrapper":          `{"humagen.review.v2": ` + firstFormatBody + `}`,
		"a wrapper beside another key":    `{"humagen.github.review.v1": ` + firstFormatBody + `, "note": "x"}`,
		"a body naming another format":    `{"humagen.github.review.v1": {"format": "custom.data", "summary": "S", "findings": []}}`,
		"a wrapper around something else": `{"humagen.github.review.v1": "Looks good"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if r, ok := ParseReview(answer, head); ok {
				t.Fatalf("read as a review: %+v", r)
			}
		})
	}
}

// A model's own answer is scoped to the head the host pinned. A commit it
// wrote that is the pinned head is accepted. Another commit never replaces
// the head: the report stays scoped to the head, and the answer is refused
// as naming another commit. With no head pinned, the model's commit is
// dropped, so the report is not pinned at all.
func TestAModelsCommitNeverOverridesThePinnedHead(t *testing.T) {
	head := strings.Repeat("b", 40)
	written := func(commit string) string {
		return `{"format":"humagen.review.v2","title":"T","verdict":"comment","scope":{"commit":"` + commit + `"},"summary":"S","findings":[]}`
	}
	r, err := ParseAnswer(written(head), head)
	if err != nil || r.Scope == nil || r.Scope.Commit != head {
		t.Fatalf("the pinned head was refused: %+v %v", r, err)
	}
	if _, err := FormatReview(r); err != nil {
		t.Fatal(err)
	}
	r, err = ParseAnswer(written(strings.ToUpper(head)), head)
	if err != nil || r.Scope.Commit != head {
		t.Fatalf("the pinned head in capitals was refused: %+v %v", r, err)
	}
	other := strings.Repeat("c", 40)
	r, err = ParseAnswer(written(other), head)
	if !errors.Is(err, ErrOtherCommit) || r.Scope == nil || r.Scope.Commit != head {
		t.Fatalf("another commit was not refused, or replaced the head: %+v %v", r, err)
	}
	r, err = ParseAnswer(written(other), "")
	if err != nil || r.Scope != nil {
		t.Fatalf("the model's commit stood without a pinned head: %+v %v", r, err)
	}
	if _, err := FormatReview(r); err == nil {
		t.Fatal("a review the host did not pin passed")
	}
	if _, err := ParseAnswer("Which repository is pull request 541 in?", head); !errors.Is(err, ErrNotReview) {
		t.Fatalf("a question read as a review: %v", err)
	}
}
