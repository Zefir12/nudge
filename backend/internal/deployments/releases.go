package deployments

import (
	"context"

	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"
)

// Release is one request and the ordered results of its selected stacks.
type Release struct {
	Paused  bool      `json:"paused"`
	ID      int64     `json:"id"`
	Actor   string    `json:"actor"`
	Kind    string    `json:"kind"`
	Source  string    `json:"source"`
	Created time.Time `json:"created"`
	Status  Status    `json:"status"`
	Tasks   []Task    `json:"tasks"`
}

// Task exposes safe progress only. The snapshot is retained privately for retries.
type Task struct {
	Name    string  `json:"name"`
	Status  Status  `json:"status"`
	Message string  `json:"message"`
	Before  string  `json:"before"`
	After   string  `json:"after"`
	Plan    Planned `json:"-"`
}

// ErrReleaseConflict means the requested action no longer applies.
var ErrReleaseConflict = errors.New("release has no pending tasks or has already been retried")

type scheduler struct {
	// admission preserves commit order and excludes Close. Finishing tasks
	// need only mu, so database writes never block them on admission.
	admission sync.Mutex
	mu        sync.Mutex
	wg        sync.WaitGroup
	tails     map[stackRef]chan struct{}
	slots     chan struct{}
	active    int
}
type stackRef struct {
	env   int64
	stack string
}

// StartRelease commits all immutable work before handing it to the service.
// FIFO chains serialize a stack even when two deployments share it.
func (s *Service) StartRelease(ctx context.Context, d Deployment, actor Request, source string, plan []Planned, deploy DeployFunc) (int64, error) {
	if err := validatePlan(plan); err != nil {
		return 0, err
	}
	q := &s.scheduler
	q.admission.Lock()
	defer q.admission.Unlock()
	if s.ctx.Err() != nil {
		return 0, ErrClosed
	}
	q.mu.Lock()
	active := q.active
	q.mu.Unlock()
	if active >= 16 {
		return 0, ErrTooMany
	}
	if len(plan) == 0 || len(plan) > 100 || len(source) > 512 {
		return 0, &InputError{Msg: "invalid release size or source"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var delivery any
	if actor.Delivery != "" {
		if len(actor.Delivery) > 128 {
			return 0, &InputError{Msg: "invalid delivery ID"}
		}
		delivery = actor.Delivery
		// The store uses BEGIN IMMEDIATE and admission serializes submission.
		// Compare with the retained snapshots instead of persisting an extra
		// verifier for deployment variables. Keep checking values as well as keys.
		var previous int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM releases WHERE deployment_id=? AND kind=? AND actor=? AND delivery=?", d.ID, actor.ActorKind, actor.ActorName, delivery).Scan(&previous)
		if err == nil {
			if err := checkDelivery(ctx, tx, previous, plan); err != nil {
				return 0, err
			}
			return previous, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO releases(deployment_id,actor,kind,source,created,delivery) VALUES(?,?,?,?,?,?)", d.ID, actor.ActorName, actor.ActorKind, source, s.now(), delivery)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if actor.RetryOf != 0 {
		result, err := tx.ExecContext(ctx, "UPDATE releases SET retried=1 WHERE id=? AND deployment_id=? AND retried=0", actor.RetryOf, d.ID)
		if err != nil {
			return 0, err
		}
		if err := requireChange(result); err != nil {
			return 0, err
		}
	}
	for i, p := range plan {
		raw, err := json.Marshal(p)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO release_tasks(release_id,position,snapshot,status) VALUES(?,?,?,'queued')", id, i, string(raw)); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM releases WHERE id IN (SELECT id FROM releases WHERE deployment_id=? ORDER BY id DESC LIMIT -1 OFFSET 100) AND NOT EXISTS (SELECT 1 FROM release_tasks WHERE release_id=releases.id AND status IN ('queued','running'))`, d.ID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.tails == nil {
		q.tails = make(map[stackRef]chan struct{})
		q.slots = make(chan struct{}, 4)
	}
	q.active++
	type gate struct {
		done chan struct{}
		ok   bool
	}
	gates := map[string]*gate{}
	for _, p := range plan {
		gates[p.Target.Name] = &gate{done: make(chan struct{})}
	}
	var tasks sync.WaitGroup
	for i, p := range plan {
		key := stackRef{p.Target.Environment, p.Target.Stack}
		prev, done := q.tails[key], make(chan struct{})
		q.tails[key] = done
		tasks.Go(func() {
			defer func() {
				q.mu.Lock()
				if q.tails[key] == done {
					delete(q.tails, key)
				}
				close(done)
				q.mu.Unlock()
			}()
			if prev != nil {
				<-prev
			}
			g := gates[p.Target.Name]
			defer close(g.done)
			for _, dep := range p.After {
				other := gates[dep]
				<-other.done
				if !other.ok {
					if _, err := s.db.ExecContext(context.WithoutCancel(s.ctx), "UPDATE release_tasks SET status='failed',message='dependency failed' WHERE release_id=? AND position=?", id, i); err != nil {
						s.log.Error("block dependent task", "error", err)
					}
					return
				}
			}
			g.ok = s.runTask(d, id, i, p, actor, deploy, done)
		})
	}
	q.wg.Go(func() { tasks.Wait(); q.mu.Lock(); q.active--; q.mu.Unlock() })
	return id, nil
}

func (s *Service) runTask(d Deployment, id int64, i int, p Planned, actor Request, deploy DeployFunc, tail chan struct{}) (ok bool) {
	ctx := context.WithoutCancel(s.ctx)
	out := Outcome{Status: StatusFailed, Error: "release interrupted"}
	defer func() {
		message := out.Error
		if out.Skipped {
			message = "unchanged"
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE release_tasks SET status=?,message=?,before_image=?,after_image=?,state_hash=?,binding=? WHERE release_id=? AND position=?`, out.Status, message, out.ImageBefore, out.ImageAfter, out.State, p.Target.ID, id, i); err != nil {
			ok = false
			s.log.Error("save task outcome", "release", id, "error", err)
		}
	}()
	if s.ctx.Err() != nil {
		return
	}
	var deadline time.Time
	if p.Reconnect > 0 {
		deadline = s.clock.Now().Add(time.Duration(p.Reconnect) * time.Second)
	}
	for {
		ready, err := s.waitForResume(id, deadline)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				out.Error = "offline wait expired"
				return false
			}
			s.log.Warn("read release pause state", "release", id, "error", err)
			out.Error = "could not read release state"
			return false
		}
		if !ready {
			out.Error = "cancelled before start"
			return false
		}
		if !s.awaitHost(id, p, actor, tail, deadline) {
			out.Error = "offline wait expired, cancelled or superseded"
			return false
		}
		s.scheduler.slots <- struct{}{}
		if p.Reconnect > 0 {
			s.scheduler.mu.Lock()
			current := s.scheduler.tails[stackRef{p.Target.Environment, p.Target.Stack}] == tail
			s.scheduler.mu.Unlock()
			if !s.clock.Now().Before(deadline) {
				<-s.scheduler.slots
				out.Error = "offline wait expired"
				return false
			}
			if !current {
				<-s.scheduler.slots
				out.Error = "superseded while waiting"
				return false
			}
		}
		res, err := s.db.ExecContext(ctx, `UPDATE release_tasks SET status='running' WHERE release_id=? AND position=? AND EXISTS(SELECT 1 FROM releases WHERE id=? AND cancelled=0 AND paused=0)`, id, i, id)
		if err != nil {
			<-s.scheduler.slots
			return false
		}
		n, err := res.RowsAffected()
		if err != nil {
			<-s.scheduler.slots
			return false
		}
		if n == 1 {
			break
		}
		<-s.scheduler.slots
	}
	defer func() { <-s.scheduler.slots }()
	t := p.Target
	d.Environment, d.Stack, d.Health, d.Variables = t.Environment, t.Stack, t.Health, t.Variables
	run := Run{Skip: p.Skip, Binding: p.Target.ID, Candidate: p.Candidate, ID: id, Deployment: d.ID, ActorName: actor.ActorName, ActorKind: actor.ActorKind, Variables: p.Values}
	out = deploy(s.ctx, d, run, func(ev Progress) {
		if ev.Step != "" {
			if _, err := s.db.ExecContext(ctx, "UPDATE release_tasks SET message=? WHERE release_id=? AND position=?", ev.Step, id, i); err != nil {
				s.log.Warn("save task progress", "error", err)
			}
		}
	})
	return out.Status == StatusSucceeded
}

// Release loads only a release belonging to this deployment and grant.
func (s *Service) Release(ctx context.Context, d, id int64, grant []string) (Release, error) {
	var r Release
	var created int64
	err := s.db.QueryRowContext(ctx, "SELECT id,actor,kind,source,created,paused FROM releases WHERE deployment_id=? AND id=?", d, id).Scan(&r.ID, &r.Actor, &r.Kind, &r.Source, &created, &r.Paused)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.Created = time.UnixMilli(created).UTC()
	rows, err := s.db.QueryContext(ctx, "SELECT snapshot,status,message,before_image,after_image FROM release_tasks WHERE release_id=? ORDER BY position", id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.Status = StatusSucceeded
	for rows.Next() {
		var raw string
		var t Task
		if err := rows.Scan(&raw, &t.Status, &t.Message, &t.Before, &t.After); err != nil {
			return Release{}, err
		}
		if err := json.Unmarshal([]byte(raw), &t.Plan); err != nil {
			return Release{}, err
		}
		t.Name = t.Plan.Target.Name
		if grant != nil && !slices.Contains(grant, t.Plan.Target.ID) {
			return Release{}, ErrForbidden
		}
		if !t.Status.Finished() {
			r.Status = StatusRunning
		} else if t.Status != StatusSucceeded && r.Status != StatusRunning {
			r.Status = StatusFailed
		}
		r.Tasks = append(r.Tasks, t)
	}
	if len(r.Tasks) == 0 {
		return Release{}, ErrNotFound
	}
	return r, rows.Err()
}

// ReleaseIDs returns recent release IDs in descending order.
func (s *Service) ReleaseIDs(ctx context.Context, d int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM releases WHERE deployment_id=? ORDER BY id DESC LIMIT 100", d)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CancelPending prevents queued tasks from claiming execution.
func (s *Service) CancelPending(ctx context.Context, d, id int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE releases SET cancelled=1 WHERE deployment_id=? AND id=? AND cancelled=0
 AND EXISTS(SELECT 1 FROM release_tasks WHERE release_id=releases.id AND status='queued')`, d, id)
	if err != nil {
		return err
	}
	return requireChange(result)
}

func requireChange(result sql.Result) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrReleaseConflict
	}
	return nil
}

func checkDelivery(ctx context.Context, tx *sql.Tx, id int64, plan []Planned) error {
	rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM release_tasks WHERE release_id=? ORDER BY position", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	mismatch := &InputError{Msg: "delivery ID reused with different work"}
	i := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var stored Planned
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return err
		}
		if i >= len(plan) {
			return mismatch
		}
		previous, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		incoming, err := json.Marshal(plan[i])
		if err != nil {
			return err
		}
		if string(previous) != string(incoming) {
			return mismatch
		}
		i++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if i != len(plan) {
		return mismatch
	}
	return nil
}

// MatchesState checks the last completed task for this binding.
func (s *Service) MatchesState(ctx context.Context, d int64, binding, state string) bool {
	var hash string
	return state != "" && s.db.QueryRowContext(ctx, `SELECT state_hash FROM release_tasks JOIN releases ON release_id=releases.id WHERE deployment_id=? AND binding=? ORDER BY release_id DESC LIMIT 1`, d, binding).Scan(&hash) == nil && hash == state
}
