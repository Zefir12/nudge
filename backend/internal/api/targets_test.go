package api

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

func TestTargetGuards(t *testing.T) {
	t.Parallel()
	st := newDeploymentTest(t)
	viewer := addUser(t, st.h, st.cookie, "viewer", auth.RoleUser)
	const base = "/api/v1/deployments/shop"
	rec := do(t, st.h, request{method: "POST", path: base + "/members", cookie: st.cookie, body: `{"username":"viewer","role":"viewer"}`})
	if rec.Code >= 300 {
		t.Fatal(rec.Code, rec.Body)
	}
	rec = do(t, st.h, request{method: "PUT", path: base + "/targets", cookie: viewer, body: `{"targets":[]}`})
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
	if code, _ := st.do(t, "DELETE", "local", "/web", ""); code != http.StatusConflict {
		t.Fatal(code)
	}
	agent := createAgentEnv(t, st.envTest, "nas")
	dir := stacks.NewDir(filepath.Join(st.dir, strconv.FormatInt(agent.ID, 10)))
	if err := dir.Create("agent", stacks.Files{Compose: "services: {}"}); err != nil {
		t.Fatal(err)
	}
	put := func(stack string) int {
		return do(t, st.h, request{method: "PUT", path: base + "/targets", cookie: st.cookie, body: fmt.Sprintf(`{"targets":[{"name":"agent","environment":%d,"stack":%q}]}`, agent.ID, stack)}).Code
	}
	if code := put("missing"); code != 400 {
		t.Fatal(code)
	}
	if code := put("agent"); code != 200 {
		t.Fatal(code)
	}
	rec = do(t, st.h, request{method: "DELETE", path: fmt.Sprintf("/api/v1/environments/%d", agent.ID), cookie: st.cookie})
	if rec.Code != http.StatusConflict {
		t.Errorf("delete bound environment = %d", rec.Code)
	}
	if _, err := dir.Read("agent"); err != nil {
		t.Fatal(err)
	}
}
