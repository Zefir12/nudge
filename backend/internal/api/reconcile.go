package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/gitstacks"
)

// releaseState fingerprints local configuration and the running container IDs.
// A change, missing file, unavailable host or Git source always forces execution.
func (s *server) releaseState(ctx context.Context, d deployments.Deployment, run deployments.Run) string {
	if !deployments.PinnedImages(run.Variables) {
		return ""
	}
	if s.gitStacks != nil {
		if _, err := s.gitStacks.Get(ctx, d.Environment, d.Stack); !errors.Is(err, gitstacks.ErrNotFound) {
			return ""
		}
	}
	files, err := s.stackDir(d.Environment).Read(d.Stack)
	if err != nil {
		return ""
	}
	next, _ := deployments.SetVariables(files.Env, run.Variables)
	if next != files.Env {
		return ""
	}
	env, err := s.envs.Get(ctx, d.Environment)
	if err != nil {
		return ""
	}
	c, err := s.envs.Client(env)
	if err != nil {
		return ""
	}
	states, err := s.serviceStates(ctx, c, d.Stack)
	if err != nil || len(states) == 0 || states.problem() != "" {
		return ""
	}
	ids := []string{}
	for id, state := range states {
		ids = append(ids, fmt.Sprintf("%s/%s/%d", id, state.state, state.restarts))
	}
	slices.Sort(ids)
	data, err := json.Marshal([]any{files, d.Health, ids, run.Variables})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// unchangedRelease compares the snapshot while holding the ordinary stack lock.
func (s *server) unchangedRelease(ctx context.Context, d deployments.Deployment, run deployments.Run) string {
	key := stackKey(d.Environment, d.Stack)
	if !s.lockStack(key) {
		return ""
	}
	defer s.unlockStack(key)
	state := s.releaseState(ctx, d, run)
	if s.deployments.MatchesState(ctx, d.ID, run.Binding, state) {
		return state
	}
	return ""
}
