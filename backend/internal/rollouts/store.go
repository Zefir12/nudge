// Package rollouts persists one local blue/green plan per deployment.
package rollouts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/lifecycle"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

// Input is accepted only from deployment administrators.
type Input struct {
	Mode         string `json:"mode"`
	Compose      string `json:"compose"`
	Network      string `json:"network"`
	Service      string `json:"service"`
	Domain       string `json:"domain"`
	HostID       int64  `json:"host_id"`
	SourceID     string `json:"source_id"`
	SourceOrigin string `json:"source_origin"`
	SourceToken  string `json:"source_token"`
	TargetOrigin string `json:"target_origin"`
	TargetToken  string `json:"target_token"`
	Wait         int    `json:"wait_seconds"`
	Grace        int    `json:"grace_seconds"`
	Maximum      int    `json:"max_seconds"`
}

// Status is the only part safe to return to a browser.
type Status struct {
	Phase     string                `json:"phase"`
	Mode      string                `json:"mode,omitempty"`
	Source    string                `json:"source,omitempty"`
	Candidate string                `json:"candidate,omitempty"`
	Active    string                `json:"active,omitempty"`
	Message   string                `json:"message,omitempty"`
	Activity  *lifecycle.Activity   `json:"activity,omitempty"`
	Window    lifecycle.DrainWindow `json:"window"`
	Updated   time.Time             `json:"updated_at"`
}

// Job contains private credentials and must only be stored sealed.
type Job struct {
	Status         Status
	Input          Input
	Route          npm.HandoffRoute
	Old            stacks.ReleaseContainer
	New            stacks.ReleaseContainer
	Handoff        deployments.Handoff
	CurrentProject string
}

func (j *Job) pending() bool {
	switch j.Status.Phase {
	case "complete", "failed", "aborted", "idle":
		return false
	}
	return true
}

// Store serializes per deployment in a single Nudge process.
type Store struct {
	db     *sql.DB
	box    *secretbox.Box
	busy   sync.Map
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New uses the management server's database and encryption key.
func New(db *sql.DB, box *secretbox.Box) *Store { return &Store{db: db, box: box} }

func purpose(id int64) string { return fmt.Sprintf("rollout:%d", id) }

// Load returns the last job including a completed release identity.
func (s *Store) Load(ctx context.Context, id int64) (Job, error) {
	var sealed []byte
	err := s.db.QueryRowContext(ctx, "SELECT plan FROM deployment_rollouts WHERE deployment_id=?", id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{Status: Status{Phase: "idle"}}, nil
	}
	if err != nil {
		return Job{}, err
	}
	data, err := s.box.Open(sealed, purpose(id))
	var j Job
	if err != nil || json.Unmarshal(data, &j) != nil || j.Route.Deployment != id {
		return Job{}, errors.New("cannot open rollout plan")
	}
	return j, nil
}

func (s *Store) save(ctx context.Context, j Job) error {
	if !j.pending() {
		j.Input = Input{}
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	r := j.Route
	_, err = s.db.ExecContext(ctx, `INSERT INTO deployment_rollouts(deployment_id,environment_id,stack,project,candidate,pending,plan)
		VALUES(?,?,?,?,?,?,?) ON CONFLICT(deployment_id) DO UPDATE SET
		project=excluded.project,candidate=excluded.candidate,pending=excluded.pending,plan=excluded.plan`,
		r.Deployment, r.Environment, r.Stack, j.CurrentProject, r.Candidate, j.pending(), s.box.Seal(data, purpose(r.Deployment)))
	return err
}

// Protected keeps normal stack actions from replacing a managed release.
func (s *Store) Protected(ctx context.Context, env int64, name string) bool {
	var locked bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deployment_rollouts WHERE environment_id=? AND
		((pending OR project <> stack) AND (stack=? OR project=? OR ?='*') OR (pending AND candidate=?)))`, env, name, name, name, name).Scan(&locked)
	return err != nil || locked
}

// Run schedules at most one worker per deployment. A slow pull cannot stall
// monitoring another deployment. Shutdown waits for all cancellation paths.
func (s *Store) Run(parent context.Context, advance func(context.Context, int64)) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.wg.Go(func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			s.schedule(ctx, advance)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

// Close stops the scheduler before the shared database closes.
func (s *Store) Close() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func (s *Store) schedule(ctx context.Context, advance func(context.Context, int64)) {
	rows, err := s.db.QueryContext(ctx, "SELECT deployment_id FROM deployment_rollouts WHERE pending=1")
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) != nil {
			return
		}
		if _, busy := s.busy.LoadOrStore(id, true); busy {
			continue
		}
		s.wg.Go(func() {
			defer s.busy.Delete(id)
			run, cancel := context.WithTimeout(ctx, 40*time.Minute)
			defer cancel()
			advance(run, id)
		})
	}
}
