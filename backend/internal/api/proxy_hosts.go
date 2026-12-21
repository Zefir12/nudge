package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

func (s *server) proxyClient(w http.ResponseWriter, r *http.Request) *npm.Client {
	env, ok := s.npmEnvironment(w, r)
	if !ok {
		return nil
	}
	cfg, err := s.npm.Get(r.Context(), env)
	if err != nil {
		s.npmError(w, err)
		return nil
	}
	if cfg.URL == "" {
		s.writeError(w, http.StatusConflict, "connect Nginx Proxy Manager in environment settings first")
		return nil
	}
	c, err := s.npm.Client(r.Context(), env, cfg)
	if err != nil {
		s.npmError(w, err)
		return nil
	}
	w.Header().Set("Cache-Control", "no-store")
	return c
}

func (s *server) proxyChoices(w http.ResponseWriter, r *http.Request) {
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	choices, err := c.HostChoices(ctx)
	if err != nil {
		s.npmError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, choices)
}

func (s *server) proxyHosts(w http.ResponseWriter, r *http.Request) {
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	var id int64
	var err error
	if raw := r.PathValue("id"); raw != "" {
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			s.writeError(w, http.StatusBadRequest, "invalid proxy host ID")
			return
		}
		auditTarget(r, strconv.FormatInt(id, 10))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var out any
	status := http.StatusOK
	switch {
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && id == 0:
		out, err = c.Hosts(ctx)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		out, err = c.Host(ctx, id)
	case r.Method == http.MethodDelete:
		err = c.ChangeHost(ctx, id, "delete")
		status = http.StatusNoContent
	case r.Method == http.MethodPost && id != 0:
		action := "enable"
		if strings.HasSuffix(r.Pattern, "/disable") {
			action = "disable"
		}
		err = c.ChangeHost(ctx, id, action)
		status = http.StatusNoContent
	default:
		var in npm.HostInput
		if !s.decodeJSON(w, r, &in) {
			return
		}
		out, err = c.SaveHost(ctx, id, in)
		if id == 0 {
			status = http.StatusCreated
		}
	}
	if err != nil {
		s.npmError(w, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	s.writeJSON(w, status, out)
}
