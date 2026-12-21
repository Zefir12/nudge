package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

func (s *server) certificateProviders(w http.ResponseWriter, r *http.Request) {
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	providers, err := c.DNSProviders(r.Context())
	if err != nil {
		s.npmError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, providers)
}

func (s *server) certificates(w http.ResponseWriter, r *http.Request) {
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		certs, err := c.Certificates(ctx)
		if err != nil {
			s.npmError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, certs)
		return
	}
	raw := r.PathValue("id")
	if raw == "" {
		var in npm.CertificateInput
		if !s.decodeJSON(w, r, &in) {
			return
		}
		id, err := c.CreateCertificate(ctx, in)
		if err != nil {
			s.npmError(w, err)
			return
		}
		auditTarget(r, strconv.FormatInt(id, 10))
		s.writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
		return
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, http.StatusBadRequest, "invalid certificate ID")
		return
	}
	auditTarget(r, strconv.FormatInt(id, 10))
	if r.Method == http.MethodDelete {
		err = c.DeleteCertificate(ctx, id)
	} else {
		err = c.Renew(ctx, id)
		if err != nil && s.webhooks != nil {
			// The browser may have disconnected during a long renewal.
			notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			envID, parseErr := strconv.ParseInt(r.PathValue("env"), 10, 64)
			if parseErr == nil {
				if env, getErr := s.envs.Get(notifyCtx, envID); getErr == nil {
					s.webhooks.RenewalFailed(notifyCtx, env, id)
				}
			}
		}
	}
	if err != nil {
		s.npmError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
