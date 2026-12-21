// Package npm connects to a separate Nginx Proxy Manager instance.
package npm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Version is the supported NPM API release.
const Version = "2.17.1"

// Connection errors are safe to return without upstream response bodies.
var (
	ErrConnection = errors.New("NPM did not return a valid response")
	ErrLogin      = errors.New("NPM rejected the service account or requires additional authentication")
	ErrTimeout    = errors.New("NPM connection timed out")
	ErrVersion    = errors.New("unsupported NPM version")
)

type session struct {
	Token   string
	Expires time.Time
}

// Client owns one connection's token. Never share it between environments.
type Client struct {
	settings Settings
	password string
	now      func() time.Time
	mu       sync.Mutex
	session  session
}

func (c *Client) request(ctx context.Context, path, bearer string, body []byte, result any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	return c.exchange(ctx, method, path, bearer, body, result)
}

func (c *Client) exchange(ctx context.Context, method, path, bearer string, body []byte, result any) error {
	return c.send(ctx, method, path, bearer, body, "application/json", result)
}

func (c *Client) send(ctx context.Context, method, path, bearer string, body []byte, contentType string, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.settings.URL+"/api/"+path, bytes.NewReader(body))
	if err != nil {
		return ErrConnection
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// DNS propagation and certbot can take several minutes.
	if method == http.MethodPost && strings.HasPrefix(path, certPath) {
		client.Timeout = 10 * time.Minute
	}
	// Only the configured admin URL is used. Never send secrets to a redirect.
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ErrTimeout
		}
		return ErrConnection
	}
	defer resp.Body.Close()
	if path == "tokens" && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		return ErrLogin
	}
	if path != "tokens" && path != "" {
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			if strings.HasPrefix(path, certPath) {
				return ErrCertificate
			}
			return ErrInvalidHost
		case http.StatusForbidden:
			return ErrPermission
		case http.StatusNotFound:
			return ErrMissing
		case http.StatusConflict:
			return ErrConflict
		}
	}
	if resp.StatusCode != http.StatusOK && (method != http.MethodPost || resp.StatusCode != http.StatusCreated) {
		return ErrConnection
	}
	if result == nil {
		return nil
	}
	limit := int64(64 << 10)
	if path != "" && path != "tokens" {
		limit = 8 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	if err != nil || int64(len(data)) > limit || json.Unmarshal(data, result) != nil {
		return ErrConnection
	}
	return nil
}

func (c *Client) checkVersion(ctx context.Context) error {
	var health struct {
		Status  string
		Version struct{ Major, Minor, Revision int }
	}
	if err := c.request(ctx, "", "", nil, &health); err != nil {
		return err
	}
	if health.Status != "OK" {
		return ErrConnection
	}
	v := health.Version
	got := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Revision)
	if got != Version {
		return fmt.Errorf("%w: found %s, expected %s", ErrVersion, got, Version)
	}
	return nil
}

// Token refreshes a live session shortly before expiry. An expired JWT can
// no longer authorize refresh, so authenticate again with the service account.
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.session.Expires.After(now.Add(time.Minute)) {
		return c.session.Token, nil
	}
	if err := c.checkVersion(ctx); err != nil {
		return "", err
	}
	var next session
	if c.session.Expires.After(now) {
		err := c.request(ctx, "tokens", c.session.Token, nil, &next)
		if err != nil && !errors.Is(err, ErrLogin) {
			return "", err
		}
	}
	if next.Token == "" {
		body, err := json.Marshal(map[string]string{"identity": c.settings.Identity, "secret": c.password})
		if err != nil {
			return "", ErrConnection
		}
		next = session{}
		if err := c.request(ctx, "tokens", "", body, &next); err != nil {
			return "", err
		}
	}
	if next.Token == "" || !next.Expires.After(c.now()) {
		return "", ErrLogin
	}
	c.session = next
	return next.Token, nil
}
