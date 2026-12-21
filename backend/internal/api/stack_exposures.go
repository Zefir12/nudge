package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

// Only service labels are read from Docker. Compose files, container settings
// and stack environment variables never enter the NPM request.
func (s *server) stackExposures(w http.ResponseWriter, r *http.Request) {
	name, ok := s.stackName(w, r)
	if !ok {
		return
	}
	id, ok := s.npmEnvironment(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		key := stackKey(id, name)
		if !s.lockStack(key) {
			s.writeError(w, http.StatusConflict, "the stack is being changed")
			return
		}
		defer s.unlockStack(key)
	}
	names, err := s.stackDir(id).List()
	if err != nil {
		s.internalError(w, "list stacks", err)
		return
	}
	if !slices.Contains(names, name) {
		s.writeError(w, http.StatusNotFound, "stack not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		links, err := s.npm.Links(r.Context(), id, name)
		if err != nil {
			s.npmError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, links)
		return
	}
	var in npm.ExposureInput
	if !s.decodeJSON(w, r, &in) {
		return
	}
	env, dockerClient, ok := s.environment(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dockerTimeout)
	items, err := projectContainers(ctx, dockerClient, name)
	cancel()
	if err != nil {
		s.dockerError(w, r, env, "list stack services", err)
		return
	}
	found := false
	for _, item := range items {
		if item.Labels[stacks.ProjectLabel] == name && item.Labels[stacks.ServiceLabel] == in.Service && strings.TrimSpace(in.Service) != "" {
			found = true
			break
		}
	}
	if !found {
		s.writeError(w, http.StatusNotFound, "service has no container in this stack")
		return
	}
	c := s.proxyClient(w, r)
	if c == nil {
		return
	}
	auditTarget(r, name+"/"+in.Service)
	result, err := s.npm.Expose(r.Context(), c, id, name, in)
	if err != nil {
		if result.Error != "" {
			fields := map[string]string{"certificate_id": strconv.FormatInt(result.CertificateID, 10)}
			if result.HostID != 0 {
				fields["host_id"] = strconv.FormatInt(result.HostID, 10)
			}
			s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": result.Error, "fields": fields})
			return
		}
		s.npmError(w, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, result)
}
