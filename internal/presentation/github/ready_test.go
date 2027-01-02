package github

import (
	"strings"
	"testing"
)

// Everything left is one row with who acts, in the order it is worked on.
func TestAReadyReportListsWhatIsLeft(t *testing.T) {
	r := ReadyReport{
		Product: "Humagen", Head: "92e612faf30000000000000000000000000000ff", Base: "main", Author: "ana",
		Draft: true, Conflicts: true, Undecided: true, Behind: true, Blocked: true,
		Failed:  []ReadyLink{{"test", "https://github.com/acme/site/actions/runs/1"}, {"a | b", "javascript:alert(1)"}},
		Running: 2, Passed: 4, ChangesBy: []string{"rex"}, NeedsReview: true, Reviewers: []string{"bo", "platform"},
		Threads: []string{"https://github.com/acme/site/pull/7#discussion_r1", ""}, MoreThreads: true,
	}
	want := "**Not ready to merge: 8 things left.**\n\n" +
		"| What is left | Who acts |\n| :--- | :--- |\n" +
		"| It is a draft | ana |\n" +
		"| It conflicts with `main` | ana |\n" +
		"| CI did not pass: [test](https://github.com/acme/site/actions/runs/1), a &#124; b | ana |\n" +
		"| CI is still running: 2 workflows | GitHub Actions |\n" +
		"| Changes were asked for by rex | ana |\n" +
		"| At least 2 open review threads: [1](https://github.com/acme/site/pull/7#discussion_r1), 2 | ana |\n" +
		"| It needs an approval | bo, platform |\n" +
		"| It is behind `main` | ana |\n" +
		"\nRead at commit `92e612faf300`. Humagen keeps this comment up to date until the pull request closes. Comment `@humagen stop` to end it."
	if got := r.Markdown(); got != want {
		t.Fatalf("report =\n%s\nwant\n%s", got, want)
	}
	r.Fixing = true
	if got := r.Markdown(); !strings.Contains(got, "a &#124; b | Humagen, working on it now |") {
		t.Fatalf("while it is being fixed:\n%s", got)
	}
}

// GitHub's own refusal is said when nothing else explains it, and a report
// is ready only when nothing is left.
func TestAReadyReportIsReadyOnlyWhenNothingIsLeft(t *testing.T) {
	r := ReadyReport{Product: "Humagen", Head: strings.Repeat("a", 40), Base: "main", Passed: 3}
	if got := r.Markdown(); !r.Ready() || !strings.HasPrefix(got, "**Ready to merge.** CI passed, nothing conflicts and no review is open. A person merges it.") {
		t.Fatalf("ready:\n%s", got)
	}
	r.Passed = 0
	if got := r.Markdown(); !strings.Contains(got, "No CI ran on this commit.") {
		t.Fatalf("with no CI:\n%s", got)
	}
	for name, change := range map[string]func(*ReadyReport){
		"GitHub's rules for `main` still block it. The merge box says which": func(r *ReadyReport) { r.Blocked = true },
		"GitHub has not said yet whether it conflicts with `main`":           func(r *ReadyReport) { r.Undecided = true },
		"CI is still running: 1 workflow":                                    func(r *ReadyReport) { r.Running = 1 },
	} {
		one := r
		change(&one)
		if got := one.Markdown(); one.Ready() || !strings.Contains(got, "1 thing left.") || !strings.Contains(got, "| "+name+" |") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

// A reviewer GitHub does not name, such as a team the App may not see, is
// counted rather than left out.
func TestAReadyReportCountsReviewersItCannotName(t *testing.T) {
	for want, r := range map[string]ReadyReport{
		"| It needs an approval | 1 reviewer GitHub does not name to Humagen |":          {Unnamed: 1},
		"| It needs an approval | bo, and 2 reviewers GitHub does not name to Humagen |": {Unnamed: 2, Reviewers: []string{"bo"}},
	} {
		r.Product, r.Base, r.NeedsReview = "Humagen", "main", true
		if got := r.Markdown(); !strings.Contains(got, want) {
			t.Errorf("want %s in\n%s", want, got)
		}
	}
}

// Names and branches people chose neither notify anyone nor break the table.
func TestAReadyReportNamesNobodyWithAMention(t *testing.T) {
	r := ReadyReport{Product: "Humagen", Base: "a|b`c", Author: "ana", ChangesBy: []string{"rex[bot]"}, Conflicts: true,
		Failed: []ReadyLink{{"@acme/ops <img src=x> #12", "https://x.test/a)(b"}}}
	got := r.Markdown()
	for _, bad := range []string{"@acme", "<img", "#12", "a|b", "](https://x.test"} {
		if strings.Contains(got, bad) {
			t.Errorf("the report holds %q:\n%s", bad, got)
		}
	}
	if strings.Contains(strings.ReplaceAll(got, "`@humagen stop`", ""), "@h") {
		t.Errorf("a mention:\n%s", got)
	}
}
