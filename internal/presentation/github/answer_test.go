package github

import (
	"encoding/json"
	"strings"
	"testing"

	render "github.com/urmzd/saige/orchestration/connectors/github"
)

// A structured review renders as a review, with the arrow to its session.
func TestAReviewCommentIsTheReviewAndItsSessionLink(t *testing.T) {
	encoded, _ := json.Marshal(testReport())
	for _, v := range []render.View{
		{Agent: "reviewer", Status: render.StatusRunning, Text: string(encoded[:80])},
		{Agent: "reviewer", Status: render.StatusDone, Text: string(encoded)},
	} {
		if got, want := RenderComment(v, "https://console.example/sessions/s_1"), WithSessionLink(RenderReview(v), "https://console.example/sessions/s_1"); got != want {
			t.Fatalf("a review rendered as\n%s\nwant\n%s", got, want)
		}
	}
}

// The arrow links only a plain http(s) address, and keeps its link whole.
func TestTheSessionArrowLinksOnlyAPlainAddress(t *testing.T) {
	v := render.View{Agent: "humagen", Status: render.StatusDone, Text: "Done."}
	for _, bad := range []string{"", "javascript:alert(1)", "https://user:pw@console.example/s", "/sessions/s_1"} {
		if body := RenderComment(v, bad); body != "Done." {
			t.Errorf("%q gave\n%s", bad, body)
		}
	}
	if body := RenderComment(v, "https://console.example/sessions/s_(1)"); body != "Done. [↗](https://console.example/sessions/s_%281%29)" {
		t.Errorf("a parenthesis broke the link:\n%s", body)
	}
}

// The arrow ends the answer's last line, as Slack's does, and is a line of
// its own after a block it would break or not show in. Hidden lines at the
// end stay last.
func TestTheSessionArrowEndsTheLastLine(t *testing.T) {
	const link = "https://console.example/sessions/s_1"
	const arrow = "[↗](https://console.example/sessions/s_1)"
	for name, c := range map[string]struct{ body, want string }{
		"a paragraph":                   {"It retries twice.", "It retries twice. " + arrow},
		"trailing space":                {"It retries twice.  \n\n", "It retries twice. " + arrow},
		"a list":                        {"Two things:\n\n- one\n- two", "Two things:\n\n- one\n- two " + arrow},
		"a numbered list":               {"1. one\n2. two", "1. one\n2. two " + arrow},
		"a quote":                       {"> quoted", "> quoted " + arrow},
		"a code fence":                  {"Run:\n\n```go\nx := 1\n```", "Run:\n\n```go\nx := 1\n```\n\n" + arrow},
		"a tilde fence":                 {"~~~\nx\n~~~", "~~~\nx\n~~~\n\n" + arrow},
		"an unclosed fence":             {"Run:\n\n```go\nx := 1", "Run:\n\n```go\nx := 1\n```\n\n" + arrow},
		"a fence in a fence":            {"````\n```\nx\n````", "````\n```\nx\n````\n\n" + arrow},
		"a table":                       {"| a | b |\n|---|---|\n| 1 | 2 |", "| a | b |\n|---|---|\n| 1 | 2 |\n\n" + arrow},
		"a table, no pipes":             {"a | b\n--- | ---\n1 | 2", "a | b\n--- | ---\n1 | 2\n\n" + arrow},
		"html":                          {"Evidence:\n\n<details><summary>Evidence</summary>\n\n- one\n\n</details>", "Evidence:\n\n<details><summary>Evidence</summary>\n\n- one\n\n</details>\n\n" + arrow},
		"a heading":                     {"## Done", "## Done\n\n" + arrow},
		"a rule":                        {"Done.\n\n---", "Done.\n\n---\n\n" + arrow},
		"indented code":                 {"Run:\n\n    x := 1", "Run:\n\n    x := 1\n\n" + arrow},
		"a hidden line":                 {"Done.\n\n<!-- humagen.review.v2 verdict=comment -->", "Done. " + arrow + "\n\n<!-- humagen.review.v2 verdict=comment -->"},
		"html, a hidden line":           {"</details>\n\n<!-- marker -->", "</details>\n\n" + arrow + "\n\n<!-- marker -->"},
		"only hidden lines":             {"<!-- marker -->", arrow + "\n\n<!-- marker -->"},
		"empty":                         {"", arrow},
		"unclosed details":              {"Intro\n\n<details>\n\nhidden text", "Intro\n\n<details>\n\nhidden text\n</details>\n\n" + arrow},
		"unclosed nested":               {"<div>\n<details><summary>More</summary>\n\ntext", "<div>\n<details><summary>More</summary>\n\ntext\n</details>\n</div>\n\n" + arrow},
		"raw html":                      {"<div>\ntext", "<div>\ntext\n</div>\n\n" + arrow},
		"an open comment":               {"Done.\n\n<!-- note\nmore", "Done.\n\n<!-- note\nmore\n-->\n\n" + arrow},
		"a closed comment":              {"Done.\n\n<!-- note\nmore -->\nAfter.", "Done.\n\n<!-- note\nmore -->\nAfter. " + arrow},
		"a fence in a quote":            {"> ```\n> code", "> ```\n> code\n> ```\n\n" + arrow},
		"a closed quote fence":          {"> ```\n> code\n> ```", "> ```\n> code\n> ```\n\n" + arrow},
		"inline html":                   {"Press <kbd>Ctrl</kbd> to stop.", "Press <kbd>Ctrl</kbd> to stop. " + arrow},
		"a tag in code":                 {"Fold it with `<details>`.", "Fold it with `<details>`. " + arrow},
		"a quoted fence in a fence":     {"```md\n> ```\n```", "```md\n> ```\n```\n\n" + arrow},
		"a quote fence, quote ended":    {"> ```\n> code\n\nAfter the quote.", "> ```\n> code\n\nAfter the quote. " + arrow},
		"a quote fence, quote lessened": {"> > ```\n> > code\n> After.", "> > ```\n> > code\n> After. " + arrow},
		"a tag in a fence":              {"```html\n<details>\n```\n\nDone.", "```html\n<details>\n```\n\nDone. " + arrow},
	} {
		if got := WithSessionLink(c.body, link); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, c.want)
		}
		if got := WithSessionLink(c.body, ""); got != c.body {
			t.Errorf("%s, no link: %q", name, got)
		}
	}
}

// A comment at the size limit keeps room for its arrow, within the
// smaller limit of a check run's summary, which the transport clamps.
func TestALongCommentKeepsItsArrow(t *testing.T) {
	const link = "https://console.example/sessions/s_1"
	v := render.View{Agent: "humagen", Status: render.StatusDone, Text: strings.Repeat("a", MaxBodyChars*2)}
	body := RenderComment(v, link)
	if len(body) > MaxRenderedChars || MaxRenderedChars > render.MaxBodyChars-1024 || !strings.HasSuffix(body, "[↗]("+link+")") {
		t.Fatalf("a long comment is %d bytes and ends %q", len(body), body[len(body)-80:])
	}
	v.Text = "```\n" + strings.Repeat("a\n", MaxBodyChars)
	body = RenderComment(v, link)
	if len(body) > MaxRenderedChars || !strings.HasSuffix(body, "\n```\n\n[↗]("+link+")") {
		t.Fatalf("a long code block is %d bytes and ends %q", len(body), body[len(body)-80:])
	}
}
