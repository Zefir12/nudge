package npm

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// ExposureInput is a narrow allowlist. No stack files, environment values or
// arbitrary nginx directives are forwarded to NPM.
type ExposureInput struct {
	Service       string `json:"service"`
	Domain        string `json:"domain"`
	Scheme        string `json:"forward_scheme"`
	Host          string `json:"forward_host"`
	Port          int    `json:"forward_port"`
	AccessID      int64  `json:"access_list_id"`
	CertificateID int64  `json:"certificate_id"`
	DNSProvider   string `json:"dns_provider"`
	Credentials   string `json:"dns_provider_credentials"`
	Propagation   *int   `json:"propagation_seconds"`
	ForceSSL      bool   `json:"ssl_forced"`
	Websocket     bool   `json:"allow_websocket_upgrade"`
}

// Exposure shows a live NPM host linked to a stack service.
type Exposure struct {
	Service           string   `json:"service"`
	HostID            int64    `json:"host_id"`
	Domains           []string `json:"domain_names"`
	Host              string   `json:"forward_host"`
	Port              int      `json:"forward_port"`
	Enabled           bool     `json:"enabled"`
	CertificateID     int64    `json:"certificate_id"`
	Expires           string   `json:"expires_on"`
	CertificateStatus string   `json:"certificate_status"`
}

// ExposureResult retains safe IDs for recovery after a partial upstream write.
type ExposureResult struct {
	HostID        int64  `json:"host_id,omitempty"`
	CertificateID int64  `json:"certificate_id,omitempty"`
	Error         string `json:"error,omitempty"`
}

// Expose checks for an existing domain before issuing. NPM writes cannot be
// rolled back atomically, so leave created resources intact for inspection.
func (s *Service) Expose(ctx context.Context, c *Client, env int64, stack string, in ExposureInput) (ExposureResult, error) {
	var result ExposureResult
	target := Target{Scheme: in.Scheme, Host: strings.TrimSpace(in.Host), Port: in.Port}
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	if !target.valid() || !validForwardHost(target.Host) || in.CertificateID < 0 || in.AccessID < 0 || !validDomain(domain) {
		return result, ErrInvalidHost
	}
	hosts, err := c.Hosts(ctx)
	if err != nil {
		return result, err
	}
	for _, h := range hosts {
		if slices.ContainsFunc(h.Domains, func(d string) bool { return strings.EqualFold(d, domain) }) {
			return result, ErrConflict
		}
	}
	certID := in.CertificateID
	if certID == 0 {
		certID, err = c.CreateCertificate(ctx, CertificateInput{Provider: "letsencrypt", Domains: []string{domain}, DNSProvider: in.DNSProvider, Credentials: in.Credentials, Propagation: in.Propagation})
		if err != nil {
			return result, err
		}
	} else {
		certs, err := c.Certificates(ctx)
		if err != nil {
			return result, err
		}
		if !slices.ContainsFunc(certs, func(cert Certificate) bool { return cert.ID == certID }) {
			return result, ErrMissing
		}
	}
	result.CertificateID = certID
	h, err := c.SaveHost(ctx, 0, HostInput{Target: target, Domains: []string{domain}, CertificateID: certID, SSL: in.ForceSSL, Websocket: in.Websocket, AccessID: in.AccessID})
	if err != nil {
		result.Error = fmt.Sprintf("Certificate #%d is available. Proxy creation was not confirmed. Check NPM before retrying with this certificate.", certID)
		return result, err
	}
	result.HostID = h.ID
	// Finish the local bookkeeping even if the browser closed after creation.
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// A fresh create can reuse the ID of an externally deleted host. Only
	// a confirmed NPM create can replace that old association.
	res, err := s.db.ExecContext(dbCtx, `INSERT INTO stack_proxy_hosts(environment_id,stack,service,host_id)
 SELECT environment_id,?,?,? FROM npm_connections WHERE environment_id=? AND url=?
 ON CONFLICT(environment_id,host_id) DO UPDATE SET stack=excluded.stack,service=excluded.service`, stack, in.Service, h.ID, env, c.settings.URL)
	if err == nil {
		var n int64
		n, err = res.RowsAffected()
		if n == 0 && err == nil {
			err = errors.New("NPM destination changed")
		}
	}
	if err != nil {
		result.Error = fmt.Sprintf("NPM created host #%d with certificate #%d, but the stack link failed. Do not retry creation.", h.ID, certID)
	}
	return result, err
}

func validForwardHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	if len(host) > 255 {
		return false
	}
	for _, ch := range strings.ToLower(host) {
		valid := ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || strings.ContainsRune("._-", ch)
		if !valid {
			return false
		}
	}
	return true
}

func validDomain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, label := range strings.Split(d, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			valid := ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-'
			if !valid {
				return false
			}
		}
	}
	return true
}

// Links resolves only host IDs associated with the selected environment and stack.
// Hosts deleted outside nudge immediately disappear from the result.
func (s *Service) Links(ctx context.Context, env int64, stack string) ([]Exposure, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT host_id,service,url,identity FROM stack_proxy_hosts
 JOIN npm_connections USING(environment_id) WHERE environment_id=? AND stack=?`, env, stack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cfg Settings
	links := map[int64]string{}
	for rows.Next() {
		var id int64
		var svc string
		if err := rows.Scan(&id, &svc, &cfg.URL, &cfg.Identity); err != nil {
			return nil, err
		}
		links[id] = svc
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Exposure{}
	if len(links) == 0 {
		return out, nil
	}
	c, err := s.Client(ctx, env, cfg)
	if err != nil {
		return nil, err
	}
	hosts, err := c.Hosts(ctx)
	if err != nil {
		return nil, err
	}
	certs, err := c.Certificates(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]Certificate{}
	for _, cert := range certs {
		byID[cert.ID] = cert
	}
	now := c.now()
	for _, h := range hosts {
		svc, ok := links[h.ID]
		if !ok {
			continue
		}
		cert, found := byID[h.CertificateID]
		expires, parseErr := cert.Expiry()
		status := "valid"
		switch {
		case h.CertificateID == 0:
			status = "none"
		case !found:
			status = "missing"
		case parseErr != nil:
			status = "unknown"
		case !expires.After(now):
			status = "expired"
		case !expires.After(now.Add(14 * 24 * time.Hour)):
			status = "expiring"
		}
		out = append(out, Exposure{Service: svc, HostID: h.ID, Domains: h.Domains, Host: h.Host, Port: h.Port, Enabled: h.Enabled, CertificateID: h.CertificateID, Expires: cert.Expires, CertificateStatus: status})
	}
	return out, nil
}

// ForgetStack removes associations only. Remote resources remain under admin control.
func (s *Service) ForgetStack(ctx context.Context, env int64, stack string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM stack_proxy_hosts WHERE environment_id=? AND stack=?", env, stack)
	return err
}
