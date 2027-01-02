package github

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// The ready report: the one comment that says what is left before a pull
// request can be merged, and who acts. Names carry no working mention, so an
// update notifies nobody.

// maxReadyLinks is how many addresses one line lists.
const maxReadyLinks = 5

// ReadyLink is a name with where it leads.
type ReadyLink struct{ Name, URL string }

// ReadyReport is what the host read of an open pull request.
type ReadyReport struct {
	// Product is what the host is called here.
	Product string
	// Head is the commit it was read at, and Base the branch it merges into.
	Head, Base string
	// Author opened it, "" when the account is gone.
	Author string

	Draft     bool
	Conflicts bool
	// Undecided says GitHub has not worked out whether it conflicts.
	Undecided bool
	Behind    bool
	// Blocked says GitHub's rules refuse the merge.
	Blocked bool

	// Failed are the workflows that did not pass, Running how many have not
	// finished, and Passed how many did.
	Failed          []ReadyLink
	Running, Passed int
	// Fixing says the host is working on what failed.
	Fixing bool

	// ChangesBy asked for changes. NeedsReview says the branch's rules want
	// an approval, from Reviewers when any were asked. Unnamed is how many
	// more were asked that GitHub does not name to the host.
	ChangesBy   []string
	NeedsReview bool
	Reviewers   []string
	Unnamed     int
	// Threads are the unresolved review threads, by address, and MoreThreads
	// says there may be others.
	Threads     []string
	MoreThreads bool
}

// readyRow is one thing left, and who acts on it.
type readyRow struct{ left, who string }

// Ready reports whether nothing is left.
func (r ReadyReport) Ready() bool { return len(r.rows()) == 0 }

func (r ReadyReport) rows() []readyRow {
	author := "The author"
	if r.Author != "" {
		author = cell(r.Author)
	}
	base := codeSpan(branchCell(r.Base))
	var out []readyRow
	add := func(left, who string) { out = append(out, readyRow{left, who}) }
	if r.Draft {
		add("It is a draft", author)
	}
	if r.Conflicts {
		add("It conflicts with "+base, author)
	}
	if n := len(r.Failed); n > 0 {
		who := author
		if r.Fixing {
			who = cell(r.Product) + ", working on it now"
		}
		var names []string
		for _, f := range r.Failed[:min(n, maxReadyLinks)] {
			names = append(names, readyLink(cell(f.Name), f.URL))
		}
		add("CI did not pass: "+strings.Join(names, ", ")+more(n), who)
	}
	if r.Running > 0 {
		add(fmt.Sprintf("CI is still running: %d %s", r.Running, noun(r.Running, "workflow")), "GitHub Actions")
	}
	if len(r.ChangesBy) > 0 {
		add("Changes were asked for by "+people(r.ChangesBy), author)
	}
	if n := len(r.Threads); n > 0 {
		var links []string
		for i, at := range r.Threads[:min(n, maxReadyLinks)] {
			links = append(links, readyLink(fmt.Sprint(i+1), at))
		}
		many := fmt.Sprint(n)
		if r.MoreThreads {
			many = "At least " + many
		}
		add(many+" open review "+noun(n, "thread")+": "+strings.Join(links, ", ")+more(n), author)
	}
	if r.NeedsReview {
		who := "A reviewer"
		if len(r.Reviewers) > 0 {
			who = people(r.Reviewers)
		}
		if r.Unnamed > 0 {
			hidden := fmt.Sprintf("%d %s GitHub does not name to %s", r.Unnamed, noun(r.Unnamed, "reviewer"), cell(r.Product))
			if len(r.Reviewers) > 0 {
				hidden = who + ", and " + hidden
			}
			who = hidden
		}
		add("It needs an approval", who)
	}
	if r.Behind {
		add("It is behind "+base, author)
	}
	if r.Undecided && !r.Conflicts {
		add("GitHub has not said yet whether it conflicts with "+base, "GitHub")
	}
	if r.Blocked && len(out) == 0 {
		add("GitHub's rules for "+base+" still block it. The merge box says which", author)
	}
	return out
}

// Markdown is the comment's text.
func (r ReadyReport) Markdown() string {
	rows := r.rows()
	var b strings.Builder
	if len(rows) == 0 {
		b.WriteString("**Ready to merge.** ")
		if r.Passed > 0 {
			b.WriteString("CI passed, nothing conflicts and no review is open.")
		} else {
			b.WriteString("Nothing conflicts and no review is open. No CI ran on this commit.")
		}
		b.WriteString(" A person merges it.\n")
	} else {
		fmt.Fprintf(&b, "**Not ready to merge: %d %s left.**\n\n| What is left | Who acts |\n| :--- | :--- |\n", len(rows), noun(len(rows), "thing"))
		for _, row := range rows {
			fmt.Fprintf(&b, "| %s | %s |\n", row.left, row.who)
		}
	}
	fmt.Fprintf(&b, "\nRead at commit %s. %s keeps this comment up to date until the pull request closes. Comment `@humagen stop` to end it.", codeSpan(r.Head[:min(len(r.Head), 12)]), escape(r.Product))
	return b.String()
}

// ReadyEnded is the comment once the report is no longer kept.
func ReadyEnded(product, why string) string {
	return fmt.Sprintf("**%s** %s no longer updates this report.", escape(why), escape(product))
}

// people lists accounts without mentioning them.
func people(logins []string) string {
	var out []string
	for _, l := range logins[:min(len(logins), maxReadyLinks)] {
		out = append(out, cell(l))
	}
	return strings.Join(out, ", ") + more(len(logins))
}

func more(n int) string {
	if n <= maxReadyLinks {
		return ""
	}
	return fmt.Sprintf(" and %d more", n-maxReadyLinks)
}

func noun(n int, one string) string {
	if n == 1 {
		return one
	}
	return one + "s"
}

// readyLink is text, already safe for a cell, that leads to at when at is a
// plain web address.
func readyLink(text, at string) string {
	u, err := url.Parse(at)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(at, "()<>| \t\r\n") {
		return text
	}
	return "[" + text + "](" + at + ")"
}

// branchPipe is a pipe, which splits a table cell even in a code span.
var branchPipe = regexp.MustCompile(`\|`)

func branchCell(branch string) string { return branchPipe.ReplaceAllString(branch, "¦") }
