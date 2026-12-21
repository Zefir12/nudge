package lifecycle

import (
	"context"
	"errors"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

// Activity uses explicit counters. A missing counter cannot establish idleness.
type Activity struct {
	Sessions   *uint64 `json:"sessions"`
	Requests   *uint64 `json:"requests"`
	WebSockets *uint64 `json:"websockets"`
	Jobs       *uint64 `json:"jobs"`
}

func (a *Activity) complete() bool {
	return a != nil && a.Sessions != nil && a.Requests != nil && a.WebSockets != nil && a.Jobs != nil
}

// DrainStep reuses the journal's routing and rollback boundaries. Existing work
// continues on the source, so no freeze or snapshot import may be requested.
func (c *Controller) DrainStep(ctx context.Context, h deployments.Handoff) error {
	if !c.matches(h) {
		return errReply
	}
	switch h.Phase {
	case "prepare", "abort":
		return c.Step(ctx, h)
	case "freeze":
		return c.require(ctx, h, c.source, "drain", "draining")
	case "transfer":
		return c.require(ctx, h, c.source, "status", "draining")
	case "verify":
		return c.require(ctx, h, c.target, "status", "passive")
	case "activate":
		if err := c.require(ctx, h, c.source, "status", "draining"); err != nil {
			return err
		}
		state, err := c.call(ctx, h, c.target, "status", "")
		if err != nil {
			return err
		}
		switch state.State {
		case "active":
			return nil
		case "passive":
			return c.require(ctx, h, c.target, "admit", "active")
		}
	}
	return errReply
}

func (c *Controller) require(ctx context.Context, h deployments.Handoff, r Release, action, state string) error {
	got, err := c.call(ctx, h, r, action, "")
	if err != nil {
		return err
	}
	if got.State != state {
		return errReply
	}
	return nil
}

// Active rechecks the promoted release before destructive cleanup.
func (c *Controller) Active(ctx context.Context, h deployments.Handoff) error {
	if !c.matches(h) || h.Phase != "active" {
		return errReply
	}
	return c.require(ctx, h, c.target, "status", "active")
}

// Remaining works after either a live transfer or an admission-only cutover.
func (c *Controller) Remaining(ctx context.Context, h deployments.Handoff) (*Activity, error) {
	if !c.matches(h) || h.Phase != "active" {
		return nil, errReply
	}
	reply, err := c.call(ctx, h, c.source, "status", "")
	if err != nil {
		return nil, err
	}
	if (reply.State != "draining" && reply.State != "frozen") || !reply.Activity.complete() {
		return nil, errors.New("unknown release activity")
	}
	return reply.Activity, nil
}

// DrainWindow is persisted by the rollout owner between polls. Deadline zero
// disables forced expiry. ZeroSince must be cleared across monitoring gaps.
type DrainWindow struct {
	Deadline  time.Time `json:"deadline"`
	ZeroSince time.Time `json:"zero_since"`
}

// Ready requires uninterrupted idle samples for grace, or an explicit deadline.
// The caller must independently verify the new route and target before removal.
func (w *DrainWindow) Ready(now time.Time, grace time.Duration, a *Activity) bool {
	if !w.Deadline.IsZero() && !now.Before(w.Deadline) {
		return true
	}
	if !a.complete() || *a.Sessions != 0 || *a.Requests != 0 || *a.WebSockets != 0 || *a.Jobs != 0 {
		w.ZeroSince = time.Time{}
		return false
	}
	if w.ZeroSince.IsZero() || now.Before(w.ZeroSince) {
		w.ZeroSince = now
	}
	return grace >= 0 && now.Sub(w.ZeroSince) >= grace
}
