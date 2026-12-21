package deployments

import (
	"regexp"
	"strings"
	"time"
)

// Promotion copies only explicitly selected pinned image variables.
type Promotion struct {
	Deployment          string         `json:"deployment"`
	Release             int64          `json:"release"`
	Images              []ImageMapping `json:"images"`
	AcknowledgeRollback bool           `json:"acknowledge_rollback"`
}

// ImageMapping maps one source variable to a destination stack variable.
type ImageMapping struct {
	From     string `json:"from"`
	Variable string `json:"variable"`
	To       string `json:"to"`
	Set      string `json:"set"`
}

var digestReference = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*@sha256:[0-9a-f]{64}$`)

func imageKey(k string) bool { return k == "IMAGE" || strings.HasSuffix(k, "_IMAGE") }

// PinnedImages reports whether all submitted substitutions are immutable images.
func PinnedImages(values map[string]string) bool {
	for k, v := range values {
		if !imageKey(k) || !digestReference.MatchString(v) {
			return false
		}
	}
	return len(values) > 0
}

// Promote derives a fresh destination request without copying source configuration.
func (r *ReleaseRequest) Promote(source Release) error {
	p := r.Promotion
	if p == nil || source.ID != p.Release || len(p.Images) == 0 || len(p.Images) > 2000 || len(r.Variables) != 0 {
		return &InputError{Msg: "provide explicit image mappings without variable overrides"}
	}
	r.Variables = map[string]map[string]string{}
	for _, m := range p.Images {
		var image string
		for _, task := range source.Tasks {
			if task.Name == m.From && task.Status == StatusSucceeded {
				image = task.Plan.Values[m.Variable]
			}
		}
		if !imageKey(m.Variable) || !imageKey(m.Set) || !digestReference.MatchString(image) || r.Variables[m.To][m.Set] != "" {
			return &InputError{Msg: "promotion requires unique pinned images from successful targets"}
		}
		if r.Variables[m.To] == nil {
			r.Variables[m.To] = map[string]string{}
		}
		r.Variables[m.To][m.Set] = image
	}
	return nil
}

// awaitHost yields the worker slot while a disconnected agent is unavailable.
// The queue tail changes as soon as another release selects this physical stack.
func (s *Service) awaitHost(id int64, p Planned, actor Request, tail chan struct{}) bool {
	if p.Reconnect == 0 {
		return true
	}
	deadline := s.clock.Now().Add(time.Duration(p.Reconnect) * time.Second)
	for {
		if s.ctx.Err() != nil || actor.Online == nil || !s.clock.Now().Before(deadline) {
			return false
		}
		s.scheduler.slots <- struct{}{}
		ready := actor.Online(s.ctx, p.Target)
		<-s.scheduler.slots
		q := &s.scheduler
		q.mu.Lock()
		current := q.tails[stackRef{p.Target.Environment, p.Target.Stack}] == tail
		q.mu.Unlock()
		if !current || !s.clock.Now().Before(deadline) {
			return false
		}
		if ready {
			return true
		}
		var cancelled bool
		if err := s.db.QueryRowContext(s.ctx, "SELECT cancelled FROM releases WHERE id=?", id).Scan(&cancelled); err != nil || cancelled {
			return false
		}
		select {
		case <-s.ctx.Done():
			return false
		case <-s.clock.After(min(10*time.Second, deadline.Sub(s.clock.Now()))):
		}
	}
}
