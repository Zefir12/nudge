package rollouts

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker"
	"git.zefirlabs.net/zefir/nudge/backend/internal/lifecycle"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

// Errors returned by the administrative API never contain application output.
var (
	ErrBusy   = errors.New("rollout in progress or release identity changed")
	ErrInput  = errors.New("check rollout settings, release origins and drain limits")
	ErrSource = errors.New("could not verify the linked host, source release and running container")
)

// Platform binds the local environment to the persisted plan.
type Platform struct {
	NPM         *npm.Service
	Deployments *deployments.Service
	Runner      *stacks.Local
	Docker      docker.Client
	Container   func(context.Context, string, string) (stacks.ReleaseContainer, error)
	Now         func() time.Time
	Probe       func(context.Context, string, string) error
}

// Probe requires an uncached release marker through the actual public TLS host.
func Probe(ctx context.Context, domain, release string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/.well-known/nudge-release", nil)
	if err != nil {
		return ErrSource
	}
	req.Header.Set("Cache-Control", "no-cache, no-store")
	c := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return ErrSource
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Nudge-Release") != release {
		return ErrSource
	}
	return nil
}

func (j Job) controller() (*lifecycle.Controller, error) {
	in := j.Input
	from := lifecycle.Release{ID: j.Route.Source, Origin: in.SourceOrigin, Token: in.SourceToken}
	to := lifecycle.Release{ID: j.Route.Candidate, Origin: strings.ReplaceAll(in.TargetOrigin, "{release}", j.Route.Candidate), Token: in.TargetToken}
	return lifecycle.NewController(j.Route.Deployment, from, to, 2*time.Minute)
}

type application interface {
	Step(context.Context, deployments.Handoff) error
	DrainStep(context.Context, deployments.Handoff) error
	Active(context.Context, deployments.Handoff) error
	Remaining(context.Context, deployments.Handoff) (*lifecycle.Activity, error)
}

func (j Job) steps(p Platform, c application) (deployments.HandoffStep, error) {
	step := c.Step
	if j.Input.Mode == "drain" {
		step = c.DrainStep
	}
	return p.NPM.WithRoute(j.Route, step, func(ctx context.Context, release string) error {
		return p.Probe(ctx, j.Input.Domain, release)
	})
}

// Start pins the old container, host policy and endpoints before creating work.
func (s *Store) Start(ctx context.Context, p Platform, d deployments.Deployment, in Input) (Status, error) {
	if _, busy := s.busy.LoadOrStore(d.ID, true); busy {
		return Status{}, ErrBusy
	}
	defer s.busy.Delete(d.ID)
	if (in.Mode != "drain" && in.Mode != "handoff") || strings.TrimSpace(in.Compose) == "" || !stacks.ValidName(in.Network) ||
		in.Service == "" || in.HostID <= 0 || in.Domain == "" || in.Wait < 1 || in.Wait > 1800 || in.Grace < 0 || in.Grace > 86400 || in.Maximum < 0 || in.Maximum > 604800 {
		return Status{}, ErrInput
	}
	prev, err := s.Load(ctx, d.ID)
	if err != nil {
		return Status{}, err
	}
	if prev.pending() || (prev.CurrentProject != "" && (prev.Route.Stack != d.Stack || prev.Route.Environment != d.Environment)) {
		return Status{}, ErrBusy
	}
	project, svc := d.Stack, in.Service
	if prev.CurrentProject != "" && prev.CurrentProject != d.Stack {
		project, svc = prev.CurrentProject, prev.CurrentProject
		if in.SourceID != project || prev.Route.Original.ID != in.HostID || prev.Route.Service != in.Service {
			return Status{}, ErrBusy
		}
	}
	id := stacks.CandidateName()
	j := Job{Input: in, CurrentProject: project, Status: Status{Phase: "queued", Mode: in.Mode, Source: in.SourceID, Active: in.SourceID, Candidate: id, Updated: p.Now().UTC()},
		Route: npm.HandoffRoute{Environment: d.Environment, Deployment: d.ID, Stack: d.Stack, Service: in.Service, Source: in.SourceID, Candidate: id}}
	c, err := j.controller()
	if err != nil {
		return Status{}, ErrInput
	}
	j.Old, err = p.Container(ctx, project, svc)
	if err != nil {
		return Status{}, ErrSource
	}
	j.Route.Connection, err = p.NPM.Get(ctx, d.Environment)
	if err != nil {
		return Status{}, ErrSource
	}
	client, err := p.NPM.Client(ctx, d.Environment, j.Route.Connection)
	if err != nil {
		return Status{}, ErrSource
	}
	j.Route.Original, err = client.Host(ctx, in.HostID)
	if err != nil || j.Route.Original.ID != in.HostID {
		return Status{}, ErrSource
	}
	if _, err = j.steps(p, c); err != nil {
		return Status{}, ErrSource
	}
	if p.NPM.ConfirmSource(ctx, j.Route, in.Domain) != nil || p.Probe(ctx, in.Domain, in.SourceID) != nil {
		return Status{}, ErrSource
	}
	if err := s.save(ctx, j); err != nil {
		return Status{}, err
	}
	return j.Status, nil
}

// Control adjusts only the current candidate's drain. No control bypasses the
// live route, activity ownership and container identity checks.
func (s *Store) Control(ctx context.Context, id int64, candidate string, seconds int, now time.Time) (Status, error) {
	if seconds < 0 || seconds > 604800 {
		return Status{}, ErrInput
	}
	if _, busy := s.busy.LoadOrStore(id, true); busy {
		return Status{}, ErrBusy
	}
	defer s.busy.Delete(id)
	j, err := s.Load(ctx, id)
	if err != nil {
		return Status{}, err
	}
	if j.Status.Phase != "draining" || j.Status.Candidate != candidate {
		return Status{}, ErrBusy
	}
	j.Status.Window.Deadline = now.UTC().Add(time.Duration(seconds) * time.Second)
	j.Status.Updated = now.UTC()
	return j.Status, s.save(ctx, j)
}

// Advance runs under the scheduler's per-deployment claim.
func (s *Store) Advance(ctx context.Context, p Platform, j Job) error {
	c, err := j.controller()
	if err != nil {
		return err
	}
	return s.advance(ctx, p, j, c)
}

func (s *Store) advance(ctx context.Context, p Platform, j Job, c application) error {
	var err error
	st := &j.Status
	now := p.Now().UTC()
	last := st.Updated
	st.Updated = now
	st.Message = ""
	switch st.Phase {
	case "queued":
		st.Phase = "provisioning"
		if err := s.save(ctx, j); err != nil {
			return err
		}
		_, err := p.Runner.StartCandidate(ctx, j.Route.Candidate, stacks.Files{Compose: j.Input.Compose},
			stacks.UpOptions{Wait: time.Duration(j.Input.Wait) * time.Second, Pull: true}, j.Input.Network, nil)
		if err != nil {
			st.Phase = "failed"
			st.Message = "Candidate startup failed. Inspect the candidate before cleanup."
			break
		}
		j.New, err = p.Container(ctx, j.Route.Candidate, j.Route.Candidate)
		if err != nil {
			st.Phase = "failed"
			st.Message = "Could not identify a single running candidate."
			break
		}
		if p.NPM.ConfirmSource(ctx, j.Route, j.Input.Domain) != nil || p.Probe(ctx, j.Input.Domain, j.Route.Source) != nil {
			st.Phase = "failed"
			st.Message = "Source route changed during startup. Inspect the passive candidate."
			break
		}
		st.Phase = "handoff"
	case "provisioning":
		st.Phase = "failed"
		st.Message = "Startup interrupted. Inspect the candidate before cleanup."
	case "handoff":
		step, err := j.steps(p, c)
		if err != nil {
			return err
		}
		h, runErr := p.Deployments.ReconcileHandoff(ctx, j.Route.Deployment, j.Route.Source, j.Route.Candidate, step)
		j.Handoff = h
		switch h.Phase {
		case "active":
			st.Active = j.Route.Candidate
			st.Phase = "draining"
			now = p.Now().UTC()
			st.Updated = now
			if j.Input.Maximum > 0 {
				st.Window.Deadline = now.Add(time.Duration(j.Input.Maximum) * time.Second)
			}
		case "aborted":
			st.Phase = "aborted"
			st.Message = "Restored the original release. Inspect the passive candidate before cleanup."
		default:
			if runErr != nil {
				st.Message = "Awaiting acknowledgement. Retrying " + h.Phase + "."
			}
		}
	case "draining":
		if now.Sub(last) > 15*time.Second {
			st.Window.ZeroSince = time.Time{}
		}
		st.Activity, err = c.Remaining(ctx, j.Handoff)
		if err != nil {
			st.Message = "Activity unknown. Waiting for a complete sample or the configured deadline."
		}
		if st.Window.Ready(now, time.Duration(j.Input.Grace)*time.Second, st.Activity) {
			st.Phase = "retiring"
			st.Message = ""
		}
	case "retiring":
		// A new connection or a restart during the grace period can invalidate
		// an idle decision. Recheck unless the operator set an expired deadline.
		if st.Window.Deadline.IsZero() || now.Before(st.Window.Deadline) {
			st.Activity, _ = c.Remaining(ctx, j.Handoff)
			if now.Sub(last) > 15*time.Second {
				st.Window.ZeroSince = time.Time{}
			}
			if !st.Window.Ready(now, time.Duration(j.Input.Grace)*time.Second, st.Activity) {
				st.Phase = "draining"
				break
			}
		}
		err := j.Old.Retire(ctx, p.Docker, func(ctx context.Context) error {
			current, err := p.Container(ctx, j.New.Project, j.New.Service)
			if err != nil || current != j.New {
				return ErrSource
			}
			if err := c.Active(ctx, j.Handoff); err != nil {
				return err
			}
			if err := p.NPM.ConfirmRoute(ctx, j.Route); err != nil {
				return err
			}
			return p.Probe(ctx, j.Input.Domain, j.Route.Candidate)
		})
		if err != nil {
			st.Message = "Retirement not confirmed. Rechecking the active release and route."
			break
		}
		st.Phase = "complete"
		j.CurrentProject = j.Route.Candidate
	default:
		return nil
	}
	return s.save(ctx, j)
}
