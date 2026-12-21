package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/moby/moby/api/types/container"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/environments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/rollouts"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

func (s *server) rolloutPlatform(ctx context.Context, id int64) (rollouts.Platform, error) {
	env, err := s.envs.Get(ctx, id)
	if err != nil || env.Kind != environments.KindLocal || s.npm == nil {
		return rollouts.Platform{}, rollouts.ErrSource
	}
	runner, ok := s.stackRunner(env).(*stacks.Local)
	if !ok {
		return rollouts.Platform{}, rollouts.ErrSource
	}
	c, err := s.envs.Client(env)
	if err != nil {
		return rollouts.Platform{}, rollouts.ErrSource
	}
	find := func(ctx context.Context, project, service string) (stacks.ReleaseContainer, error) {
		var found stacks.ReleaseContainer
		items, err := projectContainers(ctx, c, project)
		if err != nil {
			return found, err
		}
		for _, it := range items {
			if it.Labels[stacks.ProjectLabel] != project || it.Labels[stacks.ServiceLabel] != service {
				continue
			}
			if found.ID != "" || it.State != container.StateRunning || len(it.ID) != 64 {
				return found, rollouts.ErrSource
			}
			found = stacks.ReleaseContainer{ID: it.ID, Project: project, Service: service}
		}
		if found.ID == "" {
			return found, rollouts.ErrSource
		}
		return found, nil
	}
	return rollouts.Platform{NPM: s.npm, Deployments: s.deployments, Runner: runner, Docker: c, Container: find, Now: s.now, Probe: rollouts.Probe}, nil
}

func (s *server) advanceRollout(ctx context.Context, id int64) {
	j, err := s.rollouts.Load(ctx, id)
	if err == nil {
		var p rollouts.Platform
		p, err = s.rolloutPlatform(ctx, j.Route.Environment)
		if err == nil {
			err = s.rollouts.Advance(ctx, p, j)
		}
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("rollout reconciliation failed", "deployment", id)
	}
}

func (s *server) rollout(w http.ResponseWriter, r *http.Request) {
	if s.rollouts == nil {
		s.writeError(w, http.StatusServiceUnavailable, "rollouts unavailable")
		return
	}
	d, ok := s.authorizeDeployment(w, r, deployments.ActionDeploy)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	var status rollouts.Status
	var err error
	code := http.StatusOK
	switch r.Method {
	case http.MethodGet:
		var j rollouts.Job
		j, err = s.rollouts.Load(ctx, d.ID)
		status = j.Status
	case http.MethodPatch:
		var in struct {
			Candidate string `json:"candidate"`
			Seconds   *int   `json:"seconds"`
		}
		if !s.decodeJSON(w, r, &in) {
			return
		}
		if in.Seconds == nil {
			err = rollouts.ErrInput
			break
		}
		status, err = s.rollouts.Control(ctx, d.ID, in.Candidate, *in.Seconds, s.now())
	case http.MethodPost:
		var in rollouts.Input
		if !s.decodeJSON(w, r, &in) {
			return
		}
		key := stackKey(d.Environment, d.Stack)
		if !s.claimStack(key) {
			err = rollouts.ErrBusy
			break
		}
		defer s.unlockStack(key)
		var p rollouts.Platform
		p, err = s.rolloutPlatform(ctx, d.Environment)
		if err != nil {
			break
		}
		env, e := s.envs.Get(ctx, d.Environment)
		if e != nil || s.selfStack(ctx, env, d.Stack) {
			err = rollouts.ErrSource
			break
		}
		status, err = s.rollouts.Start(ctx, p, d, in)
		code = http.StatusAccepted
	}
	switch {
	case err == nil:
		s.writeJSON(w, code, status)
	case errors.Is(err, rollouts.ErrInput):
		s.writeError(w, http.StatusBadRequest, rollouts.ErrInput.Error())
	case errors.Is(err, rollouts.ErrBusy):
		s.writeError(w, http.StatusConflict, rollouts.ErrBusy.Error())
	case errors.Is(err, rollouts.ErrSource):
		s.writeError(w, http.StatusConflict, rollouts.ErrSource.Error())
	default:
		s.internalError(w, "rollout", err)
	}
}
