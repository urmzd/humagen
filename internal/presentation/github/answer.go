package github

import (
	"net/url"
	"regexp"
	"strings"

	transport "github.com/urmzd/saige/flow/connectors/github"
)

// RenderComment renders a run snapshot as the comment Humagen posts on an
// issue or pull request. A structured review renders as RenderReview does.
// Anything else is the answer alone: no tool calls, no reasoning and no
// "changed:" lines for the helpers the agent called, which are the
// session's trace and stay in the console. While the run works, a one-line
// status stands in for the answer; a failure, a stop, and a question a
// person must answer are still said. session is the address of the run's
// session in the console, linked by an arrow at the end (WithSessionLink);
// empty links nothing.
func RenderComment(v transport.View, session string) string {
	if isReview(v) {
		return linkWithin(RenderReview(v), session, MaxBodyChars)
	}
	clean := transport.View{
		Agent: v.Agent, RunID: v.RunID, Version: v.Version, Channel: v.Channel, Tenant: v.Tenant,
		Status: v.Status, Error: v.Error, Reason: v.Reason,
		Question: v.Question, Answered: v.Answered, Waiting: v.Waiting,
		Text: v.Text, Citations: v.Citations,
		Forced: v.Forced, ForcedReason: v.ForcedReason,
		Seq: v.Seq, At: v.At,
	}
	if q := v.Question; q != nil && q.Kind == "delegation" {
		// Waiting on a helper is part of the trace: the reader sees that
		// the agent is working, not whom it asked.
		clean.Question, clean.Status = nil, transport.StatusRunning
	}
	if v.Status == transport.StatusDone && strings.TrimSpace(v.Text) != "" {
		// A finished answer is the answer alone.
		clean.Agent = ""
	}
	return linkWithin(transport.RenderDefault(clean), session, MaxBodyChars)
}

// isReview reports whether v is, or is becoming, a structured review.
func isReview(v transport.View) bool {
	text := ReviewJSON(v.Text)
	_, structured := ParseReview(text, "")
	pending := strings.HasPrefix(text, "{") && NamesReviewFormat(text)
	return structured || pending || (strings.HasPrefix(text, "{") && !v.Terminal())
}

// sessionArrow is the arrow that links to session: "[↗](session)", with
// the characters that would end or break the link escaped. Empty for an
// address that is not a plain http(s) URL.
func sessionArrow(session string) string {
	u, err := url.Parse(session)
	if session == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	return "[↗](" + linkEscaper.Replace(u.String()) + ")"
}

// linkEscaper escapes what would end a Markdown link's destination or
// break its line.
var linkEscaper = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "|", "%7C", " ", "%20", "\n", "%0A", "\r", "%0D")

// linkWithin is text, clamped so that with its arrow to session
// (WithSessionLink) it is at most n bytes.
func linkWithin(text, session string, n int) string {
	budget := n
	for range 4 {
		out := WithSessionLink(clamp(text, budget), session)
		if len(out) <= n {
			return out
		}
		budget -= len(out) - n
	}
	return clamp(WithSessionLink(clamp(text, budget), session), n)
}

// WithSessionLink is body with an arrow to its session in the console at
// the end of its last line, as Slack ends an answer: " [↗](session)".
// After a block the arrow would break or not show in (a code block, a
// table, HTML such as a review's evidence, a heading or a rule) the arrow
// is a paragraph of its own, and a code block left open is closed first.
// Hidden lines at the end of body (HTML comments, such as a review's
// marker) stay at the end. An address that is not a plain http(s) URL
// leaves body as it is.
func WithSessionLink(body, session string) string {
	arrow := sessionArrow(session)
	if arrow == "" {
		return body
	}
	visible, hidden := splitHidden(body)
	switch fence, inline := lastBlock(visible); {
	case visible == "":
		visible = arrow
	case fence != "":
		visible += "\n" + fence + "\n\n" + arrow
	case inline:
		visible += " " + arrow
	default:
		visible += "\n\n" + arrow
	}
	if hidden != "" {
		visible += "\n\n" + hidden
	}
	return visible
}

// splitHidden splits body before the HTML comment lines at its end, with
// the blank lines between them. visible keeps no trailing space, and
// hidden no leading space.
func splitHidden(body string) (visible, hidden string) {
	lines := strings.Split(body, "\n")
	cut := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "<!--") || !strings.HasSuffix(line, "-->") || strings.Contains(line[4:len(line)-3], "-->") {
			break
		}
		cut = i
	}
	visible = strings.TrimRight(strings.Join(lines[:cut], "\n"), " \t\r\n")
	return visible, strings.TrimLeft(body[len(visible):], " \t\r\n")
}

// lastBlock reads the end of text, which has no trailing space. fence is
// the fence that closes a code block text leaves open, or "". inline
// reports whether the arrow may end the last line: false after a code
// block, a table, HTML, a heading or a rule, where it would show as typed,
// join the table, or read as part of a heading.
func lastBlock(text string) (fence string, inline bool) {
	lines := strings.Split(text, "\n")
	closedLast := false
	for _, line := range lines {
		closedLast = false
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) > 3 {
			continue
		}
		run := fenceRun(trimmed)
		switch {
		case fence == "" && run != "":
			fence = run
		case fence != "" && run != "" && run[0] == fence[0] && len(run) >= len(fence) && strings.TrimSpace(trimmed[len(run):]) == "":
			fence, closedLast = "", true
		}
	}
	if fence != "" || closedLast {
		return fence, false
	}
	last := strings.TrimRight(lines[len(lines)-1], "\r")
	trimmed := strings.TrimLeft(last, " ")
	if len(last)-len(trimmed) > 3 || strings.HasPrefix(last, "\t") || strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "#") || rule.MatchString(trimmed) {
		return "", false
	}
	// The paragraph the last line is in is a table when one of its lines
	// is a delimiter row.
	for i := len(lines) - 1; i >= 0 && strings.TrimSpace(lines[i]) != ""; i-- {
		if strings.Contains(lines[i], "|") && delimiterRow.MatchString(lines[i]) {
			return "", false
		}
	}
	return "", true
}

// fenceRun is the run of backticks or tildes, three or more, that opens a
// line which opens or closes a code fence, or "".
func fenceRun(line string) string {
	if !strings.HasPrefix(line, "```") && !strings.HasPrefix(line, "~~~") {
		return ""
	}
	n := 0
	for n < len(line) && line[n] == line[0] {
		n++
	}
	if line[0] == '`' && strings.Contains(line[n:], "`") {
		return ""
	}
	return line[:n]
}

var (
	// rule is a thematic break, or a setext heading's underline.
	rule = regexp.MustCompile(`^(?:([-*_])(?:[ \t]*[-*_]){2,}|=+)[ \t]*\r?$`)
	// delimiterRow is a table's row under its header.
	delimiterRow = regexp.MustCompile(`^[ \t]*\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*\r?$`)
)

// LegacySessionFooter is the link under an answer or a review to its
// session from before the arrow: a review posted with it is reproduced
// with it, and its agent is read through it (ReviewAgent). Empty for an
// address that is not a plain http(s) URL.
func LegacySessionFooter(session string) string {
	u, err := url.Parse(session)
	if session == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	return sessionFooterOpen + linkEscaper.Replace(u.String()) + sessionFooterClose
}

// sessionFooterOpen and sessionFooterClose enclose a legacy session
// footer's link.
const (
	sessionFooterOpen  = "\n\n<sub>[View the session in Humagen ↗]("
	sessionFooterClose = ")</sub>"
)
