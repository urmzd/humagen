package httpapi

import (
	"net/http"
	"time"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
	"github.com/urmzd/humagen/pkg/projects"
)

// A memory is asked in words, deleted whole, and turned on or off.

// memoryAnswerView is a request's answer as the API shows it: notes with
// the names of the people who wrote them.
type memoryAnswerView struct {
	Answer    string     `json:"answer"`
	Used      []noteView `json:"used"`
	Proposals []noteView `json:"proposals"`
	Run       string     `json:"run"`
}

// askMemory answers a request to notes and files what it asks to change as
// proposals. The answer comes from a model, so the request waits for it,
// longer than the server's write timeout.
func (s *Server) askMemory(w http.ResponseWriter, r *http.Request, who auth.Principal, owner, project string) {
	var body struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &body) {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
	got, err := s.P.AskMemory(r.Context(), who, owner, project, body.Text)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, memoryAnswerView{Answer: got.Answer, Used: s.viewNotesAs(who, got.Used), Proposals: s.viewNotesAs(who, got.Proposals), Run: got.Run})
}

// askAgentMemory is askMemory for an agent's notes, filed in the project the
// notes are for, or else the one the agent lives in.
func (s *Server) askAgentMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner, found := s.agentToChange(w, r, who)
	if !found {
		return
	}
	project, agent, _ := memory.OwnerAgent(owner)
	if project == projects.Root {
		if home, homed := s.P.Projects.Tree(who.Tenant).Home(agent); homed {
			project = home
		}
	}
	s.askMemory(w, r, who, owner, project)
}

// askPersonalMemory is askMemory for a person's own notes, filed in their
// personal project, which only they read.
func (s *Server) askPersonalMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner := memory.PersonalOwner(who.Subject)
	if !s.P.Seer(who).MemoryOwner(owner) {
		fail(w, http.StatusForbidden, "personal memory requires a person")
		return
	}
	personal, err := s.P.PersonalProject(who)
	if err != nil {
		s.problem(w, err)
		return
	}
	s.askMemory(w, r, who, owner, personal.Name)
}

// forgetAllMemory deletes every note and proposal an owner holds, history
// included. Whether its memory is on is left as it is.
func (s *Server) forgetAllMemory(w http.ResponseWriter, who auth.Principal, owner, route, rule string) {
	attempt, err := s.P.BeginAudit(who, auditedOwner(audit.Change{Action: "memory.forget_all", Resource: "memory", ID: owner, Route: route, Rule: rule}, owner))
	if err != nil {
		s.problem(w, err)
		return
	}
	err = s.P.ForgetAllMemory(who.Tenant, owner)
	if auditErr := attempt.Finish(err); auditErr != nil {
		s.P.LogAuditCompletionFailure(auditErr)
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) forgetAgentMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner, found := s.agentToChange(w, r, who)
	if !found {
		return
	}
	s.forgetAllMemory(w, who, owner, "DELETE /api/agents/{name}/memory", string(auth.AgentsWrite))
}

func (s *Server) forgetAllPersonalMemory(w http.ResponseWriter, _ *http.Request, who auth.Principal) {
	owner := memory.PersonalOwner(who.Subject)
	if !s.P.Seer(who).MemoryOwner(owner) {
		fail(w, http.StatusForbidden, "personal memory requires a person")
		return
	}
	s.forgetAllMemory(w, who, owner, "DELETE /api/me/memory", string(auth.RunsWrite))
}

// agentMemorySettings is how an agent's memory is kept: whether it is on,
// and which agent writes it after a turn, "" for none or one the reader may
// not read.
type agentMemorySettings struct {
	On     bool   `json:"on"`
	Writer string `json:"writer"`
}

func (s *Server) agentMemorySettingsOf(who auth.Principal, agent string) (agentMemorySettings, error) {
	off, err := s.P.Memory.Off(who.Tenant, s.P.NotesAgent(who.Tenant, agent))
	if err != nil {
		return agentMemorySettings{}, err
	}
	writer := s.P.Settings(who.Tenant).MemoryAgent
	if writer != "" && !s.P.Seer(who).Agent(writer) {
		writer = ""
	}
	return agentMemorySettings{On: !off, Writer: writer}, nil
}

// getAgentMemorySettings reads whether an agent's memory is on, across the
// workspace and every project.
func (s *Server) getAgentMemorySettings(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if _, found := s.agentOwner(w, r, who); !found {
		return
	}
	got, err := s.agentMemorySettingsOf(who, r.PathValue("name"))
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, got)
}

// putAgentMemorySettings turns an agent's memory on or off. Off, its notes
// are kept but not sent to its turns, and nothing is proposed for it.
func (s *Server) putAgentMemorySettings(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	// The agent first: one the caller may not see and one that does not
	// exist answer alike, whatever the body says.
	owner, found := s.agentToChange(w, r, who)
	if !found {
		return
	}
	if r.URL.Query().Get("project") != "" {
		fail(w, http.StatusBadRequest, "an agent's memory is turned on or off across every project")
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.On == nil {
		fail(w, http.StatusBadRequest, "say whether memory is on")
		return
	}
	before := map[string]string{}
	if off, err := s.P.Memory.Off(who.Tenant, owner); err == nil {
		before["on"] = boolWord(!off)
	}
	attempt, err := s.P.BeginAudit(who, auditedOwner(audit.Change{Action: "memory.settings", Resource: "memory", ID: owner, Route: "PUT /api/agents/{name}/memory/settings", Rule: string(auth.AgentsWrite), Before: before, After: map[string]string{"on": boolWord(*body.On)}}, owner))
	if err != nil {
		s.problem(w, err)
		return
	}
	err = s.P.Memory.SetOff(who.Tenant, owner, !*body.On)
	if auditErr := attempt.Finish(err); auditErr != nil {
		s.P.LogAuditCompletionFailure(auditErr)
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	got, err := s.agentMemorySettingsOf(who, owner)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, got)
}

func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
