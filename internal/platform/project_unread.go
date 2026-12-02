package platform

import (
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
)

// ProjectUnreads counts, for every project the caller sees, the unread
// messages and announcements in it in the caller's own inbox. The inbox's
// reader counters keep reads independent, and its read rule omits private
// threads and hidden sources. Every project is counted in one read of the
// inbox, so a list of projects costs what one project does. A project with
// nothing unread is not in the answer.
func (p *Platform) ProjectUnreads(who auth.Principal) map[string]int {
	tree := p.ProjectTree(who.Tenant)
	seer := p.Seer(who).Snapshot()
	by, err := p.Inbox.CountProjects(who.Tenant, p.inboxQueryWith(seer, tree, who, inbox.Query{}))
	if err != nil {
		p.log.Warn("platform: the unread counts of projects could not be read", "tenant", who.Tenant, "error", err)
		return map[string]int{}
	}
	out := make(map[string]int, len(by))
	for name, c := range by {
		if n := c.Unread + c.Updates; n > 0 && seer.Project(name) {
			out[name] = n
		}
	}
	return out
}
