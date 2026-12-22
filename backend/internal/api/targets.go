package api

import (
	"net/http"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

func (s *server) deploymentTargets(w http.ResponseWriter, r *http.Request) {
	action := deployments.ActionView
	if r.Method == http.MethodPut {
		action = deployments.ActionEdit
	}
	d, ok := s.authorizeDeployment(w, r, action)
	if !ok {
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var c deployments.Configuration
		if !s.decodeJSON(w, r, &c) {
			return
		}
		if err := c.Validate(); err != nil {
			s.deploymentError(w, "validate target bindings", err)
			return
		}
		locked := map[string]bool{}
		for _, t := range c.Targets {
			if !stacks.ValidName(t.Stack) || t.Environment <= 0 {
				s.writeError(w, http.StatusBadRequest, "invalid target")
				return
			}
			key := stackKey(t.Environment, t.Stack)
			if !locked[key] {
				if !s.lockStack(key) {
					s.writeError(w, http.StatusConflict, "stack busy")
					return
				}
				defer s.unlockStack(key)
				locked[key] = true
			}
			if _, err := s.envs.Get(ctx, t.Environment); err != nil {
				s.writeError(w, http.StatusBadRequest, "unknown environment")
				return
			}
			if _, err := s.stackDir(t.Environment).Read(t.Stack); err != nil {
				s.writeError(w, http.StatusBadRequest, "target stack unavailable")
				return
			}
		}
		if err := s.deployments.ReplaceTargets(ctx, d, c); err != nil {
			s.deploymentError(w, "replace targets", err)
			return
		}
	}
	c, err := s.deployments.Targets(ctx, d)
	if err != nil {
		s.deploymentError(w, "read targets", err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}
