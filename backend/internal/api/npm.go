package api

import (
	"errors"
	"net/http"
	"strconv"

	"git.zefirlabs.net/zefir/nudge/backend/internal/environments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

// NPM is reached from the server independently of an agent's online status.
func (s *server) npmConnection(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("env"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	_, err = s.envs.Get(r.Context(), id)
	if errors.Is(err, environments.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if err != nil {
		s.internalError(w, "get environment", err)
		return
	}
	var cfg npm.Settings
	if r.Method == http.MethodGet {
		cfg, err = s.npm.Get(r.Context(), id)
	} else {
		var in npm.Input
		if !s.decodeJSON(w, r, &in) {
			return
		}
		cfg, err = s.npm.Connect(r.Context(), id, in, r.Method == http.MethodPut)
	}
	switch {
	case err == nil:
		s.writeJSON(w, http.StatusOK, cfg)
	case errors.Is(err, npm.ErrInput), errors.Is(err, npm.ErrPassword):
		s.writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, npm.ErrTimeout):
		s.writeError(w, http.StatusGatewayTimeout, err.Error())
	case errors.Is(err, npm.ErrConnection), errors.Is(err, npm.ErrLogin), errors.Is(err, npm.ErrVersion):
		s.writeError(w, http.StatusBadGateway, err.Error())
	default:
		s.internalError(w, "NPM connection", err)
	}
}
