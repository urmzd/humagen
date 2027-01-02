package platform

import (
	"strconv"
	"strings"
	"unicode"
)

// What a person approves must read as what runs. A prompt is shown as
// Markdown by the console and Slack, and holds words a model wrote.

// codeSpan is s as a Markdown code span, in which nothing is formatting. Its
// fence is longer than any run of backticks in s.
func codeSpan(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

// asCode is s in quotes, on one line, as code.
func asCode(s string) string { return codeSpan(strconv.Quote(s)) }

// hidesText reports whether s holds what a screen would not show as it is:
// invisible, blank or reordering characters, and a time token, which a
// surface writes out as a date.
func hidesText(s string) bool {
	if strings.Contains(s, "{{time:") {
		return true
	}
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == ' ':
		case unicode.IsControl(r), unicode.IsSpace(r),
			unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector),
			r == '\u2800': // the braille blank
			return true
		}
	}
	return false
}
