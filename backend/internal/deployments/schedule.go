package deployments

import (
	"context"
	"slices"
	"time"
)

// Schedule adds gates only between targets present in the request.
type Schedule struct {
	After     map[string][]string `json:"after"`
	BatchSize int                 `json:"batch_size"`
	Canary    bool                `json:"canary"`
	Rollout   string              `json:"rollout_candidate"`
}

func (cfg Schedule) order(plan []Planned) error {
	if cfg.BatchSize < 0 || cfg.BatchSize > 100 || len(cfg.After) > len(plan) {
		return &InputError{Msg: "invalid release schedule"}
	}
	index := map[string]int{}
	for i, p := range plan {
		index[p.Target.Name] = i
	}
	for name, needs := range cfg.After {
		i, ok := index[name]
		if !ok || len(needs) > len(plan) {
			return &InputError{Msg: "dependencies must name selected targets"}
		}
		for _, dep := range needs {
			if _, ok := index[dep]; !ok {
				return &InputError{Msg: "dependency is not selected"}
			}
			plan[i].After = append(plan[i].After, dep)
		}
	}
	if cfg.Rollout != "" {
		i, ok := index["default"]
		if !ok || len(plan[i].Values) > 0 || len(cfg.Rollout) > 128 {
			return &InputError{Msg: "rollout requires default without variable overrides"}
		}
		plan[i].Candidate = cfg.Rollout
	}
	size := cfg.BatchSize
	if size == 0 {
		size = len(plan)
	}
	start, previous := 0, 0
	for start < len(plan) {
		end := min(start+size, len(plan))
		if cfg.Canary && start == 0 {
			end = 1
		}
		for i := start; i < end; i++ {
			for j := previous; j < start; j++ {
				name := plan[j].Target.Name
				if !slices.Contains(plan[i].After, name) {
					plan[i].After = append(plan[i].After, name)
				}
			}
		}
		previous, start = start, end
	}
	return validatePlan(plan)
}

// validatePlan also guards direct calls to StartRelease. Duplicate bindings
// would introduce an implicit FIFO edge outside the dependency graph.
func validatePlan(plan []Planned) error {
	index := map[string]int{}
	stacks := map[stackRef]bool{}
	for i, p := range plan {
		key := stackRef{p.Target.Environment, p.Target.Stack}
		if _, exists := index[p.Target.Name]; exists || stacks[key] {
			return &InputError{Msg: "duplicate release target or stack"}
		}
		index[p.Target.Name] = i
		stacks[key] = true
	}
	states := make([]int, len(plan))
	var visit func(int) bool
	visit = func(i int) bool {
		if states[i] != 0 {
			return states[i] == 2
		}
		states[i] = 1
		for _, dep := range plan[i].After {
			j, ok := index[dep]
			if !ok || !visit(j) {
				return false
			}
		}
		states[i] = 2
		return true
	}
	for i := range plan {
		if !visit(i) {
			return &InputError{Msg: "cyclic target dependencies"}
		}
	}
	return nil
}

// PauseRelease stops new tasks from starting. Active work continues.
func (s *Service) PauseRelease(ctx context.Context, d, id int64, paused bool) error {
	_, err := s.db.ExecContext(ctx, "UPDATE releases SET paused=? WHERE deployment_id=? AND id=?", paused, d, id)
	return err
}

func (s *Service) waitForResume(id int64, deadline time.Time) (bool, error) {
	for {
		if !deadline.IsZero() && !s.clock.Now().Before(deadline) {
			return false, context.DeadlineExceeded
		}
		var paused, cancelled bool
		if err := s.db.QueryRowContext(s.ctx, "SELECT paused,cancelled FROM releases WHERE id=?", id).Scan(&paused, &cancelled); err != nil || cancelled {
			return false, err
		}
		if !paused {
			return true, nil
		}
		select {
		case <-s.ctx.Done():
			return false, s.ctx.Err()
		case <-s.clock.After(time.Second):
		}
	}
}
