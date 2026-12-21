package api

import (
	"net/http"
	"strings"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/auth"
	"git.zefirlabs.net/zefir/nudge/backend/internal/rollouts"
	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

func TestRolloutAdmin(t *testing.T) {
	t.Parallel()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	rs := rollouts.New(db.DB(), box)
	defer rs.Close()
	st := newDeploymentTest(t, func(o *Options) { o.Rollouts = rs })
	user := addUser(t, st.h, st.cookie, "member", auth.RoleUser)
	const path = "/api/v1/deployments/shop/rollout"
	for _, method := range []string{"GET", "POST", "PATCH"} {
		rec := do(t, st.h, request{method: method, path: path, cookie: user, body: "{}"})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s user: %d", method, rec.Code)
		}
	}
	rec := do(t, st.h, request{method: "GET", path: path, cookie: st.cookie})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"phase":"idle"`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, st.h, request{method: "PATCH", path: path, cookie: st.cookie, body: "{}"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing deadline: %d", rec.Code)
	}
}
