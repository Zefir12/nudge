package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

func (s *server) releases(w http.ResponseWriter, r *http.Request) {
	action := deployments.ActionView
	if r.Method != http.MethodGet {
		action = deployments.ActionDeploy
	}
	if c, ok := s.userDeployCaller(w, r, action); ok {
		s.serveReleases(w, r, c)
	}
}

func (s *server) serveReleases(w http.ResponseWriter, r *http.Request, c deployCaller) {
	ctx := r.Context()
	var plan []deployments.Planned
	source := r.Header.Get("X-Nudge-Source")
	if value := r.PathValue("release"); value != "" {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "invalid release")
			return
		}
		rel, err := s.deployments.Release(ctx, c.d.ID, id, c.allowed)
		if err != nil {
			s.deploymentError(w, "release", err)
			return
		}
		switch r.Method {
		case http.MethodGet:
			s.writeJSON(w, http.StatusOK, rel)
			return
		case http.MethodDelete:
			if err := s.deployments.CancelPending(ctx, c.d.ID, id); err != nil {
				s.deploymentError(w, "cancel release", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if rel.Status != deployments.StatusFailed {
			s.writeError(w, http.StatusConflict, "only failed releases can be retried")
			return
		}
		req := deployments.ReleaseRequest{Variables: map[string]map[string]string{}}
		ids := []string{}
		for _, task := range rel.Tasks {
			if task.Status != deployments.StatusSucceeded {
				req.Targets = append(req.Targets, task.Name)
				req.Variables[task.Name] = task.Plan.Values
				ids = append(ids, task.Plan.Target.ID)
			}
		}
		cfg, err := s.deployments.Targets(ctx, c.d)
		if err != nil {
			s.deploymentError(w, "release targets", err)
			return
		}
		plan, err = cfg.Plan(req, ids)
		if err != nil {
			s.deploymentError(w, "retry release", err)
			return
		}
		source = rel.Source
		c.req.RetryOf = rel.ID
	} else if r.Method == http.MethodGet {
		ids, err := s.deployments.ReleaseIDs(ctx, c.d.ID)
		if err != nil {
			s.deploymentError(w, "release history", err)
			return
		}
		s.writeJSON(w, http.StatusOK, ids)
		return
	} else {
		var ok bool
		plan, ok = s.releasePlan(w, r, c)
		if !ok {
			return
		}
	}
	c.req.Delivery = r.Header.Get("Idempotency-Key")
	if strings.HasSuffix(r.Pattern, "/webhook") {
		stamp, err := strconv.ParseInt(r.Header.Get("X-Nudge-Timestamp"), 10, 64)
		now := s.now().Unix()
		if err != nil || stamp < now-300 || stamp > now+300 || c.req.Delivery == "" {
			s.writeError(w, http.StatusBadRequest, "webhook requires delivery key and fresh Unix timestamp")
			return
		}
	}
	id, err := s.deployments.StartRelease(ctx, c.d, c.req, source, plan, func(ctx context.Context, d deployments.Deployment, run deployments.Run, report deployments.Report) deployments.Outcome {
		return s.deployDeployment(ctx, d, run, c.user, report)
	})
	if err != nil {
		s.deploymentError(w, "start release", err)
		return
	}
	if r.URL.Query().Get("stream") == "1" {
		s.streamRelease(w, r, c, id)
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]int64{"id": id})
}

func (s *server) streamRelease(w http.ResponseWriter, r *http.Request, c deployCaller, id int64) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	seen := map[string]string{}
	for {
		rel, err := s.deployments.Release(r.Context(), c.d.ID, id, c.allowed)
		if err != nil {
			_ = enc.Encode(deployEvent{Error: "release unavailable"})
			return
		}
		for _, task := range rel.Tasks {
			msg := strings.TrimSpace(string(task.Status) + " " + task.Message)
			if seen[task.Name] != msg {
				if err := enc.Encode(deployEvent{Service: task.Name, Message: msg}); err != nil {
					return
				}
				seen[task.Name] = msg
			}
		}
		if rel.Status.Finished() {
			_ = enc.Encode(deployEvent{Run: id, Status: string(rel.Status)})
			return
		}
		if enc.Encode(deployEvent{}) != nil || http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
