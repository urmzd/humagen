package httpapi

import (
	"errors"
	"net/http"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/push"
)

// getPush says whether push notifications can reach the caller, and the key
// their browser subscribes with.
func (s *Server) getPush(w http.ResponseWriter, _ *http.Request, who auth.Principal) {
	key, err := s.P.PushKey(who)
	if errors.Is(err, platform.ErrPushUnavailable) {
		ok(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, map[string]any{"available": true, "public_key": key})
}

// addPushDevice turns push notifications on for the browser that asks, or
// says that it still has them.
func (s *Server) addPushDevice(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in push.Subscription
	if !decode(w, r, &in) {
		return
	}
	id, err := s.P.AddPushDevice(r.Context(), who, in)
	if err != nil {
		s.problem(w, err)
		return
	}
	ok(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) removePushDevice(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if err := s.P.RemovePushDevice(who, r.PathValue("id")); err != nil {
		s.problem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
