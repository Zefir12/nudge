package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker/dockertest"
)

func TestNPMRouting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, body, field, invalid string }{
		{"streams", `{"incoming_port":443,"forwarding_host":"game","forwarding_port":9000,"udp_forwarding":true}`, "forwarding_host", `{"incoming_port":1,"forwarding_host":"game","forwarding_port":9000}`},
		{"dead-hosts", `{"domain_names":["old.test"],"certificate_id":2,"ssl_forced":true}`, "domain_names", `{"domain_names":[]}`},
		{"redirection-hosts", `{"domain_names":["a.test"],"forward_domain_name":"b.test","forward_scheme":"https","forward_http_code":301,"preserve_path":true}`, "forward_domain_name", `{"domain_names":["a.test"],"forward_domain_name":"b.test","forward_scheme":"https","forward_http_code":500}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var mu sync.Mutex
			var row map[string]any
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				calls++
				switch r.URL.Path {
				case "/api/":
					fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
					return
				case "/api/tokens":
					fmt.Fprint(w, `{"token":"session","expires":"2099-01-01T00:00:00Z"}`)
					return
				}
				if r.Header.Get("Authorization") != "Bearer session" {
					t.Error("missing login")
				}
				base := "/api/nginx/" + tc.kind
				switch r.Method + " " + r.URL.Path {
				case "GET " + base:
					if row == nil {
						fmt.Fprint(w, "[]")
						return
					}
					if err := json.NewEncoder(w).Encode([]any{row}); err != nil {
						t.Error(err)
					}
				case "POST " + base, "PUT " + base + "/3":
					row = nil
					if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
						t.Error(err)
						return
					}
					if row[tc.field] == nil || row["id"] != nil || row["meta"] != nil || row["enabled"] != nil {
						t.Error("wrong schema")
					}
					if (tc.kind == "streams") != (row["incoming_port"] != nil) || (tc.kind == "redirection-hosts") != (row["forward_scheme"] != nil) {
						t.Error("unrelated fields forwarded")
					}
					row["id"] = 3
					row["meta"] = map[string]string{"error": "private-marker"}
					if err := json.NewEncoder(w).Encode(row); err != nil {
						t.Error(err)
					}
				case "DELETE " + base + "/3":
					row = nil
					fmt.Fprint(w, true)
				case "DELETE " + base + "/9":
					http.Error(w, "private-marker", http.StatusBadRequest)
				default:
					t.Error("unexpected request")
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			et := newEnvTest(t, map[string]*dockertest.Fake{"local": {}})
			user := addUser(t, et.h, et.cookie, "viewer", auth.RoleUser)
			base := fmt.Sprintf("/api/v1/environments/%d/npm", et.ids["local"])
			path := base + "/routing/" + tc.kind
			run := func(method, url, body string, cookie *http.Cookie, status int) string {
				t.Helper()
				rec := do(t, et.h, request{method: method, path: url, body: body, cookie: cookie})
				if strings.Contains(rec.Body.String(), "private-marker") {
					t.Fatal("upstream details leaked")
				}
				if rec.Code != status {
					t.Fatalf("%s %s got %d want %d %s", method, url, rec.Code, status, rec.Body)
				}
				return strings.TrimSpace(rec.Body.String())
			}
			run("PUT", base, fmt.Sprintf(`{"url":%q,"identity":"bot@example.org","password":"test"}`, server.URL), et.cookie, 200)
			for _, op := range []struct{ method, suffix string }{{"GET", ""}, {"POST", ""}, {"PUT", "/3"}, {"DELETE", "/3"}} {
				run(op.method, path+op.suffix, tc.body, user, 403)
				run(op.method, path+op.suffix, tc.body, nil, 401)
			}
			run("GET", base+"/routing/tokens", "", et.cookie, 400)
			run("POST", path, tc.invalid, et.cookie, 400)
			run("DELETE", path+"/0", "", et.cookie, 400)
			mu.Lock()
			if calls != 2 {
				t.Error("bad input reached NPM")
			}
			mu.Unlock()
			created := run("POST", path, tc.body, et.cookie, 201)
			run("PUT", path+"/3", created, et.cookie, 200)
			mu.Lock()
			row["certificate_id"] = 42
			mu.Unlock()
			if !strings.Contains(run("GET", path, "", et.cookie, 200), `"certificate_id":42`) {
				t.Fatal("stale list")
			}
			run("DELETE", path+"/9", "", et.cookie, 400)
			run("DELETE", path+"/3", "", et.cookie, 204)
			if run("GET", path, "", et.cookie, 200) != "[]" {
				t.Fatal("delete failed")
			}
		})
	}
}
