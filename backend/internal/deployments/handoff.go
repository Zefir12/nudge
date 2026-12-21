package deployments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Handoff identifies immutable releases. ID is the fencing token for every
// operation. Phase is persisted before calling the adapter.
type Handoff struct {
	ID, Deployment int64
	Source, Target string
	Phase          string
}

// HandoffStep must be replayable by ID and phase. See docs/handoff.md.
// Activation and rollback errors are ambiguous and leave the operation pending.
type HandoffStep func(context.Context, Handoff) error

// ErrHandoffBusy indicates a running or unfinished handoff on this deployment.
var ErrHandoffBusy = errors.New("deployment already has a handoff")

// StartHandoff journals a transfer between two provisioned releases.
func (s *Service) StartHandoff(ctx context.Context, deployment int64, source, target string, step HandoffStep) (Handoff, error) {
	if source == "" || target == "" || source == target || step == nil {
		return Handoff{}, errors.New("invalid handoff")
	}
	if _, busy := s.handoffs.LoadOrStore(deployment, true); busy {
		return Handoff{}, ErrHandoffBusy
	}
	defer s.handoffs.Delete(deployment)

	h := Handoff{Deployment: deployment, Source: source, Target: target, Phase: "prepare"}
	res, err := s.db.ExecContext(ctx, `INSERT INTO deployment_handoffs (deployment_id, source, target, phase)
		VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, deployment, source, target, h.Phase)
	if err != nil {
		return Handoff{}, fmt.Errorf("start handoff: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Handoff{}, fmt.Errorf("check handoff: %w", err)
	}
	if n == 0 {
		return Handoff{}, ErrHandoffBusy
	}
	h.ID, err = res.LastInsertId()
	if err != nil {
		return Handoff{}, fmt.Errorf("identify handoff: %w", err)
	}
	return s.advanceHandoff(ctx, h, step)
}

// PendingHandoffs lists transfers to reconcile before admitting new deploys.
func (s *Service) PendingHandoffs(ctx context.Context) ([]Handoff, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, deployment_id, source, target, phase
		FROM deployment_handoffs WHERE phase NOT IN ('active', 'aborted') ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("pending handoffs: %w", err)
	}
	defer rows.Close()
	var pending []Handoff
	for rows.Next() {
		var h Handoff
		if err := rows.Scan(&h.ID, &h.Deployment, &h.Source, &h.Target, &h.Phase); err != nil {
			return nil, fmt.Errorf("read handoff: %w", err)
		}
		pending = append(pending, h)
	}
	return pending, rows.Err()
}

// ResumeHandoff reloads the phase under the lock, ignoring stale caller state.
func (s *Service) ResumeHandoff(ctx context.Context, deployment, id int64, step HandoffStep) (Handoff, error) {
	if step == nil {
		return Handoff{}, errors.New("missing handoff adapter")
	}
	if _, busy := s.handoffs.LoadOrStore(deployment, true); busy {
		return Handoff{}, ErrHandoffBusy
	}
	defer s.handoffs.Delete(deployment)

	h := Handoff{Deployment: deployment, ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT source, target, phase FROM deployment_handoffs
		WHERE deployment_id = ? AND id = ?`, deployment, id).Scan(&h.Source, &h.Target, &h.Phase)
	if err != nil {
		return Handoff{}, fmt.Errorf("resume handoff: %w", err)
	}
	return s.advanceHandoff(ctx, h, step)
}

func (s *Service) advanceHandoff(ctx context.Context, h Handoff, step HandoffStep) (Handoff, error) {
	next := map[string]string{
		"prepare": "freeze", "freeze": "transfer", "transfer": "verify",
		"verify": "switch", "switch": "activate", "activate": "active",
		"restore": "abort", "abort": "aborted",
	}
	var failure error
	for h.Phase != "active" && h.Phase != "aborted" {
		to, ok := next[h.Phase]
		if !ok {
			return h, errors.New("unknown handoff phase")
		}
		if err := ctx.Err(); err != nil {
			return h, err
		}
		if err := step(ctx, h); err != nil {
			cause := fmt.Errorf("handoff %s: %w", h.Phase, err)
			switch h.Phase {
			case "activate", "restore", "abort":
				return h, errors.Join(failure, cause)
			case "switch":
				to = "restore"
			default:
				to = "abort"
			}
			failure = cause
		}
		res, err := s.db.ExecContext(ctx, `UPDATE deployment_handoffs SET phase = ? WHERE id = ? AND phase = ?`, to, h.ID, h.Phase)
		if err != nil {
			return h, fmt.Errorf("journal handoff: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return h, errors.New("handoff phase was not recorded")
		}
		h.Phase = to
	}
	return h, failure
}

// ReconcileHandoff starts a fresh, unique candidate or resumes its existing
// journal, including a terminal row committed before the rollout owner crashed.
func (s *Service) ReconcileHandoff(ctx context.Context, deployment int64, source, target string, step HandoffStep) (Handoff, error) {
	var id int64
	var old string
	err := s.db.QueryRowContext(ctx, `SELECT id,source FROM deployment_handoffs
		WHERE deployment_id=? AND target=? ORDER BY id DESC LIMIT 1`, deployment, target).Scan(&id, &old)
	if errors.Is(err, sql.ErrNoRows) {
		return s.StartHandoff(ctx, deployment, source, target, step)
	}
	if err != nil {
		return Handoff{}, fmt.Errorf("lookup handoff: %w", err)
	}
	if old != source {
		return Handoff{}, ErrHandoffBusy
	}
	return s.ResumeHandoff(ctx, deployment, id, step)
}
