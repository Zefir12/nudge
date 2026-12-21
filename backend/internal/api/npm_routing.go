package api

import (
	"net/http"
	"strconv"

	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

func (s *server) npmRouting(w http.ResponseWriter, r *http.Request) {
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	kind := r.PathValue("kind")
	var id int64
	var err error
	if raw := r.PathValue("id"); raw != "" {
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			s.writeError(w, http.StatusBadRequest, "invalid routing ID")
			return
		}
		auditTarget(r, kind+"/"+strconv.FormatInt(id, 10))
	}
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		rows, err := c.Rules(ctx, kind)
		if err != nil {
			s.npmError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodDelete:
		if err := c.DeleteRule(ctx, kind, id); err != nil {
			s.npmError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		var input npm.Rule
		if !s.decodeJSON(w, r, &input) {
			return
		}
		saved, err := c.SaveRule(ctx, kind, id, input)
		if err != nil {
			s.npmError(w, err)
			return
		}
		status := http.StatusOK
		if id == 0 {
			status = http.StatusCreated
			auditTarget(r, kind+"/"+strconv.FormatInt(saved.ID, 10))
		}
		s.writeJSON(w, status, saved)
	}
}
