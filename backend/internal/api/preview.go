package api

import (
	"net/http"
	"slices"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.userDeployCaller(w, r, deployments.ActionDeploy); ok {
		s.servePreview(w, r, c)
	}
}

func (s *server) releasePlan(w http.ResponseWriter, r *http.Request, c deployCaller) ([]deployments.Planned, bool) {
	var req deployments.ReleaseRequest
	if !s.decodeJSON(w, r, &req) {
		return nil, false
	}
	if req.Rollout != "" {
		if c.allowed != nil || !s.deploymentActor(r).Admin {
			s.writeError(w, http.StatusForbidden, "rollout gates require an administrator")
			return nil, false
		}
		if s.rollouts == nil {
			s.writeError(w, http.StatusServiceUnavailable, "rollouts unavailable")
			return nil, false
		}
		job, err := s.rollouts.Load(r.Context(), c.d.ID)
		if err != nil || job.Status.Candidate != req.Rollout {
			s.writeError(w, http.StatusConflict, "unknown rollout candidate")
			return nil, false
		}
	}
	if p := req.Promotion; p != nil {
		if c.allowed != nil {
			s.writeError(w, http.StatusForbidden, "promotion requires a user")
			return nil, false
		}
		from, err := s.deployments.Authorize(r.Context(), s.deploymentActor(r), p.Deployment, deployments.ActionEdit)
		if err != nil {
			s.deploymentError(w, "source deployment", err)
			return nil, false
		}
		if from.ID == c.d.ID && !p.AcknowledgeRollback {
			s.writeError(w, http.StatusBadRequest, "acknowledge rollback first: database migrations are not reversed")
			return nil, false
		}
		rel, err := s.deployments.Release(r.Context(), from.ID, p.Release, nil)
		if err != nil {
			s.deploymentError(w, "source release", err)
			return nil, false
		}
		if err := req.Promote(rel); err != nil {
			s.deploymentError(w, "promote images", err)
			return nil, false
		}
	}
	cfg, err := s.deployments.Targets(r.Context(), c.d)
	if err != nil {
		s.deploymentError(w, "read targets", err)
		return nil, false
	}
	plan, err := cfg.Plan(req, c.allowed)
	if err != nil {
		s.deploymentError(w, "plan release", err)
		return nil, false
	}
	return plan, true
}

func (s *server) servePreview(w http.ResponseWriter, r *http.Request, c deployCaller) {
	plan, ok := s.releasePlan(w, r, c)
	if !ok {
		return
	}
	type preview struct {
		Images    map[string]string `json:"images,omitempty"`
		After     []string          `json:"after,omitempty"`
		Name      string            `json:"name"`
		Online    bool              `json:"online"`
		Variables []string          `json:"variables"`
		Unchanged bool              `json:"variables_unchanged"`
	}
	var out []preview
	online := map[int64]bool{}
	for _, p := range plan {
		t := p.Target
		if _, ok := online[t.Environment]; !ok {
			env, err := s.envs.Get(r.Context(), t.Environment)
			if err != nil {
				s.deploymentError(w, "preview environment", err)
				return
			}
			online[t.Environment] = s.envs.Online(r.Context(), &env)
		}
		f, err := s.stackDir(t.Environment).Read(t.Stack)
		if err != nil {
			s.writeError(w, http.StatusConflict, "target stack unavailable")
			return
		}
		next, _ := deployments.SetVariables(f.Env, p.Values)
		keys := []string{}
		for k := range p.Values {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		images := map[string]string{}
		for k, v := range p.Values {
			if deployments.PinnedImages(map[string]string{k: v}) {
				images[k] = v
			}
		}
		out = append(out, preview{Name: t.Name, Online: online[t.Environment], Variables: keys, Unchanged: next == f.Env, Images: images, After: p.After})
	}
	s.writeJSON(w, http.StatusOK, out)
}
