package npm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const hostsPath = "nginx/proxy-hosts"

// Host errors never include NPM response text or nginx diagnostics.
var (
	ErrInvalidHost = errors.New("invalid proxy host, check the domains, target and configuration")
	ErrPermission  = errors.New("NPM service account lacks permission for this operation")
	ErrMissing     = errors.New("NPM resource not found")
	ErrConflict    = errors.New("NPM reports a conflicting resource")
)

// Target is shared by a host and each of its custom locations.
type Target struct {
	Scheme   string `json:"forward_scheme"`
	Host     string `json:"forward_host"`
	Port     int    `json:"forward_port"`
	Advanced string `json:"advanced_config"`
}

func (t Target) valid() bool {
	return (t.Scheme == "http" || t.Scheme == "https") && strings.TrimSpace(t.Host) != "" && t.Port > 0 && t.Port <= 65535
}

// Location preserves optional per-path overrides, including inherited access.
type Location struct {
	Target
	ID          *int64 `json:"id,omitempty"`
	Path        string `json:"path"`
	ForwardPath string `json:"forward_path,omitempty"`
	AccessID    *int64 `json:"access_list_id,omitempty"`
}

// HostInput allows existing certificate IDs only. NPM's "new" shortcut
// would create certificates outside the dedicated certificate workflow.
type HostInput struct {
	Target
	Domains       []string   `json:"domain_names"`
	AccessID      int64      `json:"access_list_id"`
	CertificateID int64      `json:"certificate_id"`
	SSL           bool       `json:"ssl_forced"`
	HTTP2         bool       `json:"http2_support"`
	HSTS          bool       `json:"hsts_enabled"`
	Subdomains    bool       `json:"hsts_subdomains"`
	TrustProto    bool       `json:"trust_forwarded_proto"`
	Block         bool       `json:"block_exploits"`
	Cache         bool       `json:"caching_enabled"`
	Websocket     bool       `json:"allow_websocket_upgrade"`
	Locations     []Location `json:"locations"`
}

// Host excludes expanded objects and raw NPM metadata.
type Host struct {
	HostInput
	ID      int64 `json:"id"`
	Enabled bool  `json:"enabled"`
	Meta    struct {
		Online *bool `json:"nginx_online,omitempty"`
	} `json:"meta"`
}

// Choices contains only labels and IDs for the proxy editor.
type Choices struct {
	Certificates []struct {
		ID      int64    `json:"id"`
		Name    string   `json:"nice_name"`
		Domains []string `json:"domain_names"`
	} `json:"certificates"`
	AccessLists []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"access_lists"`
}

func (c *Client) resource(ctx context.Context, method, path string, body []byte, out any) error {
	token, err := c.Token(ctx)
	if err != nil {
		return err
	}
	return c.exchange(ctx, method, path, token, body, out)
}

// HostChoices fetches selectors without returning keys, DNS credentials or user records.
func (c *Client) HostChoices(ctx context.Context) (Choices, error) {
	var out Choices
	if err := c.resource(ctx, http.MethodGet, "nginx/certificates", nil, &out.Certificates); err != nil {
		return Choices{}, err
	}
	if err := c.resource(ctx, http.MethodGet, "nginx/access-lists", nil, &out.AccessLists); err != nil {
		return Choices{}, err
	}
	return out, nil
}

// Hosts reads current proxy hosts from NPM.
func (c *Client) Hosts(ctx context.Context) ([]Host, error) {
	var out []Host
	err := c.resource(ctx, http.MethodGet, hostsPath, nil, &out)
	return out, err
}

func hostPath(id int64) string { return hostsPath + "/" + strconv.FormatInt(id, 10) }

// Host reloads an individual host when opening the editor.
func (c *Client) Host(ctx context.Context, id int64) (Host, error) {
	var out Host
	err := c.resource(ctx, http.MethodGet, hostPath(id), nil, &out)
	return out, err
}

// SaveHost creates a host for id zero or updates an existing one.
func (c *Client) SaveHost(ctx context.Context, id int64, in HostInput) (Host, error) {
	if !in.valid() || len(in.Domains) == 0 || len(in.Domains) > 100 || in.CertificateID < 0 || in.AccessID < 0 {
		return Host{}, ErrInvalidHost
	}
	for _, d := range in.Domains {
		if strings.TrimSpace(d) == "" {
			return Host{}, ErrInvalidHost
		}
	}
	for _, loc := range in.Locations {
		if !loc.valid() || strings.TrimSpace(loc.Path) == "" || (loc.AccessID != nil && *loc.AccessID < 0) {
			return Host{}, ErrInvalidHost
		}
	}
	if in.Locations == nil {
		in.Locations = []Location{}
	}
	body, err := json.Marshal(in)
	if err != nil {
		return Host{}, ErrInvalidHost
	}
	method, path := http.MethodPost, hostsPath
	if id != 0 {
		method, path = http.MethodPut, hostPath(id)
	}
	var out Host
	if err := c.resource(ctx, method, path, body, &out); err != nil {
		return Host{}, err
	}
	if out.ID <= 0 {
		return Host{}, ErrConnection
	}
	return out, nil
}

// ChangeHost uses explicit actions so a new host cannot be created by an ID typo.
func (c *Client) ChangeHost(ctx context.Context, id int64, action string) error {
	method, path := http.MethodPost, hostPath(id)
	switch action {
	case "enable", "disable":
		path += "/" + action
	case "delete":
		method = http.MethodDelete
	default:
		return ErrInvalidHost
	}
	var ok bool
	if err := c.resource(ctx, method, path, nil, &ok); err != nil {
		return err
	}
	if !ok {
		return ErrConnection
	}
	return nil
}
