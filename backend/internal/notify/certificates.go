package notify

import (
	"context"
	"fmt"
	"slices"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/environments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

// CertificateRef is deliberately limited to identifiers and expiry.
type CertificateRef struct {
	ID      int64  `json:"id"`
	Expires string `json:"expires_on,omitempty"`
}

// RenewalFailed reports a failed request from nudge. NPM does not expose
// the result of its internal scheduler over REST.
func (s *Service) RenewalFailed(ctx context.Context, env environments.Environment, id int64) {
	m := Message{Event: EventRenewalFailed, Environment: envRef(env), Certificate: &CertificateRef{ID: id},
		Text: fmt.Sprintf("NPM certificate #%d renewal request failed on %s", id, env.Name)}
	if _, err := s.Send(ctx, "", 0, m); err != nil {
		s.log.Warn("queue certificate renewal notification", "environment", env.ID, "certificate", id)
	}
}

// WatchCertificates polls at startup and hourly while expiry notifications are enabled.
func (s *Service) WatchCertificates(ctx context.Context, envs *environments.Service, connections *npm.Service) {
	for ctx.Err() == nil {
		s.checkCertificates(ctx, envs, connections)
		select {
		case <-ctx.Done():
			return
		case <-s.clock.After(time.Hour):
		}
	}
}

func (s *Service) checkCertificates(ctx context.Context, envs *environments.Service, connections *npm.Service) {
	hooks, err := s.List(ctx)
	if err != nil {
		s.log.Warn("list certificate webhooks failed")
		return
	}
	if !slices.ContainsFunc(hooks, func(h Webhook) bool { return h.Enabled && slices.Contains(h.Events, EventCertificateExpiring) }) {
		return
	}
	list, err := envs.List(ctx)
	if err != nil {
		s.log.Warn("list certificate environments failed")
		return
	}
	for _, env := range list {
		if ctx.Err() != nil {
			return
		}
		cfg, err := connections.Get(ctx, env.ID)
		if err != nil {
			s.log.Warn("load NPM settings failed", "environment", env.ID)
			continue
		}
		if cfg.URL == "" {
			continue
		}
		client, err := connections.Client(ctx, env.ID, cfg)
		if err != nil {
			s.log.Warn("open NPM connection failed", "environment", env.ID)
			continue
		}
		certs, err := client.Certificates(ctx)
		if err != nil {
			s.log.Warn("list NPM certificates failed", "environment", env.ID)
			continue
		}
		for _, cert := range certs {
			s.expiry(ctx, env, cert)
		}
	}
}

func (s *Service) expiry(ctx context.Context, env environments.Environment, cert npm.Certificate) {
	expires, err := cert.Expiry()
	if err != nil || expires.After(s.clock.Now().Add(14*24*time.Hour)) {
		return
	}
	key := fmt.Sprintf("npm-expiry/%d/%d/%d", env.ID, cert.ID, expires.Unix())
	m := Message{Event: EventCertificateExpiring, Environment: envRef(env), Certificate: &CertificateRef{ID: cert.ID, Expires: cert.Expires},
		Text: fmt.Sprintf("NPM certificate #%d on %s has expiry %s", cert.ID, env.Name, cert.Expires)}
	if _, err := s.Send(ctx, key, 24*time.Hour, m); err != nil {
		s.log.Warn("queue certificate expiry notification", "environment", env.ID, "certificate", cert.ID)
	}
}
