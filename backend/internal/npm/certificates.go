package npm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const certPath = "nginx/certificates"

// Certificate errors omit upstream diagnostics, which can include DNS secrets.
var (
	ErrCertificate = errors.New("invalid certificate request, check domains, challenge and credentials")
	ErrKeyPair     = errors.New("provide a matching PEM certificate and unencrypted private key")
	ErrUpload      = errors.New("NPM created a certificate entry but upload failed, check the entry before retrying")
)

// Certificate deliberately excludes all NPM metadata, including PEMs and DNS tokens.
type Certificate struct {
	ID       int64    `json:"id"`
	Name     string   `json:"nice_name"`
	Domains  []string `json:"domain_names"`
	Provider string   `json:"provider"`
	Expires  string   `json:"expires_on"`
}

// Expiry accepts the ISO timestamp and the zone-less database format returned by NPM.
func (c Certificate) Expiry() (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, c.Expires); err == nil {
		return t, nil
	}
	return time.Parse(time.DateTime, c.Expires)
}

// Certificates reads live metadata without retaining a local copy.
func (c *Client) Certificates(ctx context.Context) ([]Certificate, error) {
	var list []Certificate
	if err := c.resource(ctx, http.MethodGet, certPath, nil, &list); err != nil {
		return nil, err
	}
	if list == nil {
		return nil, ErrConnection
	}
	for i, item := range list {
		if t, err := item.Expiry(); err == nil {
			list[i].Expires = t.UTC().Format(time.RFC3339)
		} else {
			list[i].Expires = ""
		}
	}
	return list, nil
}

// DNSProvider includes field names from NPM's example, never values.
type DNSProvider struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
}

// DNSProviders fetches the provider list from this environment's NPM instance.
func (c *Client) DNSProviders(ctx context.Context) ([]DNSProvider, error) {
	var raw []struct{ ID, Name, Credentials string }
	if err := c.resource(ctx, http.MethodGet, certPath+"/dns-providers", nil, &raw); err != nil {
		return nil, err
	}
	list := make([]DNSProvider, 0, len(raw))
	for _, provider := range raw {
		p := DNSProvider{ID: provider.ID, Name: provider.Name, Fields: []string{}}
		for line := range strings.SplitSeq(provider.Credentials, "\n") {
			key, _, ok := strings.Cut(line, "=")
			if key = strings.TrimSpace(key); ok && strings.HasPrefix(key, "dns_") {
				p.Fields = append(p.Fields, key)
			}
		}
		list = append(list, p)
	}
	return list, nil
}

// CertificateInput is write-only. NPM holds any credentials needed for renewal.
type CertificateInput struct {
	Provider    string   `json:"provider"`
	Name        string   `json:"nice_name"`
	Domains     []string `json:"domain_names"`
	DNSProvider string   `json:"dns_provider"`
	Credentials string   `json:"dns_provider_credentials"`
	Propagation *int     `json:"propagation_seconds"`
	PEM         string   `json:"certificate"`
	Key         string   `json:"certificate_key"`
	Chain       string   `json:"intermediate_certificate"`
}

func (c *Client) challenge(ctx context.Context, in CertificateInput) (map[string]any, error) {
	dns := in.DNSProvider != ""
	if len(in.Domains) == 0 || len(in.Domains) > 100 || in.Key != "" || in.PEM != "" || in.Chain != "" {
		return nil, ErrCertificate
	}
	for _, d := range in.Domains {
		if strings.TrimSpace(d) == "" || (!dns && strings.Contains(d, "*")) {
			return nil, ErrCertificate
		}
	}
	meta := map[string]any{"dns_challenge": dns}
	if !dns {
		if in.Credentials != "" || in.Propagation != nil {
			return nil, ErrCertificate
		}
		return meta, nil
	}
	if strings.TrimSpace(in.Credentials) == "" || (in.Propagation != nil && *in.Propagation < 0) {
		return nil, ErrCertificate
	}
	providers, err := c.DNSProviders(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if p.ID == in.DNSProvider {
			meta["dns_provider"] = in.DNSProvider
			meta["dns_provider_credentials"] = in.Credentials
			if in.Propagation != nil {
				meta["propagation_seconds"] = *in.Propagation
			}
			return meta, nil
		}
	}
	return nil, ErrCertificate
}

// CreateCertificate issues through NPM or uploads a locally checked key pair.
func (c *Client) CreateCertificate(ctx context.Context, in CertificateInput) (int64, error) {
	payload := map[string]any{"provider": in.Provider}
	switch in.Provider {
	case "letsencrypt":
		meta, err := c.challenge(ctx, in)
		if err != nil {
			return 0, err
		}
		payload["domain_names"] = in.Domains
		payload["meta"] = meta
	case "other":
		if strings.TrimSpace(in.Name) == "" || in.Credentials != "" || in.DNSProvider != "" {
			return 0, ErrCertificate
		}
		if _, err := tls.X509KeyPair([]byte(in.PEM), []byte(in.Key)); err != nil {
			return 0, ErrKeyPair
		}
		payload["nice_name"] = strings.TrimSpace(in.Name)
	default:
		return 0, ErrCertificate
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, ErrCertificate
	}
	var result struct{ ID int64 }
	if err := c.resource(ctx, http.MethodPost, certPath, body, &result); err != nil {
		return 0, err
	}
	if result.ID <= 0 {
		return 0, ErrConnection
	}
	if in.Provider == "other" {
		if err := c.upload(ctx, result.ID, in); err != nil {
			return 0, fmt.Errorf("%w (#%d)", ErrUpload, result.ID)
		}
	}
	return result.ID, nil
}

func (c *Client) upload(ctx context.Context, id int64, in CertificateInput) error {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for name, value := range map[string]string{"certificate": in.PEM, "certificate_key": in.Key, "intermediate_certificate": in.Chain} {
		if value == "" {
			continue
		}
		file, err := writer.CreateFormFile(name, name+".pem")
		if err != nil {
			return err
		}
		if _, err := file.Write([]byte(value)); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	token, err := c.Token(ctx)
	if err != nil {
		return err
	}
	// NPM echoes the key in this response. Never decode or return it.
	return c.send(ctx, http.MethodPost, certURL(id)+"/upload", token, buf.Bytes(), writer.FormDataContentType(), nil)
}

func certURL(id int64) string { return certPath + "/" + strconv.FormatInt(id, 10) }

// Renew asks NPM to renew a Let's Encrypt certificate.
func (c *Client) Renew(ctx context.Context, id int64) error {
	var result struct{ ID int64 }
	if err := c.resource(ctx, http.MethodPost, certURL(id)+"/renew", nil, &result); err != nil {
		return err
	}
	if result.ID != id {
		return ErrConnection
	}
	return nil
}

// DeleteCertificate removes the certificate in NPM.
func (c *Client) DeleteCertificate(ctx context.Context, id int64) error {
	var ok bool
	if err := c.resource(ctx, http.MethodDelete, certURL(id), nil, &ok); err != nil {
		return err
	}
	if !ok {
		return ErrConnection
	}
	return nil
}
