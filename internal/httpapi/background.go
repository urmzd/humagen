package httpapi

import (
	"errors"
	"net/http"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/background"
)

// backgroundList is the caller's own background work.
type backgroundList struct {
	Items []platform.BackgroundView `json:"items"`
}

// listBackground answers the caller's watches, goals and tasks: what is still
// running, then what ended. Nobody reads another person's.
func (s *Server) listBackground(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if who.Kind != auth.User || who.Subject == "" {
		ok(w, http.StatusOK, backgroundList{Items: []platform.BackgroundView{}})
		return
	}
	items, err := s.P.ListBackground(who)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, backgroundList{Items: items})
}

// stopBackground stops one of the caller's own. Another person's, or one
// that does not exist, is not found.
func (s *Server) stopBackground(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	v, err := s.P.StopBackground(who, r.PathValue("id"))
	if errors.Is(err, background.ErrNotFound) {
		fail(w, http.StatusNotFound, "no such background work")
		return
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, v)
}

// moveCommand asks for a command an agent is running now to go on in the
// background. Its worker moves it, so the answer is only that it was asked.
func (s *Server) moveCommand(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Run      string              `json:"run"`
		Command  string              `json:"command"`
		Lifetime background.Lifetime `json:"lifetime"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.P.ThreadRecord(who.Tenant, r.PathValue("id")); err != nil {
		s.problem(w, err)
		return
	}
	err := s.P.MoveCommand(who, r.PathValue("id"), in.Run, in.Command, in.Lifetime)
	switch {
	case errors.Is(err, background.ErrNotFound):
		fail(w, http.StatusNotFound, "that command is no longer running")
	case errors.Is(err, background.ErrInvalid):
		fail(w, http.StatusBadRequest, `lifetime is "session" or "detached"`)
	case err != nil:
		s.problem(w, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// setCommandLifetime changes whether one of the caller's background commands
// ends with its session.
func (s *Server) setCommandLifetime(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Lifetime background.Lifetime `json:"lifetime"`
	}
	if !decode(w, r, &in) {
		return
	}
	v, err := s.P.SetCommandLifetime(who, r.PathValue("id"), in.Lifetime)
	switch {
	case errors.Is(err, background.ErrNotFound):
		fail(w, http.StatusNotFound, "no such background command")
	case errors.Is(err, background.ErrInvalid):
		fail(w, http.StatusBadRequest, `lifetime is "session" or "detached"`)
	case err != nil:
		s.problem(w, err)
	default:
		ok(w, http.StatusOK, v)
	}
}
