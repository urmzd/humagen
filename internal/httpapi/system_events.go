package httpapi

import (
	"errors"
	"net/http"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
)

// Settings › Workspace › Events and Automations › Housekeeping (RFC 0021).

// listSettingsEvents answers GET /api/settings/events: every system event,
// the workspace's choice for it and the agents its picker may offer.
func (s *Server) listSettingsEvents(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	events, err := s.P.SettingsEvents(r.Context(), who)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, map[string]any{"events": events})
}

// listHousekeepingEvents answers GET /api/housekeeping/events: one row for
// each default handler.
func (s *Server) listHousekeepingEvents(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	events, err := s.P.HousekeepingEvents(r.Context(), who)
	if err != nil {
		s.problem(w, err)
		return
	}
	if events == nil {
		events = []platform.HousekeepingEvent{}
	}
	ok(w, http.StatusOK, map[string]any{"events": events})
}

// listHousekeepingRuns answers GET /api/housekeeping/runs?job=&before=: one
// page of a job's records, newest first, that the caller may read.
func (s *Server) listHousekeepingRuns(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	q := r.URL.Query()
	runs, next, err := s.P.HousekeepingRuns(r.Context(), who, q.Get("job"), q.Get("before"))
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, map[string]any{"runs": runs, "next": next})
}

// retryDeadEvent answers POST /api/housekeeping/events/{id}/retry: one dead
// event sent to its handler again.
func (s *Server) retryDeadEvent(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	err := s.P.RetryDeadEvent(r.Context(), who, r.PathValue("id"))
	switch {
	case errors.Is(err, platform.ErrNotDead):
		fail(w, http.StatusNotFound, "not found")
	case err != nil:
		fail(w, http.StatusConflict, "the event could not be handled: it stays set aside")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
