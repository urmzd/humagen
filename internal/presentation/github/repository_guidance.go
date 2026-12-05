package github

import (
	"regexp"
	"slices"
	"strings"

	"github.com/urmzd/saige/orchestration/event"
)

var (
	guidanceRepo = regexp.MustCompile(`(?i)^[a-z0-9_.-]{1,100}/[a-z0-9_.-]{1,100}$`)
	guidanceRef  = regexp.MustCompile(`(?i)^[a-f0-9]{40}$`)
	guidanceFile = regexp.MustCompile(`(?i)^[a-z0-9_.-]{1,64}$`)
)

// RepositoryGuidanceFootnote renders recorded instruction names, never text.
func RepositoryGuidanceFootnote(record *event.ContextLoaded) string {
	if record == nil || !guidanceRef.MatchString(record.Ref) {
		return ""
	}
	repo := strings.TrimPrefix(record.Repository, "github.com/")
	if !guidanceRepo.MatchString(repo) {
		return ""
	}
	owner, name, _ := strings.Cut(repo, "/")
	if owner == "." || owner == ".." || name == "." || name == ".." {
		return ""
	}
	var files []string
	for _, file := range record.Files {
		name := file.Path
		if end := strings.LastIndexByte(name, '/'); end >= 0 {
			name = name[end+1:]
		}
		if (file.Status == "given" || file.Status == "cut") && guidanceFile.MatchString(name) && !slices.Contains(files, name) {
			files = append(files, name)
			if len(files) == 3 {
				break
			}
		}
	}
	if len(files) == 0 {
		return ""
	}
	return "<sub>Followed " + strings.Join(files, ", ") + " from " + repo + "@" + record.Ref[:7] + "</sub>"
}

// WithRepositoryGuidance places a footnote after the visible answer, before
// any delivery markers. If the footnote does not fit, keep the original body.
func WithRepositoryGuidance(body, footnote string, budget int) string {
	if footnote == "" || strings.TrimSpace(body) == "" {
		return body
	}
	visible, hidden := splitHidden(body)
	closers, _ := lastBlock(visible)
	out := visible + closers + "\n\n" + footnote
	if hidden != "" {
		out += "\n\n" + hidden
	}
	if len(out) > budget {
		return body
	}
	return out
}
