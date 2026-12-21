package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
	"git.zefirlabs.net/zefir/nudge/backend/internal/tunnel"
	"git.zefirlabs.net/zefir/nudge/backend/internal/tunnel/tunneltest"
)

func TestStackExposures(t *testing.T) {
	t.Parallel()
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("agent=%t", remote), func(t *testing.T) {
			var et envTest
			var dir string
			var id int64
			if remote {
				dir = t.TempDir()
				at := newAgentTestOpts(t, func(o *Options) { o.StacksDir = dir })
				docker := fakeDockerAPI()
				_, err := tunneltest.Connect(t, at.url, at.header, tunnel.Hello{Version: "v9.9.9", Hostname: "nas"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/containers/json") {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `[{"Id":"c1","Labels":{"com.docker.compose.project":"web","com.docker.compose.service":"app"}}]`)
						return
					}
					docker.ServeHTTP(w, r)
				}))
				if err != nil {
					t.Fatal(err)
				}
				at.waitOnline(t, true)
				et = at.envTest
				id = at.envID
			} else {
				st := newStackTest(t)
				et = st.envTest
				id = et.ids["local"]
				dir = st.dir
			}
			ids := []int64{id}
			if !remote {
				ids = append(ids, et.ids["broken"])
			}
			for _, eid := range ids {
				if err := stacks.NewDir(filepath.Join(dir, strconv.FormatInt(eid, 10))).Create("web", stacks.Files{Compose: "services: {}", Env: "PASSWORD=stack-private"}); err != nil {
					t.Fatal(err)
				}
			}
			var mu sync.Mutex
			issued, calls := 0, 0
			var host map[string]any
			var expired bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				calls++
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				if strings.Contains(string(body), "stack-private") {
					t.Error("stack environment leaked")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /api/":
					fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
				case "POST /api/tokens":
					fmt.Fprint(w, `{"token":"session","expires":"2099-01-01T00:00:00Z"}`)
				case "GET /api/nginx/proxy-hosts":
					if host == nil {
						fmt.Fprint(w, "[]")
						return
					}
					if err := json.NewEncoder(w).Encode([]any{host}); err != nil {
						t.Error(err)
					}
				case "POST /api/nginx/certificates":
					issued++
					if !strings.Contains(string(body), "site.example.org") {
						t.Error("wrong domain")
					}
					fmt.Fprint(w, `{"id":7}`)
				case "GET /api/nginx/certificates":
					if expired {
						fmt.Fprint(w, `[{"id":7,"expires_on":"2020-01-01T00:00:00Z"}]`)
					} else {
						fmt.Fprint(w, `[{"id":7,"expires_on":"2099-01-01T00:00:00Z"}]`)
					}
				case "POST /api/nginx/proxy-hosts":
					if strings.Contains(string(body), "reject") {
						http.Error(w, "private-upstream", http.StatusBadRequest)
						return
					}
					if err := json.Unmarshal(body, &host); err != nil {
						t.Error(err)
						return
					}
					if host["certificate_id"] != float64(7) || host["ssl_forced"] != true {
						t.Error("missing SSL")
					}
					host["id"] = 5
					host["enabled"] = true
					if err := json.NewEncoder(w).Encode(host); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			user := addUser(t, et.h, et.cookie, "viewer", auth.RoleUser)
			base := fmt.Sprintf("/api/v1/environments/%d", id)
			path := base + "/stacks/web/exposures"
			run := func(method, url, body string, cookie *http.Cookie, status int) string {
				t.Helper()
				rec := do(t, et.h, request{method: method, path: url, body: body, cookie: cookie})
				if strings.Contains(rec.Body.String(), "private-upstream") {
					t.Fatal("upstream error leaked")
				}
				if rec.Code != status {
					t.Fatalf("%s %s got %d want %d %s", method, url, rec.Code, status, rec.Body)
				}
				return strings.TrimSpace(rec.Body.String())
			}
			run("PUT", base+"/npm", fmt.Sprintf(`{"url":%q,"identity":"bot@example.org","password":"test"}`, server.URL), et.cookie, 200)
			const input = `{"service":"app","domain":"site.example.org","forward_scheme":"http","forward_host":"reject","forward_port":8080,"ssl_forced":true}`
			run("GET", path, "", user, 403)
			run("POST", path, input, user, 403)
			run("POST", path, input, nil, 401)
			run("POST", path, strings.Replace(input, `"app"`, `"foreign"`, 1), et.cookie, 404)
			run("POST", path, strings.Replace(input, "8080", "0", 1), et.cookie, 400)
			run("POST", path, strings.Replace(input, "reject", "http://bad/path", 1), et.cookie, 400)
			mu.Lock()
			if calls != 2 {
				t.Error("invalid request reached NPM")
			}
			mu.Unlock()
			failed := run("POST", path, input, et.cookie, 502)
			if !strings.Contains(failed, `"certificate_id":"7"`) {
				t.Fatal("certificate ID missing on partial failure")
			}
			retry := strings.Replace(input, "reject", "web-app-1", 1)
			retry = strings.Replace(retry, "{", `{"certificate_id":7,`, 1)
			run("POST", path, retry, et.cookie, 201)
			run("POST", path, retry, et.cookie, 409)
			if !strings.Contains(run("GET", path, "", et.cookie, 200), `"certificate_status":"valid"`) {
				t.Fatal("missing certificate status")
			}
			if !remote {
				other := fmt.Sprintf("/api/v1/environments/%d/stacks/web/exposures", et.ids["broken"])
				if run("GET", other, "", et.cookie, 200) != "[]" {
					t.Fatal("cross-environment result")
				}
			}
			mu.Lock()
			if issued != 1 {
				t.Error("issued twice")
			}
			host["domain_names"] = []string{"changed.example.org"}
			expired = true
			mu.Unlock()
			live := run("GET", path, "", et.cookie, 200)
			if !strings.Contains(live, "changed.example.org") || !strings.Contains(live, `"certificate_status":"expired"`) {
				t.Fatal("stale NPM state")
			}
			mu.Lock()
			host = nil
			mu.Unlock()
			if run("GET", path, "", et.cookie, 200) != "[]" {
				t.Fatal("deleted host still present")
			}
			// A new connection cannot inherit links from a different NPM instance.
			run("POST", path, strings.Replace(input, "reject", "192.0.2.1", 1), et.cookie, 201)
			otherServer := httptest.NewServer(server.Config.Handler)
			defer otherServer.Close()
			run("PUT", base+"/npm", fmt.Sprintf(`{"url":%q,"identity":"bot@example.org","password":"test"}`, otherServer.URL), et.cookie, 200)
			if run("GET", path, "", et.cookie, 200) != "[]" {
				t.Fatal("link survived NPM destination change")
			}

		})
	}
}
