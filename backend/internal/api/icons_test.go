package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/icons"
)

const testSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/></svg>`

func TestStackIcon(t *testing.T) {
	t.Parallel()
	st := newDeploymentTest(t)
	base := fmt.Sprintf("/api/v1/environments/%d/stacks", st.ids["local"])
	call := func(method, path, body string, headers map[string]string) (int, string, http.Header) {
		t.Helper()
		rec := do(t, st.h, request{method: method, path: base + path, body: body, cookie: st.cookie, headers: headers})
		return rec.Code, rec.Body.String(), rec.Header()
	}
	if c, out, _ := call("GET", "/web/icon", "", nil); c != http.StatusNotFound {
		t.Fatalf("icon before set = %d %s", c, out)
	}
	if _, out, _ := call("GET", "", "", nil); !strings.Contains(out, `"icon":""`) {
		t.Fatalf("list before set = %s", out)
	}
	for _, tt := range []struct {
		name, path, body string
		code             int
		want             string
	}{
		{name: "unknown stack", path: "/nope/icon", body: testSVG, code: 404},
		{name: "not an image", path: "/web/icon", body: "hello", code: 400, want: "PNG or an SVG"},
		{name: "script", path: "/web/icon", body: `<svg><script>alert(1)</script></svg>`, code: 400, want: "may not contain"},
		{name: "too large", path: "/web/icon", body: strings.Repeat(" ", icons.MaxSize+1), code: 413},
	} {
		if c, out, _ := call("PUT", tt.path, tt.body, nil); c != tt.code || !strings.Contains(out, tt.want) {
			t.Errorf("%s: PUT = %d %s, want %d %q", tt.name, c, out, tt.code, tt.want)
		}
	}
	c, out, _ := call("PUT", "/web/icon", testSVG, map[string]string{"Content-Type": "image/png"})
	if c != http.StatusOK {
		t.Fatalf("set icon = %d %s", c, out)
	}
	var set struct{ Icon string }
	if err := json.Unmarshal([]byte(out), &set); err != nil || set.Icon == "" {
		t.Fatalf("set icon answer = %s", out)
	}
	// The type comes from the bytes, not the request's Content-Type.
	c, out, h := call("GET", "/web/icon", "", nil)
	if c != http.StatusOK || out != testSVG || h.Get("Content-Type") != icons.SVG || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("icon = %d %s %v", c, out, h)
	}
	if c, _, _ := call("GET", "/web/icon", "", map[string]string{"If-None-Match": h.Get("ETag")}); c != http.StatusNotModified {
		t.Fatalf("icon with its ETag = %d, want 304", c)
	}
	for _, path := range []string{"", "/web"} {
		if _, out, _ := call("GET", path, "", nil); !strings.Contains(out, fmt.Sprintf(`"icon":%q`, set.Icon)) {
			t.Fatalf("GET %q = %s, want the icon hash", path, out)
		}
	}
	if c, out, _ := call("DELETE", "/web/icon", "", nil); c != http.StatusNoContent {
		t.Fatalf("remove icon = %d %s", c, out)
	}
	if c, _, _ := call("GET", "/web/icon", "", nil); c != http.StatusNotFound {
		t.Fatalf("icon after remove = %d", c)
	}

	// A removed stack's icon goes with it, and a new stack of its name starts without one.
	if c, out, _ := call("PUT", "/other2/icon", testSVG, nil); c != http.StatusNotFound {
		t.Fatalf("icon of a stack not created yet = %d %s", c, out)
	}
	if c, out := st.do(t, "POST", "local", "", `{"name":"spare","compose":"services:\n  x:\n    image: x\n"}`); c != http.StatusCreated {
		t.Fatalf("create spare = %d %s", c, out)
	}
	if c, out, _ := call("PUT", "/spare/icon", testSVG, nil); c != http.StatusOK {
		t.Fatalf("set spare icon = %d %s", c, out)
	}
	if c, out := st.do(t, "DELETE", "local", "/spare", ""); c != http.StatusNoContent {
		t.Fatalf("remove spare = %d %s", c, out)
	}
	if c, out := st.do(t, "POST", "local", "", `{"name":"spare","compose":"services:\n  x:\n    image: x\n"}`); c != http.StatusCreated {
		t.Fatalf("create spare again = %d %s", c, out)
	}
	if c, _, _ := call("GET", "/spare/icon", "", nil); c != http.StatusNotFound {
		t.Fatalf("new spare's icon = %d, want 404", c)
	}
}

func TestDeploymentIcon(t *testing.T) {
	t.Parallel()
	st := newDeploymentTest(t)
	bob := addUser(t, st.h, st.cookie, "bob", auth.RoleUser)
	carol := addUser(t, st.h, st.cookie, "carol", auth.RoleUser)
	for _, m := range []string{`{"username":"bob","role":"viewer"}`, `{"username":"carol","role":"maintainer"}`} {
		if rec := do(t, st.h, request{method: "POST", path: "/api/v1/deployments/shop/members", cookie: st.cookie, body: m}); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("add member = %d %s", rec.Code, rec.Body)
		}
	}
	dave := addUser(t, st.h, st.cookie, "dave", auth.RoleUser)
	tests := []struct {
		name   string
		method string
		cookie *http.Cookie
		body   string
		code   int
	}{
		{name: "none yet", method: "GET", cookie: bob, code: 404},
		{name: "viewer can't set", method: "PUT", cookie: bob, body: testSVG, code: 403},
		{name: "outsider can't see", method: "PUT", cookie: dave, body: testSVG, code: 404},
		{name: "maintainer sets", method: "PUT", cookie: carol, body: testSVG, code: 200},
		{name: "viewer sees", method: "GET", cookie: bob, code: 200},
		{name: "outsider can't get", method: "GET", cookie: dave, code: 404},
		{name: "viewer can't remove", method: "DELETE", cookie: bob, code: 403},
		{name: "admin removes", method: "DELETE", cookie: st.cookie, code: 204},
		{name: "gone", method: "GET", cookie: bob, code: 404},
		{name: "admin sets", method: "PUT", cookie: st.cookie, body: testSVG, code: 200},
	}
	for _, tt := range tests {
		rec := do(t, st.h, request{method: tt.method, path: "/api/v1/deployments/shop/icon", cookie: tt.cookie, body: tt.body})
		if rec.Code != tt.code {
			t.Errorf("%s: %s = %d %s, want %d", tt.name, tt.method, rec.Code, rec.Body, tt.code)
		}
	}
	for _, path := range []string{"/api/v1/deployments", "/api/v1/deployments/shop"} {
		rec := do(t, st.h, request{method: "GET", path: path, cookie: bob})
		if !strings.Contains(rec.Body.String(), `"icon":"`) || strings.Contains(rec.Body.String(), `"icon":""`) {
			t.Errorf("GET %s = %s, want the icon hash", path, rec.Body)
		}
	}

	// Members see the stack's icon through the deployment; the stack's own route is for admins.
	stackIcon := fmt.Sprintf("/api/v1/environments/%d/stacks/web/icon", st.ids["local"])
	if rec := do(t, st.h, request{method: "GET", path: "/api/v1/deployments/shop/stack-icon", cookie: bob}); rec.Code != http.StatusNotFound {
		t.Fatalf("stack icon before set = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, st.h, request{method: "PUT", path: stackIcon, cookie: st.cookie, body: testSVG}); rec.Code != http.StatusOK {
		t.Fatalf("set stack icon = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, st.h, request{method: "GET", path: stackIcon, cookie: bob}); rec.Code != http.StatusForbidden {
		t.Fatalf("stack icon route for a user = %d, want 403", rec.Code)
	}
	for _, tt := range []struct {
		name   string
		cookie *http.Cookie
		code   int
	}{
		{name: "viewer", cookie: bob, code: 200},
		{name: "outsider", cookie: dave, code: 404},
	} {
		if rec := do(t, st.h, request{method: "GET", path: "/api/v1/deployments/shop/stack-icon", cookie: tt.cookie}); rec.Code != tt.code {
			t.Errorf("%s: stack-icon = %d, want %d", tt.name, rec.Code, tt.code)
		}
	}
	rec := do(t, st.h, request{method: "GET", path: "/api/v1/deployments", cookie: bob})
	if strings.Contains(rec.Body.String(), `"stack_icon":""`) || !strings.Contains(rec.Body.String(), `"stack_icon":"`) {
		t.Errorf("list = %s, want the stack's icon hash", rec.Body)
	}
}
