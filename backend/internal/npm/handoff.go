package npm

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

var candidateDNS = regexp.MustCompile(`^nudge-release-[0-9a-f]{32}$`)

// HandoffRoute pins a single linked host and the immutable releases for a run.
// Original is the approved live configuration before the first switch.
type HandoffRoute struct {
	Environment int64
	Deployment  int64
	Connection  Settings
	Stack       string
	Service     string
	Source      string
	Candidate   string
	Original    Host
}

// WithRoute handles switch and restore. The caller supplies application steps
// and an end-to-end probe through the proxy that checks the release identity.
// Reconstruct the same pinned plan on recovery, never from a fresh host read.
func (s *Service) WithRoute(r HandoffRoute, app deployments.HandoffStep, probe func(context.Context, string) error) (deployments.HandoffStep, error) {
	h := r.Original
	if app == nil || probe == nil || r.Environment <= 0 || r.Deployment <= 0 || r.Stack == "" || r.Service == "" ||
		r.Source == "" || r.Source == r.Candidate || r.Candidate == h.Host || !candidateDNS.MatchString(r.Candidate) ||
		h.ID <= 0 || !h.Enabled || !h.valid() || !validForwardHost(h.Host) || len(h.Domains) == 0 ||
		h.Advanced != "" || len(h.Locations) != 0 || h.Cache {
		return nil, ErrInvalidHost
	}
	h.Domains = slices.Clone(h.Domains)
	h.Locations = nil
	return func(ctx context.Context, transfer deployments.Handoff) error {
		if transfer.Deployment != r.Deployment || transfer.Source != r.Source || transfer.Target != r.Candidate {
			return ErrConflict
		}
		from, to := h.HostInput, h.HostInput
		to.Host = r.Candidate
		release := r.Candidate
		switch transfer.Phase {
		case "switch":
		case "restore":
			from, to = to, from
			release = r.Source
		default:
			return app(ctx, transfer)
		}
		if err := s.moveRoute(ctx, r, from, to); err != nil {
			return err
		}
		return probe(ctx, release)
	}, nil
}

// linked checks both the saved connection and the original stack association.
// Host IDs are local to an NPM instance and can be reused after deletion.
func (s *Service) linked(ctx context.Context, r HandoffRoute) error {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM stack_proxy_hosts h JOIN npm_connections c USING (environment_id)
		JOIN deployments d ON d.environment_id=h.environment_id AND d.stack=h.stack
		WHERE d.id=? AND h.environment_id=? AND h.stack=? AND h.service=? AND h.host_id=? AND c.url=? AND c.identity=?
	)`, r.Deployment, r.Environment, r.Stack, r.Service, r.Original.ID, r.Connection.URL, r.Connection.Identity).Scan(&ok)
	if err != nil {
		return fmt.Errorf("check handoff route: %w", err)
	}
	if !ok {
		return ErrConflict
	}
	return nil
}

func (s *Service) moveRoute(ctx context.Context, r HandoffRoute, from, to HostInput) error {
	if err := s.linked(ctx, r); err != nil {
		return err
	}
	c, err := s.Client(ctx, r.Environment, r.Connection)
	if err != nil {
		return err
	}
	id := r.Original.ID
	for attempt := range 2 {
		live, err := c.Host(ctx, id)
		if err != nil {
			return err
		}
		if live.ID != id || !live.Enabled || len(live.Locations) != 0 {
			return ErrConflict
		}
		live.Locations = nil
		if err := s.linked(ctx, r); err != nil {
			return err
		}
		online := live.Meta.Online != nil && *live.Meta.Online
		if reflect.DeepEqual(live.HostInput, to) {
			if !online {
				return ErrConnection
			}
			return nil
		}
		// An offline candidate must still be reversible. Never promote from
		// an unhealthy source or overwrite an unexpected third configuration.
		if attempt != 0 || !reflect.DeepEqual(live.HostInput, from) || (!online && to.Host == r.Candidate) {
			return ErrConflict
		}
		saved, err := c.SaveHost(ctx, id, to)
		if err != nil {
			return err
		}
		if saved.ID != id {
			return ErrConflict
		}
	}
	return ErrConflict
}

// ConfirmRoute is a read-only cleanup guard. It never repairs route drift.
func (s *Service) ConfirmRoute(ctx context.Context, r HandoffRoute) error {
	target := r.Original.HostInput
	target.Host = r.Candidate
	target.Locations = nil
	return s.moveRoute(ctx, r, target, target)
}

// ConfirmSource requires a linked, healthy original host before preparation.
func (s *Service) ConfirmSource(ctx context.Context, r HandoffRoute, domain string) error {
	if !validDomain(domain) || !slices.Contains(r.Original.Domains, domain) {
		return ErrInvalidHost
	}
	source := r.Original.HostInput
	source.Locations = nil
	return s.moveRoute(ctx, r, source, source)
}
