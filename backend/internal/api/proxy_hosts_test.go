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

func TestProxyHosts(t *testing.T) {
	t.Parallel()
	const upstream = "/api/nginx/proxy-hosts"
	const input = `{"domain_names":["one.test"],"forward_scheme":"http","forward_host":"app","forward_port":80,"access_list_id":2,"certificate_id":8,"ssl_forced":true,"hsts_enabled":true,"trust_forwarded_proto":true,"advanced_config":"add_header X-Test yes;","locations":[{"path":"/api","forward_scheme":"https","forward_host":"api","forward_port":8443,"forward_path":"/v1","access_list_id":2,"advanced_config":"proxy_buffering off;"}]}`
	var mu sync.Mutex
	var row map[string]any
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		switch r.URL.Path {
		case "/api/":
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
			return
		case "/api/tokens":
			fmt.Fprint(w, `{"token":"private-jwt","expires":"2099-01-01T00:00:00Z"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer private-jwt" {
			t.Error("missing NPM bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/nginx/certificates":
			fmt.Fprint(w, `[{"id":8,"nice_name":"test cert","meta":{"dns_provider_credentials":"private"}}]`)
		case "GET /api/nginx/access-lists":
			fmt.Fprint(w, `[{"id":2,"name":"staff","clients":[{"password":"private"}]}]`)
		case "GET " + upstream:
			if row == nil {
				fmt.Fprint(w, "[]")
				return
			}
			if err := json.NewEncoder(w).Encode([]any{row}); err != nil {
				t.Error(err)
			}
		case "POST " + upstream, "PUT " + upstream + "/4":
			var next map[string]any
			if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
				t.Error(err)
				return
			}
			if next["meta"] != nil || next["id"] != nil || next["enabled"] != nil {
				t.Error("read-only fields forwarded")
			}
			row = next
			row["id"] = 4
			row["enabled"] = true
			row["meta"] = map[string]any{"nginx_online": true, "nginx_err": "private"}
			row["certificate"] = map[string]any{"key": "private"}
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
			}
			if err := json.NewEncoder(w).Encode(row); err != nil {
				t.Error(err)
			}
		case "GET " + upstream + "/4":
			if err := json.NewEncoder(w).Encode(row); err != nil {
				t.Error(err)
			}
		case "DELETE " + upstream + "/4":
			row = nil
			fmt.Fprint(w, "true")
		case "POST " + upstream + "/4/enable", "POST " + upstream + "/4/disable":
			row["enabled"] = strings.HasSuffix(r.URL.Path, "/enable")
			fmt.Fprint(w, "true")
		case "GET " + upstream + "/9":
			http.Error(w, "private diagnostic", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected upstream %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	et := newEnvTest(t, map[string]*dockertest.Fake{"local": {}, "down": {}})
	user := addUser(t, et.h, et.cookie, "bob", auth.RoleUser)
	base := fmt.Sprintf("/api/v1/environments/%d/npm", et.ids["local"])
	path := base + "/proxy-hosts"
	check := func(method, url, body string, cookie *http.Cookie, status int) string {
		t.Helper()
		rec := do(t, et.h, request{method: method, path: url, body: body, cookie: cookie})
		got := strings.TrimSpace(rec.Body.String())
		if strings.Contains(got, "private") {
			t.Fatal("upstream data leaked")
		}
		if rec.Code != status {
			t.Fatalf("%s %s returned %d want %d: %s", method, url, rec.Code, status, got)
		}
		return got
	}
	check("PUT", base, fmt.Sprintf(`{"url":%q,"identity":"bot@example.org","password":"test"}`, srv.URL), et.cookie, 200)
	for _, op := range []struct{ method, suffix string }{{"GET", ""}, {"GET", "/choices"}, {"POST", ""}, {"GET", "/4"}, {"PUT", "/4"}, {"DELETE", "/4"}, {"POST", "/4/enable"}, {"POST", "/4/disable"}} {
		check(op.method, path+op.suffix, input, user, 403)
		check(op.method, path+op.suffix, input, nil, 401)
	}
	check("GET", fmt.Sprintf("/api/v1/environments/%d/npm/proxy-hosts", et.ids["down"]), "", et.cookie, 409)
	check("PUT", path+"/0", input, et.cookie, 400)
	check("POST", path, strings.Replace(input, `"certificate_id":8`, `"certificate_id":"new"`, 1), et.cookie, 400)
	check("POST", path, strings.Replace(input, `"forward_port":80`, `"forward_port":0`, 1), et.cookie, 400)
	mu.Lock()
	if calls != 2 {
		t.Error("invalid requests reached NPM")
	}
	mu.Unlock()
	choices := check("GET", path+"/choices", "", et.cookie, 200)
	if !strings.Contains(choices, "test cert") || !strings.Contains(choices, "staff") {
		t.Fatal("missing choices")
	}
	created := check("POST", path, input, et.cookie, 201)
	check("PUT", path+"/4", strings.Replace(created, "one.test", "two.test", 1), et.cookie, 200)
	got := check("GET", path+"/4", "", et.cookie, 200)
	for _, field := range []string{"two.test", `"certificate_id":8`, `"ssl_forced":true`, `"trust_forwarded_proto":true`, "add_header X-Test yes;", "proxy_buffering off;", `"forward_path":"/v1"`} {
		if !strings.Contains(got, field) {
			t.Errorf("missing %s after edit", field)
		}
	}
	mu.Lock()
	row["domain_names"] = []string{"outside.test"}
	mu.Unlock()
	for _, action := range []string{"disable", "enable"} {
		check("POST", path+"/4/"+action, "", et.cookie, 204)
		list := check("GET", path, "", et.cookie, 200)
		if !strings.Contains(list, "outside.test") || !strings.Contains(list, fmt.Sprintf(`"enabled":%t`, action == "enable")) {
			t.Fatal("stale host list")
		}
	}
	check("GET", path+"/9", "", et.cookie, 502)
	check("DELETE", path+"/4", "", et.cookie, 204)
	if check("GET", path, "", et.cookie, 200) != "[]" {
		t.Fatal("host not deleted")
	}
}
