package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

func TestReleaseRetryConflict(t *testing.T) {
	t.Parallel()
	st := newDeploymentTest(t)
	st.runner.code = 1
	const base = "/api/v1/deployments/shop/releases"
	call := func(method, path, body string, want int) []byte {
		rec := do(t, st.h, request{method: method, path: base + path, body: body, cookie: st.cookie})
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	call("POST", "", `{"targets":["default"]}`, http.StatusAccepted)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		var rel deployments.Release
		if err := json.Unmarshal(call("GET", "/1", "", http.StatusOK), &rel); err != nil {
			t.Fatal(err)
		}
		if rel.Status == deployments.StatusFailed {
			break
		}
		if rel.Status.Finished() {
			t.Fatal(rel.Status)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	call("DELETE", "/1", "", http.StatusConflict)
	call("POST", "/1/retry", "", http.StatusAccepted)
	call("POST", "/1/retry", "", http.StatusConflict)
}
