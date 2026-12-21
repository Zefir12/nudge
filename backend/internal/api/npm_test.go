package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker/dockertest"
)

func TestNPMConnection(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/":
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
		case "/api/tokens":
			var in struct{ Identity, Secret string }
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil || in.Identity != "bot@example.org" || in.Secret != "sensitive" {
				http.Error(w, "sensitive upstream message", http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"token":"private-jwt","expires":"2099-01-01T00:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	et := newEnvTest(t, map[string]*dockertest.Fake{"local": {}, "down": {}})
	user := addUser(t, et.h, et.cookie, "bob", auth.RoleUser)
	base := fmt.Sprintf("/api/v1/environments/%d/npm", et.ids["local"])
	other := fmt.Sprintf("/api/v1/environments/%d/npm", et.ids["down"])
	saved := fmt.Sprintf(`{"url":%q,"identity":"bot@example.org"}`, srv.URL)
	full := strings.TrimSuffix(saved, "}") + `,"password":"sensitive"}`
	check := func(method, path, body string, cookie *http.Cookie, status int) string {
		t.Helper()
		rec := do(t, et.h, request{method: method, path: path, body: body, cookie: cookie})
		got := rec.Body.String()
		if strings.Contains(got, "sensitive") || strings.Contains(got, "private-jwt") || strings.Contains(got, "password\":") {
			t.Fatal("credential leak")
		}
		if rec.Code != status {
			t.Fatalf("%s %s: %d want %d (%s)", method, path, rec.Code, status, got)
		}
		return strings.TrimSpace(got)
	}
	check("PUT", base, full, nil, 401)
	check("PUT", base, full, user, 403)
	check("POST", base+"/test", full, user, 403)
	check("GET", base, "", user, 403)
	check("PUT", base, strings.Replace(full, srv.URL, "https://user:pass@host", 1), et.cookie, 400)
	if calls.Load() != 0 {
		t.Fatal("unauthorized or invalid request reached NPM")
	}
	check("POST", base+"/test", full, et.cookie, 200)
	check("POST", base+"/test", saved, et.cookie, 400)
	check("PUT", base, full, et.cookie, 200)
	if check("GET", base, "", et.cookie, 200) != saved {
		t.Fatal("unexpected saved settings")
	}
	check("POST", base+"/test", saved, et.cookie, 200)
	check("POST", other+"/test", saved, et.cookie, 400)
	check("PUT", base, strings.Replace(saved, "bot@", "other@", 1), et.cookie, 400)
	check("PUT", base, strings.Replace(saved, srv.URL, "https://other.invalid", 1), et.cookie, 400)
	check("PUT", base, strings.Replace(full, "sensitive", "bad", 1), et.cookie, 502)
	check("POST", base+"/test", saved, et.cookie, 200)
}
