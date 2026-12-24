package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/memory"
)

func (s *Server) editPersonalMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner := memory.PersonalOwner(who.Subject)
	if !s.P.Seer(who).MemoryOwner(owner) {
		notFound(w)
		return
	}
	s.editOwnedMemory(w, r, who, owner, "PUT /api/me/memory/{id}", string(auth.RunsWrite))
}
func (s *Server) editAgentMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner, found := s.agentToChange(w, r, who)
	if !found {
		return
	}
	s.editOwnedMemory(w, r, who, owner, "PUT /api/agents/{name}/memory/{id}", string(auth.AgentsWrite))
}
func (s *Server) editProjectMemory(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	owner, found := s.projectOwner(w, r, who, true)
	if !found {
		return
	}
	s.editOwnedMemory(w, r, who, owner, "PUT /api/projects/{name}/memory/{id}", string(auth.ProjectsWrite))
}

// editOwnedMemory is editMemory for a note a person, an agent or a project
// keeps, its audit record filed under that owner.
func (s *Server) editOwnedMemory(w http.ResponseWriter, r *http.Request, who auth.Principal, owner, route, rule string) {
	s.editMemory(w, r, who, owner, r.PathValue("id"), auditedOwner(audit.Change{Action: "memory.edit", Resource: "memory", Route: route, Rule: rule}, owner))
}

// editMemory corrects one note of an owner's, keeping where it came from. The
// caller has checked that who may change that owner's notes; change is the
// audit record, which this completes with the note and what it was.
func (s *Server) editMemory(w http.ResponseWriter, r *http.Request, who auth.Principal, owner, id string, change audit.Change) {
	var before *memory.Note
	notes, err := s.P.Memory.List(who.Tenant, owner)
	if err != nil {
		s.problem(w, err)
		return
	}
	for _, note := range notes {
		if note.ID == id {
			copy := note
			before = &copy
			break
		}
	}
	if before == nil {
		notFound(w)
		return
	}
	var body struct {
		Text    string          `json:"text"`
		Kind    *memory.Kind    `json:"kind"`
		Expires json.RawMessage `json:"expires_at"`
	}
	if !decode(w, r, &body) {
		return
	}
	var details *memory.Details
	if body.Kind != nil || len(body.Expires) > 0 {
		next := before.Details
		if body.Kind != nil {
			next.Kind = *body.Kind
		}
		if len(body.Expires) > 0 {
			next.ExpiresAt = time.Time{}
			if err := json.Unmarshal(body.Expires, &next.ExpiresAt); err != nil {
				fail(w, 400, "invalid memory expiry")
				return
			}
		}
		details = &next
	}
	change.ID, change.Before = before.ID, map[string]string{"kind": string(before.Kind), "status": string(before.Status)}
	attempt, err := s.P.BeginAudit(who, change)
	if err != nil {
		s.problem(w, err)
		return
	}
	note, err := s.P.Memory.Edit(who.Tenant, owner, before.ID, body.Text, who.Subject, time.Now(), details)
	if completion := attempt.Finish(err); completion != nil {
		s.P.LogAuditCompletionFailure(completion)
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, 200, s.viewNoteAs(who, note))
}

// auditedOwner files an audit record of a change to an owner's notes under
// that owner: a project's, a person's, or an agent's, with the project it
// keeps them in when that is not the workspace.
func auditedOwner(change audit.Change, owner string) audit.Change {
	if project, ok := memory.OwnerProject(owner); ok {
		change.Scope, change.Project = "project", project
	} else if subject, ok := memory.OwnerPerson(owner); ok {
		change.Scope, change.Subject = "personal", subject
	} else if project, agent, ok := memory.OwnerAgent(owner); ok {
		change.Scope, change.Agent, change.Project = "agent", agent, project
	} else {
		change.Scope, change.Agent = "agent", owner
	}
	return change
}
