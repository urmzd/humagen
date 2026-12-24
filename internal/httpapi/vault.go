package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/state"
)

func (s *Server) vaultRoute(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who auth.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if s.Authn == nil || s.Authn.primary == nil || s.Authn.Dev != nil || who.Kind != auth.User || !s.browserCall(r) {
			fail(w, http.StatusForbidden, "primary person sign-in required")
			return
		}
		h(w, r, who)
	}
}

func readVaultBody(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && media == "application/json" {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		dec.DisallowUnknownFields()
		if dec.Decode(v) == nil && dec.Decode(new(json.RawMessage)) == io.EOF {
			return true
		}
	}
	fail(w, http.StatusBadRequest, "invalid vault request")
	return false
}

func vaultFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, people.ErrDisabled):
		fail(w, http.StatusForbidden, "primary person sign-in required")
	case errors.Is(err, state.ErrInvalid):
		fail(w, http.StatusBadRequest, "invalid vault row")
	case errors.Is(err, state.ErrNotFound):
		notFound(w)
	case errors.Is(err, state.ErrConflict):
		fail(w, http.StatusConflict, "vault row already exists")
	default:
		fail(w, http.StatusInternalServerError, "vault unavailable")
	}
}

func (s *Server) storeVaultRow(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body platform.VaultWrite
	if !readVaultBody(w, r, 96<<10, &body) {
		return
	}
	if err := s.P.StoreVaultRow(r.Context(), who, body); err != nil {
		vaultFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) lookupVaultRow(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body platform.VaultSelector
	if !readVaultBody(w, r, 1024, &body) {
		return
	}
	row, err := s.P.LookupVaultRow(r.Context(), who, body)
	if err != nil {
		vaultFailure(w, err)
		return
	}
	ok(w, http.StatusOK, row)
}
