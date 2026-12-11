package platform

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/alerts"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/spec"
)

// Share a skill (RFC 0020, phase 1). An owner of a project proposes one of
// its published skills to the workspace; a person who may write the
// workspace library, an owner of the root project, reviews it.
//
//   - Propose checks the revision (library.Check) and keeps a snapshot of
//     the evidence: its test, its uses, the ratings of the runs that used
//     it and the sessions it came from and was used in. Personal data or a
//     secret blocks it; only an edit, published, clears it.
//   - A project term found in it waits for the reviewer: Approve is refused
//     until they allow each word, which is audited (skill.proposal.allow),
//     or they decline it.
//   - Approve checks again, with the project's terms as they are then, and
//     writes a workspace draft through the path promotion takes, with From
//     naming the project revision and the proposal. It never publishes: the
//     reviewer tests and publishes the draft with the existing routes.
//   - Decline keeps a reason and tells the proposer in their inbox. It
//     takes no revision of the workspace skill.
//
// An open proposal is a Low suggestion, skill.proposed, for the reviewers
// (RFC 0019): Review Proposal opens it on the Skills page.

// workspaceLibrary is the workspace's scope of the library.
var workspaceLibrary = library.Scope{Kind: "workspace"}

// SkillSession is a session a proposal's evidence names: a run and, when it
// has one, its conversation.
type SkillSession struct {
	Run    string `json:"run"`
	Thread string `json:"thread,omitempty"`
}

// SkillEvidence is what a reviewer weighs a proposal by, as one reader is
// shown it: counts for everyone, and only the projects and sessions the
// reader may read by name.
type SkillEvidence struct {
	// Tested is whether a test of the proposed revision passed.
	Tested bool `json:"tested"`
	// Uses are its skill's uses in the 13 weeks before it was proposed.
	Uses SkillUses `json:"uses"`
	// Up and Down are the ratings of the last 50 runs that used it.
	Up   int `json:"up"`
	Down int `json:"down"`
	// Sessions are the ones it came from and was used in that the reader
	// may read, and HiddenSessions how many more there are.
	Sessions       []SkillSession `json:"sessions"`
	HiddenSessions int            `json:"hidden_sessions"`
}

// SkillProposalCheck is what Propose to Workspace shows before Send: the
// evidence, the content check's findings, and whether a finding keeps the
// proposal from being sent.
type SkillProposalCheck struct {
	Evidence SkillEvidence     `json:"evidence"`
	Findings []library.Finding `json:"findings"`
	// Blocked is whether a finding keeps it from being sent: personal data
	// or a secret.
	Blocked bool `json:"blocked"`
	// Open is the proposal of the skill waiting for review, when there is
	// one: it is approved or declined before the skill is proposed again.
	Open string `json:"open,omitempty"`
}

// SkillProposalView is a proposal as one reader is shown it.
type SkillProposalView struct {
	ID string `json:"id"`
	// Source is the project revision proposed, and SourceID its skill.
	Source   library.Provenance `json:"source"`
	SourceID string             `json:"source_id"`
	// ProjectTitle is what the source project is called.
	ProjectTitle string    `json:"project_title"`
	By           string    `json:"by"`
	ByName       string    `json:"by_name"`
	At           time.Time `json:"at"`
	State        string    `json:"state"`
	Reason       string    `json:"reason,omitempty"`
	DecidedBy    string    `json:"decided_by,omitempty"`
	DecidedAt    time.Time `json:"decided_at,omitzero"`
	// Allowed are the project terms the reviewer allowed, folded.
	Allowed []string `json:"allowed"`
	// Draft is the workspace revision approving it wrote.
	Draft    *library.SkillRef `json:"draft,omitempty"`
	Evidence SkillEvidence     `json:"evidence"`
	// Findings are the project terms found when it was proposed.
	Findings []library.Finding `json:"findings"`
	// MayReview is whether the reader may approve or decline it.
	MayReview bool `json:"may_review"`
	// Skill is the proposed revision's text, without its files, on a read
	// of one proposal.
	Skill *library.Definition `json:"skill,omitempty"`
}

// orEmpty is a list as an answer writes it: never null.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// MaxListedProposals is how many proposals one list answers.
const MaxListedProposals = 50

// mayReviewSkills reports whether who may approve and decline proposals:
// whether they may write the workspace library.
func (p *Platform) mayReviewSkills(who auth.Principal) bool {
	return p.LibraryScope(who, workspaceLibrary, true) == nil
}

// projectTerms are the words that name a project: its name and title, its
// account's customer and external id, its channels, its members' names and
// handles, and the repositories its link rules file in it. A channel a
// project template gives every project made from it, and general, which
// every project has, name no project, so they are not terms. What cannot be
// read fails the check.
func (p *Platform) projectTerms(tenant, project string) ([]library.Term, error) {
	pr, ok := p.Projects.Tree(tenant).Get(project)
	if !ok {
		return nil, fmt.Errorf("%w: %q", projects.ErrNotFound, project)
	}
	terms := []library.Term{{Word: pr.Name, Label: library.TermProject}, {Word: pr.Title, Label: library.TermProject}}
	if a := pr.Account; a != nil {
		terms = append(terms, library.Term{Word: a.Customer, Label: library.TermCustomer}, library.Term{Word: a.ExternalID, Label: library.TermCustomer})
	}
	common := map[string]bool{projects.General: true}
	for _, t := range p.ProjectTemplates() {
		for _, c := range t.Channels {
			common[c.Name] = true
		}
	}
	channels, err := p.Projects.Channels(tenant, project)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		if !common[c.Name] {
			terms = append(terms, library.Term{Word: c.Name, Label: library.TermChannel}, library.Term{Word: c.Title, Label: library.TermChannel})
		}
	}
	shown := p.shower(tenant)
	for _, m := range pr.Members {
		if m.Who == projects.Everyone || strings.HasPrefix(m.Who, projects.RolePrefix) {
			continue
		}
		who := shown.person(m.Who)
		terms = append(terms, library.Term{Word: who.Name, Label: library.TermMember}, library.Term{Word: who.Handle, Label: library.TermMember}, library.Term{Word: who.ShownSubject(), Label: library.TermMember})
	}
	if p.SourceLinks != nil {
		rules, err := p.SourceLinks.List(tenant)
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			if r.Project != pr.Name || r.Provider != "github" || r.Attribute != "repository" {
				continue
			}
			terms = append(terms, library.Term{Word: r.Pattern, Label: library.TermRepository})
			if _, repo, ok := strings.Cut(r.Pattern, "/"); ok {
				terms = append(terms, library.Term{Word: repo, Label: library.TermRepository})
			}
		}
	}
	return library.CleanTerms(terms), nil
}

// checkSkill is the content check of a project's revision, against the
// project's terms as they are now.
func (p *Platform) checkSkill(ctx context.Context, tenant string, r library.Revision) ([]library.Finding, error) {
	terms, err := p.projectTerms(tenant, r.Scope.Project)
	if err != nil {
		return nil, err
	}
	return library.Check(ctx, r.Definition, terms)
}

// skillEvidence is the evidence for a revision, read now.
func (p *Platform) skillEvidence(tenant string, r library.Revision) (library.Evidence, error) {
	u, err := p.SkillLibrary.Usage(tenant, r.ID, p.now())
	if err != nil {
		return library.Evidence{}, err
	}
	ev := library.Evidence{Tested: !r.PublishedAt.IsZero() && len(r.Tests) > 0, Runs: []string{}}
	if r.OriginRun != "" {
		ev.Runs = append(ev.Runs, r.OriginRun)
	}
	for _, ru := range u.Recent {
		if !slices.Contains(ev.Runs, ru.Run) {
			ev.Runs = append(ev.Runs, ru.Run)
		}
		if p.Feedback == nil {
			continue
		}
		ratings, err := p.Feedback.List(tenant, ru.Run, 0)
		if err != nil {
			return library.Evidence{}, err
		}
		for _, rating := range ratings {
			switch {
			case rating.FindingID != "":
			case rating.Rating == "up":
				ev.Up++
			case rating.Rating == "down":
				ev.Down++
			}
		}
	}
	// The runs are kept once, as Runs.
	u.Recent = []library.RunUse{}
	ev.Uses = u
	return ev, nil
}

// evidenceFor is evidence as who is shown it.
func (p *Platform) evidenceFor(who auth.Principal, ev library.Evidence) SkillEvidence {
	out := SkillEvidence{Tested: ev.Tested, Uses: p.skillUsesFor(who, ev.Uses), Up: ev.Up, Down: ev.Down, Sessions: []SkillSession{}}
	found, err := p.Runs.Many(who.Tenant, slices.Compact(slices.Sorted(slices.Values(ev.Runs))))
	if err != nil {
		found = nil
	}
	// Read in the reader's own right: a reviewer's projects:govern is
	// break-glass, recorded when used, and a proposal is no reason to.
	seer := p.Seer(who).Ordinary()
	for _, id := range ev.Runs {
		r, ok := found[id]
		if !ok || !seer.Run(r) {
			out.HiddenSessions++
			continue
		}
		out.Sessions = append(out.Sessions, SkillSession{Run: id, Thread: r.Thread})
	}
	return out
}

// proposalSource is the revision who proposes: a published revision of a
// project's skill, in a project they own.
func (p *Platform) proposalSource(who auth.Principal, id string, version int) (library.Revision, error) {
	latest, err := p.LibrarySkill(who, id)
	if err != nil {
		return library.Revision{}, err
	}
	if latest.Scope.Kind != "project" {
		return library.Revision{}, fmt.Errorf("%w: only a project's skill is proposed to the workspace", library.ErrInvalid)
	}
	if _, _, err := p.ProjectRole(who, latest.Scope.Project, projects.Owner); err != nil {
		return library.Revision{}, err
	}
	r, err := p.SkillLibrary.Get(who.Tenant, latest.Scope, latest.Name, version)
	if err != nil {
		return library.Revision{}, err
	}
	if r.PublishedAt.IsZero() {
		return library.Revision{}, fmt.Errorf("%w: publish this revision before proposing it", library.ErrConflict)
	}
	return r, nil
}

// openProposalOf is the open proposal of a skill, "" for none.
func (p *Platform) openProposalOf(tenant, skill string) (string, error) {
	list, err := p.SkillLibrary.Proposals(tenant, p.now())
	if err != nil {
		return "", err
	}
	for _, pr := range list {
		if pr.State == library.ProposalOpen && pr.Skill() == skill {
			return pr.ID, nil
		}
	}
	return "", nil
}

// CheckProposal is what proposing a revision would send, and whether it may
// be sent. It writes nothing.
func (p *Platform) CheckProposal(ctx context.Context, who auth.Principal, id string, version int) (SkillProposalCheck, error) {
	r, err := p.proposalSource(who, id, version)
	if err != nil {
		return SkillProposalCheck{}, err
	}
	findings, err := p.checkSkill(ctx, who.Tenant, r)
	if err != nil {
		return SkillProposalCheck{}, err
	}
	ev, err := p.skillEvidence(who.Tenant, r)
	if err != nil {
		return SkillProposalCheck{}, err
	}
	open, err := p.openProposalOf(who.Tenant, r.ID)
	if err != nil {
		return SkillProposalCheck{}, err
	}
	return SkillProposalCheck{Evidence: p.evidenceFor(who, ev), Findings: findings, Blocked: personalFinding(findings) != nil, Open: open}, nil
}

// personalFinding is the first finding of personal data or a secret, nil
// for none.
func personalFinding(findings []library.Finding) *library.Finding {
	for i, f := range findings {
		if f.Kind == library.FindingPersonal {
			return &findings[i]
		}
	}
	return nil
}

// where says where a finding is, in words: "SKILL.md, line 3".
func where(f library.Finding) string { return f.File + ", line " + strconv.Itoa(f.Line) }

// ProposeSkill offers a published project revision to the workspace, as an
// owner of its project. Personal data or a secret in it refuses it
// (library.ErrConflict, saying where); a project term found in it is kept
// for the reviewer to allow.
func (p *Platform) ProposeSkill(ctx context.Context, who auth.Principal, id string, version int) (SkillProposalView, error) {
	r, err := p.proposalSource(who, id, version)
	if err != nil {
		return SkillProposalView{}, err
	}
	findings, err := p.checkSkill(ctx, who.Tenant, r)
	if err != nil {
		return SkillProposalView{}, err
	}
	if f := personalFinding(findings); f != nil {
		return SkillProposalView{}, fmt.Errorf("%w: %s holds personal data or a secret (%s in %s); edit the skill, publish it and propose it again", library.ErrConflict, r.Name, f.Label, where(*f))
	}
	ev, err := p.skillEvidence(who.Tenant, r)
	if err != nil {
		return SkillProposalView{}, err
	}
	change := audit.Change{Action: "skill.proposal.create", Resource: "skill_proposal", ID: r.ID, Scope: "project", Project: r.Scope.Project, Rule: string(auth.ProjectsWrite), After: map[string]string{"skill": r.Name, "version": strconv.Itoa(r.Version)}}
	attempt, err := p.BeginAudit(who, change)
	if err != nil {
		return SkillProposalView{}, err
	}
	saved, err := p.SkillLibrary.Propose(who.Tenant, library.Proposal{
		Source: library.Provenance{Scope: r.Scope, Name: r.Name, Version: r.Version},
		By:     who.Subject, At: p.now(), Evidence: ev, Findings: findings,
	})
	if completion := attempt.Finish(err); completion != nil {
		p.LogAuditCompletionFailure(completion)
	}
	if err != nil {
		return SkillProposalView{}, err
	}
	p.maintainSoon(who.Tenant, skillProposals{p}, saved.ID)
	return p.proposalView(who, saved, false), nil
}

// proposalView is a proposal as who is shown it, with its revision's text
// when withSkill.
func (p *Platform) proposalView(who auth.Principal, pr library.Proposal, withSkill bool) SkillProposalView {
	title := pr.Source.Scope.Project
	if project, ok := p.Projects.Tree(who.Tenant).Get(pr.Source.Scope.Project); ok {
		title = titleOf(project, p.Settings(who.Tenant).WorkspaceName)
	}
	out := SkillProposalView{
		ID: pr.ID, Source: pr.Source, SourceID: pr.Skill(), ProjectTitle: title,
		By: pr.By, ByName: p.Names(who.Tenant).Of(pr.By), At: pr.At, State: pr.State, Reason: pr.Reason,
		DecidedBy: pr.DecidedBy, DecidedAt: pr.DecidedAt, Allowed: orEmpty(pr.Allowed), Draft: pr.Draft,
		Evidence: p.evidenceFor(who, pr.Evidence), Findings: orEmpty(pr.Findings),
		MayReview: pr.State == library.ProposalOpen && p.mayReviewSkills(who),
	}
	if withSkill {
		if r, err := p.SkillLibrary.Get(who.Tenant, pr.Source.Scope, pr.Source.Name, pr.Source.Version); err == nil {
			d := r.Definition
			d.Files = nil
			d.Tools = r.ToolLimit()
			out.Skill = &d
		}
	}
	return out
}

// SkillProposals are the proposals who may read: every one for a reviewer,
// and their own for anyone else, at most MaxListedProposals, the open ones
// first. mayReview is whether they may approve and decline them.
func (p *Platform) SkillProposals(who auth.Principal) (out []SkillProposalView, mayReview bool, err error) {
	list, err := p.SkillLibrary.Proposals(who.Tenant, p.now())
	if err != nil {
		return nil, false, err
	}
	mayReview = p.mayReviewSkills(who)
	out = []SkillProposalView{}
	for _, pr := range list {
		if len(out) == MaxListedProposals {
			break
		}
		if mayReview || pr.By == who.Subject {
			out = append(out, p.proposalView(who, pr, false))
		}
	}
	return out, mayReview, nil
}

// readableProposal is a proposal who may read: a reviewer any, anyone else
// their own. Any other is not found.
func (p *Platform) readableProposal(who auth.Principal, id string) (library.Proposal, error) {
	pr, err := p.SkillLibrary.Proposal(who.Tenant, id)
	if err != nil {
		return library.Proposal{}, err
	}
	if pr.By != who.Subject && !p.mayReviewSkills(who) {
		return library.Proposal{}, library.ErrNotFound
	}
	return pr, nil
}

// SkillProposal is one proposal who may read, with its revision's text.
func (p *Platform) SkillProposal(who auth.Principal, id string) (SkillProposalView, error) {
	pr, err := p.readableProposal(who, id)
	if err != nil {
		return SkillProposalView{}, err
	}
	return p.proposalView(who, pr, true), nil
}

// reviewable is an open proposal who may decide: a reader who may not write
// the workspace library is refused with the reason.
func (p *Platform) reviewable(who auth.Principal, id string) (library.Proposal, error) {
	pr, err := p.readableProposal(who, id)
	if err != nil {
		return library.Proposal{}, err
	}
	if err := p.LibraryScope(who, workspaceLibrary, true); err != nil {
		return library.Proposal{}, err
	}
	if pr.State != library.ProposalOpen {
		return library.Proposal{}, fmt.Errorf("%w: the proposal is %s already", library.ErrConflict, pr.State)
	}
	return pr, nil
}

// ApproveProposal approves an open proposal as a reviewer: it checks the
// revision again, then writes a workspace draft of it with From naming the
// project revision and the proposal. allow are the project terms the
// reviewer allows, each audited as skill.proposal.allow. Personal data, or
// a term not allowed, refuses it (library.ErrConflict, saying which). It
// never publishes.
func (p *Platform) ApproveProposal(ctx context.Context, who auth.Principal, id string, allow []string) (SkillProposalView, error) {
	pr, err := p.reviewable(who, id)
	if err != nil {
		return SkillProposalView{}, err
	}
	if len(allow) > library.MaxAllowed {
		return SkillProposalView{}, fmt.Errorf("%w: allow at most %d words", library.ErrInvalid, library.MaxAllowed)
	}
	allowed := []string{}
	for _, w := range allow {
		if w = library.Fold(w); w != "" && len(w) <= 200 && !slices.Contains(allowed, w) {
			allowed = append(allowed, w)
		}
	}
	src, err := p.SkillLibrary.Get(who.Tenant, pr.Source.Scope, pr.Source.Name, pr.Source.Version)
	if err != nil {
		return SkillProposalView{}, err
	}
	findings, err := p.checkSkill(ctx, who.Tenant, src)
	if err != nil {
		return SkillProposalView{}, err
	}
	if f := personalFinding(findings); f != nil {
		return SkillProposalView{}, fmt.Errorf("%w: %s holds personal data or a secret (%s in %s); decline it", library.ErrConflict, src.Name, f.Label, where(*f))
	}
	var waiting, found []string
	for _, f := range findings {
		word := library.Fold(f.Word)
		switch {
		case f.Blocks(allowed):
			if !slices.Contains(waiting, f.Word) {
				waiting = append(waiting, f.Word)
			}
		case !slices.Contains(found, word):
			found = append(found, word)
		}
	}
	if len(waiting) > 0 {
		return SkillProposalView{}, fmt.Errorf("%w: %s names its project (%s); allow each word, or decline it", library.ErrConflict, src.Name, strings.Join(waiting, ", "))
	}
	for _, word := range found {
		change := audit.Change{Action: "skill.proposal.allow", Resource: "skill_proposal", ID: pr.ID, Scope: "workspace", Project: pr.Source.Scope.Project, Rule: string(auth.ProjectsWrite), After: map[string]string{"word": word, "skill": src.Name}}
		attempt, err := p.BeginAudit(who, change)
		if err != nil {
			return SkillProposalView{}, err
		}
		if completion := attempt.Finish(nil); completion != nil {
			p.LogAuditCompletionFailure(completion)
		}
	}
	if p.LibraryScope(who, src.Scope, false) != nil {
		return SkillProposalView{}, library.ErrNotFound
	}
	history, err := p.SkillLibrary.History(who.Tenant, workspaceLibrary, src.Name)
	if err != nil {
		return SkillProposalView{}, err
	}
	// Recover a draft left by an interrupted approval on an older server.
	// Its promotion was already audited and must not create a second revision.
	draftVersion := len(history) + 1
	for _, previous := range history {
		if previous.From != nil && previous.From.Proposal == pr.ID && previous.From.Scope == src.Scope && previous.From.Name == src.Name && previous.From.Version == src.Version {
			draftVersion = previous.Version
			break
		}
	}
	change := audit.Change{Action: "skill.proposal.approve", Resource: "skill_proposal", ID: pr.ID, Scope: "workspace", Project: pr.Source.Scope.Project, Rule: string(auth.ProjectsWrite), After: map[string]string{"skill": src.Name, "draft_version": strconv.Itoa(draftVersion)}}
	attempt, err := p.BeginAudit(who, change)
	if err != nil {
		return SkillProposalView{}, err
	}
	var saved library.Proposal
	if draftVersion <= len(history) {
		draft := history[draftVersion-1]
		saved, err = p.SkillLibrary.Approve(who.Tenant, pr.ID, who.Subject, found, library.SkillRef{ID: draft.ID, Version: draft.Version}, p.now())
	} else {
		promotion := skillChange("promote", workspaceLibrary, library.ID(workspaceLibrary, src.Name), draftVersion)
		promotion.Rule = string(auth.ProjectsWrite)
		promoteAudit, beginErr := p.BeginAudit(who, promotion)
		err = beginErr
		if err == nil {
			saved, err = p.SkillLibrary.ApproveDraft(who.Tenant, who.Subject, src, pr.ID, found, len(history), p.now())
			if completion := promoteAudit.Finish(err); completion != nil {
				p.LogAuditCompletionFailure(completion)
			}
		}
	}
	if completion := attempt.Finish(err); completion != nil {
		p.LogAuditCompletionFailure(completion)
	}
	if err != nil {
		return SkillProposalView{}, err
	}
	p.maintainSoon(who.Tenant, skillProposals{p}, pr.ID)
	return p.proposalView(who, saved, false), nil
}

// DeclineProposal declines an open proposal as a reviewer, with a reason of
// 1 to 300 characters, and tells the proposer in their inbox.
func (p *Platform) DeclineProposal(who auth.Principal, id, reason string) (SkillProposalView, error) {
	pr, err := p.reviewable(who, id)
	if err != nil {
		return SkillProposalView{}, err
	}
	change := audit.Change{Action: "skill.proposal.decline", Resource: "skill_proposal", ID: pr.ID, Scope: "workspace", Project: pr.Source.Scope.Project, Rule: string(auth.ProjectsWrite), After: map[string]string{"skill": pr.Source.Name}}
	attempt, err := p.BeginAudit(who, change)
	if err != nil {
		return SkillProposalView{}, err
	}
	saved, err := p.SkillLibrary.Decline(who.Tenant, pr.ID, who.Subject, reason, p.now())
	if completion := attempt.Finish(err); completion != nil {
		p.LogAuditCompletionFailure(completion)
	}
	if err != nil {
		return SkillProposalView{}, err
	}
	p.tellProposer(who.Tenant, saved, "declined",
		saved.Source.Name+" was not added to the workspace",
		p.Names(who.Tenant).Of(who.Subject)+" declined it: "+saved.Reason)
	p.maintainSoon(who.Tenant, skillProposals{p}, pr.ID)
	return p.proposalView(who, saved, false), nil
}

// tellProposer puts one message in a proposal's proposer's inbox, once for
// each what. A message that cannot be kept is logged.
func (p *Platform) tellProposer(tenant string, pr library.Proposal, what, subject, text string) {
	m := inbox.Message{
		Kind: inbox.KindResult, To: pr.By, Subject: subject,
		From: inbox.From{Kind: "system", Name: SystemSender}, Severity: inbox.Info,
		Source: inbox.Source{Project: pr.Source.Scope.Project},
		Parts:  []inbox.Part{{Type: inbox.PartText, State: inbox.PartInfo, Text: text}},
	}
	if _, _, err := p.Inbox.RaiseOnce(tenant, "skill.proposal:"+pr.ID+":"+what, m, p.now()); err != nil {
		p.log.Warn("platform: the proposer of a skill could not be told", "tenant", tenant, "proposal", pr.ID, "error", err)
	}
}

// publishedFromProposal tells a proposal's proposer once its workspace
// revision is published.
func (p *Platform) publishedFromProposal(tenant string, r library.Revision) {
	if r.Scope.Kind != "workspace" || r.From == nil || r.From.Proposal == "" {
		return
	}
	pr, err := p.SkillLibrary.Proposal(tenant, r.From.Proposal)
	if err != nil || pr.State != library.ProposalApproved {
		return
	}
	p.tellProposer(tenant, pr, "published", r.Name+" is now a workspace skill",
		"Every project can use "+r.Name+" now, as version "+strconv.Itoa(r.Version)+" of the workspace's skill.")
}

// skillReviewers are whom a proposal's suggestion is for: the owners the
// root project names who may read alerts and write the workspace library,
// each a person or a role, at most maxOwnersTold; else role:admin, when it
// may. false is nobody.
func (p *Platform) skillReviewers(tenant string) ([]string, bool) {
	tree := p.ProjectTree(tenant)
	pol := p.cfg.Policy
	if pol == nil {
		pol = auth.DefaultPolicy()
	}
	acts := func(who string) bool {
		var as auth.Principal
		if role, ok := strings.CutPrefix(who, projects.RolePrefix); ok {
			as = auth.Principal{Subject: who, Tenant: tenant, Kind: auth.User, Roles: []auth.Role{auth.Role(role)}}.WithPolicy(pol)
		} else {
			as = p.invitationReader(tenant, who)
		}
		return as.Subject != "" && as.Can(auth.AlertsRead) && as.Can(auth.ProjectsWrite) && as.Can(auth.ProjectsGovern) &&
			tree.Resolve(projects.Root, ReaderOf(as)).Role == projects.Owner
	}
	var out []string
	if root, ok := tree.Get(projects.Root); ok {
		for _, m := range root.Members {
			if m.Role == projects.Owner && m.Who != projects.Everyone && !slices.Contains(out, m.Who) && acts(m.Who) {
				out = append(out, m.Who)
			}
		}
	}
	if len(out) > 0 {
		slices.Sort(out)
		return out[:min(len(out), maxOwnersTold)], true
	}
	admin := alerts.RolePrefix + string(auth.Admin)
	if pol.HasRole(auth.Admin) && acts(admin) {
		return []string{admin}, true
	}
	return nil, false
}

// skillProposalAction is the console's path to a proposal on the Skills
// page: /library/skills?scope=workspace&proposal=<id>.
func skillProposalAction(id string) string {
	return "/library/skills?scope=workspace&proposal=" + url.QueryEscape(id)
}

// usedLine says a skill's uses in a line: "Used 3 times in 1 project by 2
// people."
func usedLine(u library.Usage) string {
	if u.Runs == 0 {
		return "Not used in 90 days."
	}
	times := strconv.Itoa(u.Runs) + " times"
	if u.Runs == 1 {
		times = "once"
	}
	n, people := len(u.Projects), u.People
	return fmt.Sprintf("Used %s in %d %s by %d %s.", times, n, plural(n, "project", "projects"), people, plural(people, "person", "people"))
}

// skillProposals is skill.proposed: an open proposal, for the reviewers. Its
// action opens the proposal on the Skills page, and it is done once the
// proposal is approved or declined.
type skillProposals struct{ p *Platform }

func (skillProposals) kind() string { return spec.SuggestionSkillProposed }

// targets are the workspace's open proposals, at most
// library.MaxOpenProposals.
func (k skillProposals) targets(_ context.Context, tenant string) ([]string, error) {
	list, err := k.p.SkillLibrary.Proposals(tenant, k.p.now())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, pr := range list {
		if pr.State == library.ProposalOpen {
			out = append(out, pr.ID)
		}
	}
	return out, nil
}

// returns no dismissed key: a reviewer who dismissed one finds it on the
// Skills page.
func (skillProposals) returns(suggestion, alerts.Dismissal) bool { return false }

// find is an open proposal, for the reviewers. Its title names the project
// and the skill, and its body the skill's uses when it was proposed.
func (k skillProposals) find(_ context.Context, tenant, id string) (suggestion, bool, error) {
	pr, err := k.p.SkillLibrary.Proposal(tenant, id)
	if err != nil {
		if errors.Is(err, library.ErrNotFound) {
			return suggestion{}, false, nil
		}
		return suggestion{}, false, err
	}
	if pr.State != library.ProposalOpen {
		return suggestion{}, false, nil
	}
	who, ok := k.p.skillReviewers(tenant)
	if !ok {
		return suggestion{}, false, nil
	}
	title := pr.Source.Scope.Project
	if project, ok := k.p.ProjectTree(tenant).Get(pr.Source.Scope.Project); ok {
		title = titleOf(project, k.p.Settings(tenant).WorkspaceName)
	}
	s := suggestion{
		kind: spec.SuggestionSkillProposed, key: suggestionKey(spec.SuggestionSkillProposed, pr.ID),
		who: strings.Join(who, ","), count: max(pr.Evidence.Uses.Runs, 1), oldest: pr.At, newest: pr.At,
	}
	body := usedLine(pr.Evidence.Uses)
	var words []string
	for _, f := range pr.Findings {
		if w := library.Fold(f.Word); f.Kind == library.FindingTerm && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	if n := len(words); n > 0 {
		body += fmt.Sprintf(" %d %s to allow or decline.", n, plural(n, "word", "words"))
	}
	s.alert = alerts.Alert{
		Kind: alerts.Suggestion, Priority: alerts.Low, Severity: alerts.Warning, State: alerts.OpenState,
		Project:     pr.Source.Scope.Project,
		Title:       title + " proposes " + pr.Source.Name,
		Body:        body,
		Action:      skillProposalAction(pr.ID),
		ResolveWhen: "The proposal is approved or declined.",
		Who:         who,
	}
	return s, true, nil
}
