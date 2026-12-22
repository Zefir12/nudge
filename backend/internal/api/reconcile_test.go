package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestReleaseRollbackPreview(t *testing.T) {
	t.Parallel()
	st := newDeploymentTest(t)
	post := func(path, body string) (int, string) {
		rec := do(t, st.h, request{method: http.MethodPost, path: "/api/v1/deployments/shop/" + path, body: body, cookie: st.cookie})
		return rec.Code, rec.Body.String()
	}
	image := "registry/api@sha256:" + strings.Repeat("a", 64)
	code, body := post("releases?stream=1", fmt.Sprintf(`{"targets":["default"],"variables":{"default":{"API_IMAGE":%q}}}`, image))
	if code != 200 || !strings.Contains(body, `"status":"succeeded"`) {
		t.Fatal(code, body)
	}
	const rollback = `{"targets":["default"],"promotion":{"deployment":"shop","release":1,"acknowledge_rollback":%t,"images":[{"from":"default","to":"default","variable":"API_IMAGE","set":"API_IMAGE"}]}}`
	if code, _ := post("preview", fmt.Sprintf(rollback, false)); code != 400 {
		t.Fatal(code)
	}
	if code, body := post("preview", fmt.Sprintf(rollback, true)); code != 200 || !strings.Contains(body, image) {
		t.Fatal(code, body)
	}
	if code, _ := post("preview", `{"targets":["default"],"revision":99}`); code != 400 {
		t.Fatal(code)
	}
}
