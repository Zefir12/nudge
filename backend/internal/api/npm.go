package api

import (
	"errors"
	"net/http"
	"strconv"

	"git.zefirlabs.net/zefir/nudge/backend/internal/environments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

// NPM is reached from the server independently of an agent's online status.
func (s *server) npmEnvironment(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("env"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusNotFound, "environment not found")
		return 0, false
	}
	_, err = s.envs.Get(r.Context(), id)
	if errors.Is(err, environments.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "environment not found")
		return 0, false
	}
	if err != nil {
		s.internalError(w, "get environment", err)
		return 0, false
	}
	return id, true
}

func (s *server) npmConnection(w http.ResponseWriter, r *http.Request) {
	id, ok := s.npmEnvironment(w, r)
	if !ok {
		return
	}
	var cfg npm.Settings
	var err error
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		cfg, err = s.npm.Get(r.Context(), id)
	} else {
		var in npm.Input
		if !s.decodeJSON(w, r, &in) {
			return
		}
		cfg, err = s.npm.Connect(r.Context(), id, in, r.Method == http.MethodPut)
	}
	if err != nil {
		s.npmError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, cfg)
}

func (s *server) npmError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, npm.ErrMissing):
		s.writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, npm.ErrConflict):
		s.writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, npm.ErrPermission):
		s.writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, npm.ErrUpload):
		s.writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, npm.ErrRouting), errors.Is(err, npm.ErrCertificate), errors.Is(err, npm.ErrKeyPair), errors.Is(err, npm.ErrInvalidHost), errors.Is(err, npm.ErrInput), errors.Is(err, npm.ErrPassword):
		s.writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, npm.ErrTimeout):
		s.writeError(w, http.StatusGatewayTimeout, err.Error())
	case errors.Is(err, npm.ErrConnection), errors.Is(err, npm.ErrLogin), errors.Is(err, npm.ErrVersion):
		s.writeError(w, http.StatusBadGateway, err.Error())
	default:
		s.internalError(w, "NPM connection", err)
	}
}
