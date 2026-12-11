package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/projects"
)

func personalLibraryScope(who auth.Principal, scope library.Scope) (library.Scope, error) {
	if scope.Kind == "personal" {
		if scope.Subject != "" && scope.Subject != who.Subject {
			return library.Scope{}, library.ErrNotFound
		}
		scope.Subject = who.Subject
	}
	return scope, nil
}

// skillView is a revision as a route answers with it: what its reader may
// see of it (LibraryView), and the hash of its package.
type skillView struct {
	library.Revision
	// PackageHash is the snapshot hash over every file's path and content,
	// the one a run that uses the revision is pinned with. A folder that
	// hashes the same holds the same package. Empty for a revision from
	// before packages, which holds instructions only.
	PackageHash string `json:"package_hash,omitempty"`
	// TestResults are the verdicts of an unpublished revision's finished
	// tests, among those its reader may see (platform.SkillTestResults).
	// Only a skill's history carries them.
	TestResults []platform.SkillTestResult `json:"test_results,omitempty"`
}

// skillView hashes the package before a caller drops its files.
func (s *Server) skillView(who auth.Principal, r library.Revision) skillView {
	view := skillView{Revision: s.P.LibraryView(who, r)}
	if r.Files != nil {
		if pkg, err := r.Package(); err == nil {
			view.PackageHash = pkg.Hash
		}
	}
	return view
}

func (s *Server) listLibrarySkills(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	kind := r.URL.Query().Get("scope")
	if kind == "" {
		kind = "workspace"
	}
	scope, err := personalLibraryScope(who, library.Scope{Kind: kind, Project: projects.NameOf(r.URL.Query().Get("project"))})
	if err == nil {
		err = s.P.LibraryScope(who, scope, false)
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	// A skill this server cannot read, such as one a later release wrote
	// past its bounds, is named under unreadable and fails only itself.
	rows, unreadable, err := s.P.SkillLibrary.List(who.Tenant, scope)
	if err != nil {
		s.problem(w, err)
		return
	}
	views := make([]skillView, len(rows))
	for i := range rows {
		views[i] = s.skillView(who, rows[i])
		views[i].Files = nil // Package content is loaded only after opening a skill.
	}
	ok(w, 200, map[string]any{"skills": views, "unreadable": unreadable})
}
func (s *Server) draftLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body struct {
		Scope      library.Scope      `json:"scope"`
		Definition library.Definition `json:"definition"`
		Version    int                `json:"version"`
		// Via is "import" for a draft read from a skill folder, which the
		// revision records, or empty for one saved in the editor.
		Via string `json:"via"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Via != "" && body.Via != library.ViaImport {
		fail(w, 400, "via is import, or left out")
		return
	}
	scope, err := personalLibraryScope(who, body.Scope)
	if err != nil {
		s.problem(w, err)
		return
	}
	var row library.Revision
	if body.Via == library.ViaImport {
		row, err = s.P.ImportSkill(who, scope, body.Definition, body.Version)
	} else {
		row, err = s.P.DraftSkill(who, scope, body.Definition, body.Version, nil)
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 201, s.skillView(who, row))
}
func (s *Server) getLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	row, err := s.P.LibrarySkill(who, r.PathValue("id"))
	if err != nil {
		s.problem(w, err)
		return
	}
	rows, err := s.P.SkillLibrary.History(who.Tenant, row.Scope, row.Name)
	if err != nil {
		s.problem(w, err)
		return
	}
	views := make([]skillView, len(rows))
	for i := range rows {
		views[i] = s.skillView(who, rows[i])
		if views[i].TestResults, err = s.P.SkillTestResults(who, rows[i]); err != nil {
			s.problem(w, err)
			return
		}
	}
	// Its uses in 13 weeks, by every revision (RFC 0020).
	usage, err := s.P.SkillUsage(who, row.ID)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, map[string]any{"revisions": views, "usage": usage})
}
func (s *Server) skillRevision(w http.ResponseWriter, r *http.Request, who auth.Principal) (library.Revision, bool) {
	latest, err := s.P.LibrarySkill(who, r.PathValue("id"))
	if err != nil {
		s.problem(w, err)
		return library.Revision{}, false
	}
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || version < 1 {
		s.problem(w, library.ErrNotFound)
		return library.Revision{}, false
	}
	row, err := s.P.SkillLibrary.Get(who.Tenant, latest.Scope, latest.Name, version)
	if err != nil {
		s.problem(w, err)
		return library.Revision{}, false
	}
	return row, true
}
func (s *Server) testLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	row, found := s.skillRevision(w, r, who)
	if !found {
		return
	}
	var body struct {
		Agent   string `json:"agent"`
		Project string `json:"project"`
		Text    string `json:"text"`
	}
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Text) == "" || len(body.Text) > 32000 {
		fail(w, 400, "a skill test needs a bounded request")
		return
	}
	// A test names no person, so a Slack app's credential starts none.
	if err := s.P.MayAskForNobody(who); err != nil {
		s.problem(w, err)
		return
	}
	run, err := s.P.TestSkill(r.Context(), who, row.ID, row.Version, body.Agent, body.Project, body.Text)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 202, run)
}
func (s *Server) publishLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	row, found := s.skillRevision(w, r, who)
	if !found {
		return
	}
	saved, err := s.P.PublishSkill(who, row.ID, row.Version)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, s.skillView(who, saved))
}
func (s *Server) promoteLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	row, found := s.skillRevision(w, r, who)
	if !found {
		return
	}
	var body struct {
		Scope   library.Scope `json:"scope"`
		Version int           `json:"version"`
	}
	if !decode(w, r, &body) {
		return
	}
	scope, err := personalLibraryScope(who, body.Scope)
	if err != nil {
		s.problem(w, err)
		return
	}
	if scope == row.Scope {
		s.problem(w, library.ErrInvalid)
		return
	}
	saved, err := s.P.DraftSkill(who, scope, row.Definition, body.Version, &library.Provenance{Scope: row.Scope, Name: row.Name, Version: row.Version})
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 201, s.skillView(who, saved))
}

// proposeLibrarySkill offers a published project revision to the workspace,
// as an owner of its project (RFC 0020). With preview it answers what would
// be sent, the evidence and the content check's findings, and writes
// nothing.
func (s *Server) proposeLibrarySkill(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	row, found := s.skillRevision(w, r, who)
	if !found {
		return
	}
	var body struct {
		Preview bool `json:"preview"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Preview {
		check, err := s.P.CheckProposal(r.Context(), who, row.ID, row.Version)
		if err != nil {
			s.problem(w, err)
			return
		}
		ok(w, 200, check)
		return
	}
	proposal, err := s.P.ProposeSkill(r.Context(), who, row.ID, row.Version)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 201, proposal)
}

// listSkillProposals lists the proposals the caller may read: every one for
// a person who may write the workspace library, their own for anyone else.
func (s *Server) listSkillProposals(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	list, mayReview, err := s.P.SkillProposals(who)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, map[string]any{"proposals": list, "may_review": mayReview})
}

func (s *Server) getSkillProposal(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	proposal, err := s.P.SkillProposal(who, r.PathValue("id"))
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, proposal)
}

func (s *Server) approveSkillProposal(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body struct {
		Allow []string `json:"allow"`
	}
	if !decode(w, r, &body) {
		return
	}
	proposal, err := s.P.ApproveProposal(r.Context(), who, r.PathValue("id"), body.Allow)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, proposal)
}

func (s *Server) declineSkillProposal(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	proposal, err := s.P.DeclineProposal(who, r.PathValue("id"), body.Reason)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, proposal)
}
