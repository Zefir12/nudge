package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker/dockertest"
	"git.zefirlabs.net/zefir/nudge/backend/internal/notify"
)

func TestCertificates(t *testing.T) {
	t.Parallel()
	const certs = "/api/nginx/certificates"
	var uploads, requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/api/" {
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
			return
		}
		if r.URL.Path == "/api/tokens" {
			fmt.Fprint(w, `{"token":"secret-marker-309","expires":"2099-01-01T00:00:00Z"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret-marker-309" {
			t.Error("missing NPM login")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + certs:
			fmt.Fprint(w, `[{"id":7,"nice_name":"website","provider":"letsencrypt","domain_names":["example.org"],"expires_on":"2030-02-01 10:00:00","meta":{"dns_provider_credentials":"secret-marker-309","certificate_key":"secret-marker-309"}}]`)
		case "GET " + certs + "/dns-providers":
			fmt.Fprint(w, `[{"id":"cloudflare","name":"Cloudflare","credentials":"dns_cloudflare_api_token=secret-marker-309"}]`)
		case "POST " + certs:
			var input struct {
				Provider string
				Domains  []string `json:"domain_names"`
				Meta     struct {
					DNS         bool   `json:"dns_challenge"`
					Provider    string `json:"dns_provider"`
					Credentials string `json:"dns_provider_credentials"`
					Propagation int    `json:"propagation_seconds"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			if input.Provider == "letsencrypt" {
				if len(input.Domains) != 1 {
					t.Error("missing domain")
					return
				}
				if input.Domains[0] == "fail.test" {
					http.Error(w, "secret-marker-309 error", http.StatusBadRequest)
					return
				}
				if input.Domains[0] == "*.example.org" {
					if !input.Meta.DNS || input.Meta.Provider != "cloudflare" || input.Meta.Credentials != "dns_cloudflare_api_token=secret-marker-309" || input.Meta.Propagation != 60 {
						t.Error("wrong DNS payload")
					}
				} else if input.Meta.DNS || input.Meta.Credentials != "" {
					t.Error("unexpected DNS payload")
				}
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":7,"meta":{"dns_provider_credentials":"secret-marker-309"}}`)
		case "POST " + certs + "/7/upload":
			for _, name := range []string{"certificate", "certificate_key", "intermediate_certificate"} {
				f, _, err := r.FormFile(name)
				if err != nil {
					t.Error(err)
					return
				}
				data, err := io.ReadAll(f)
				f.Close()
				if err != nil || len(data) == 0 {
					t.Error("missing upload")
				}
			}
			uploads.Add(1)
			fmt.Fprint(w, `{"certificate_key":"secret-marker-309"}`)
		case "POST " + certs + "/7/renew":
			fmt.Fprint(w, `{"id":7,"meta":{"certificate_key":"secret-marker-309"}}`)
		case "POST " + certs + "/8/renew":
			http.Error(w, "secret-marker-309 provider error", http.StatusInternalServerError)
		case "DELETE " + certs + "/7":
			fmt.Fprint(w, "true")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	var hooks *notify.Service
	et := newEnvTestOpts(t, map[string]*dockertest.Fake{"local": {}}, func(opts *Options) { hooks = opts.Webhooks })
	delivered := make(chan string, 2)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		select {
		case delivered <- string(body):
		default:
			t.Error("unexpected extra delivery")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer endpoint.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); hooks.Run(ctx) }()
	defer func() { cancel(); <-done }()
	user := addUser(t, et.h, et.cookie, "bob", auth.RoleUser)
	base := fmt.Sprintf("/api/v1/environments/%d/npm", et.ids["local"])
	path := base + "/certificates"
	run := func(method, url, body string, cookie *http.Cookie, status int) string {
		t.Helper()
		rec := do(t, et.h, request{method: method, path: url, body: body, cookie: cookie})
		got := rec.Body.String()
		if strings.Contains(got, "secret-marker-309") || strings.Contains(got, "PRIVATE KEY") {
			t.Fatal("secret leaked")
		}
		if rec.Code != status {
			t.Fatalf("%s %s got %d expected %d: %s", method, url, rec.Code, status, got)
		}
		return got
	}
	run("PUT", base, fmt.Sprintf(`{"url":%q,"identity":"bot@example.org","password":"secret-marker-309"}`, srv.URL), et.cookie, 200)
	for _, op := range []struct{ method, path string }{{"GET", ""}, {"GET", "/dns-providers"}, {"POST", ""}, {"POST", "/7/renew"}, {"DELETE", "/7"}} {
		run(op.method, path+op.path, "{}", nil, 401)
		run(op.method, path+op.path, "{}", user, 403)
	}
	const le = `{"provider":"letsencrypt","domain_names":["example.org"]}`
	run("POST", path, strings.Replace(le, "example.org", "*.example.org", 1), et.cookie, 400)
	run("POST", path, `{"provider":"other","nice_name":"invalid","certificate":"fake","certificate_key":"secret-marker-309"}`, et.cookie, 400)
	if requests.Load() != 2 {
		t.Fatal("invalid request reached NPM")
	}
	if !strings.Contains(run("GET", path, "", et.cookie, 200), "2030-02-01T10:00:00Z") {
		t.Fatal("expiry missing")
	}
	if !strings.Contains(run("GET", path+"/dns-providers", "", et.cookie, 200), "dns_cloudflare_api_token") {
		t.Fatal("missing template")
	}
	run("POST", path, le, et.cookie, 201)
	run("POST", path, `{"provider":"letsencrypt","domain_names":["*.example.org"],"dns_provider":"cloudflare","dns_provider_credentials":"dns_cloudflare_api_token=secret-marker-309","propagation_seconds":60}`, et.cookie, 201)
	run("POST", path, strings.Replace(le, "example.org", "fail.test", 1), et.cookie, 400)
	run("POST", "/api/v1/webhooks", fmt.Sprintf(`{"name":"certs","url":%q,"enabled":true,"events":["certificate.renewal_failed"]}`, endpoint.URL), et.cookie, 201)
	run("POST", path+"/7/renew", "", et.cookie, 204)
	run("POST", path+"/8/renew", "", et.cookie, 502)
	select {
	case body := <-delivered:
		var m notify.Message
		if strings.Contains(body, "secret-marker-309") || json.Unmarshal([]byte(body), &m) != nil || m.Event != notify.EventRenewalFailed || m.Certificate == nil || m.Certificate.ID != 8 {
			t.Fatal("unexpected renewal notification")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no renewal webhook")
	}
	run("DELETE", path+"/7", "", et.cookie, 204)

	// Use the disposable test server's key pair, never a real certificate.
	pair := httptest.NewTLSServer(http.NotFoundHandler())
	defer pair.Close()
	crt := pair.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(crt.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: crt.Certificate[0]}))
	custom, err := json.Marshal(map[string]string{"provider": "other", "nice_name": "local", "certificate": leaf, "certificate_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})), "intermediate_certificate": leaf})
	if err != nil {
		t.Fatal(err)
	}
	run("POST", path, string(custom), et.cookie, 201)
	if uploads.Load() != 1 {
		t.Fatal("missing custom upload")
	}
}
