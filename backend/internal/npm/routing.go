package npm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// ErrRouting reports an invalid routing rule without including NPM diagnostics.
var ErrRouting = errors.New("invalid NPM routing rule, check the domains, target, ports and protocols")

// WebRule contains settings shared by redirects and 404 hosts.
type WebRule struct {
	Domains    []string `json:"domain_names"`
	SSL        bool     `json:"ssl_forced"`
	HTTP2      bool     `json:"http2_support"`
	HSTS       bool     `json:"hsts_enabled"`
	Subdomains bool     `json:"hsts_subdomains"`
	Advanced   string   `json:"advanced_config"`
}

// Redirect fields only apply to redirection hosts.
type Redirect struct {
	Scheme      string `json:"forward_scheme"`
	Destination string `json:"forward_domain_name"`
	Code        int    `json:"forward_http_code"`
	Preserve    bool   `json:"preserve_path"`
	Block       bool   `json:"block_exploits"`
}

// Stream forwards TCP or UDP at NPM, never at the nudge server.
type Stream struct {
	Port   int    `json:"incoming_port"`
	Host   string `json:"forwarding_host"`
	Target int    `json:"forwarding_port"`
	TCP    bool   `json:"tcp_forwarding"`
	UDP    bool   `json:"udp_forwarding"`
}

// Rule is the public projection of an NPM routing entry.
type Rule struct {
	ID          int64 `json:"id"`
	Enabled     bool  `json:"enabled"`
	Certificate int64 `json:"certificate_id"`
	WebRule
	Redirect
	Stream
}

func rulePath(kind string) (string, error) {
	switch kind {
	case "redirection-hosts", "dead-hosts", "streams":
		return "nginx/" + kind, nil
	default:
		return "", ErrRouting
	}
}

func (r Rule) payload(kind string) ([]byte, error) {
	if r.Certificate < 0 {
		return nil, ErrRouting
	}
	if kind == "streams" {
		if r.Port < 1 || r.Port > 65535 || r.Target < 1 || r.Target > 65535 || strings.TrimSpace(r.Host) == "" || (!r.TCP && !r.UDP) {
			return nil, ErrRouting
		}
		return json.Marshal(struct {
			Stream
			Certificate int64 `json:"certificate_id"`
		}{r.Stream, r.Certificate})
	}
	if len(r.Domains) == 0 || len(r.Domains) > 100 {
		return nil, ErrRouting
	}
	for _, d := range r.Domains {
		if strings.TrimSpace(d) == "" {
			return nil, ErrRouting
		}
	}
	var redirect *Redirect
	if kind == "redirection-hosts" {
		if (r.Scheme != "auto" && r.Scheme != "https" && r.Scheme != "http") || r.Code < 300 || r.Code > 308 || strings.TrimSpace(r.Destination) == "" {
			return nil, ErrRouting
		}
		redirect = &r.Redirect
	}
	return json.Marshal(struct {
		WebRule
		*Redirect
		Certificate int64 `json:"certificate_id"`
	}{r.WebRule, redirect, r.Certificate})
}

// Rules lists one supported resource type without expanded records or metadata.
func (c *Client) Rules(ctx context.Context, kind string) ([]Rule, error) {
	path, err := rulePath(kind)
	if err != nil {
		return nil, err
	}
	var rows []Rule
	if err = c.resource(ctx, http.MethodGet, path, nil, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, ErrConnection
	}
	return rows, nil
}

// SaveRule sends just the writable fields allowed by the selected NPM schema.
func (c *Client) SaveRule(ctx context.Context, kind string, id int64, in Rule) (Rule, error) {
	path, err := rulePath(kind)
	if err != nil {
		return Rule{}, err
	}
	body, err := in.payload(kind)
	if err != nil {
		return Rule{}, ErrRouting
	}
	method := http.MethodPost
	if id != 0 {
		method = http.MethodPut
		path += "/" + strconv.FormatInt(id, 10)
	}
	var out Rule
	if err = c.resource(ctx, method, path, body, &out); err != nil {
		if errors.Is(err, ErrInvalidHost) {
			return Rule{}, ErrRouting
		}
		return Rule{}, err
	}
	if out.ID <= 0 {
		return Rule{}, ErrConnection
	}
	return out, nil
}

// DeleteRule removes a single entry by its numeric ID.
func (c *Client) DeleteRule(ctx context.Context, kind string, id int64) error {
	path, err := rulePath(kind)
	if err != nil {
		return err
	}
	var ok bool
	if err = c.resource(ctx, http.MethodDelete, path+"/"+strconv.FormatInt(id, 10), nil, &ok); err != nil {
		return err
	}
	if !ok {
		return ErrConnection
	}
	return nil
}
