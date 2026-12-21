package notify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/environments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
)

func TestCertificateDelivery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, clock := newTestService(t)
	envs := environments.New(environments.Options{DB: s.db})
	defer envs.Close()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO environments(id,name,kind,created_at) VALUES(1,'local','local',0)"); err != nil {
		t.Fatal(err)
	}
	expiry := start.Add(15 * 24 * time.Hour).Format(time.DateTime)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/":
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
		case "/api/tokens":
			fmt.Fprint(w, `{"token":"private","expires":"2099-01-01T00:00:00Z"}`)
		case "/api/nginx/certificates":
			fmt.Fprintf(w, `[{"id":42,"expires_on":%q,"nice_name":"private","meta":{"certificate_key":"private"}}]`, expiry)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	svc := npm.New(s.db, s.box)
	if _, err := svc.Connect(ctx, 1, npm.Input{Settings: npm.Settings{URL: fake.URL, Identity: "test@example.org"}, Password: "private"}, true); err != nil {
		t.Fatal(err)
	}
	h := newHook(t, http.StatusOK)
	if _, err := s.Create(ctx, Input{Name: "certificates", URL: ptr(h.URL), Enabled: ptr(true), Events: []string{EventCertificateExpiring, EventRenewalFailed}}); err != nil {
		t.Fatal(err)
	}
	check := func(days int, want int) {
		t.Helper()
		clock.advance(time.Duration(days) * 24 * time.Hour)
		s.checkCertificates(ctx, envs, svc)
		if len(s.queue) != want {
			t.Fatalf("queued %d want %d", len(s.queue), want)
		}
		if want > 0 {
			s.deliver(ctx, <-s.queue)
		}
	}
	check(0, 0)
	check(1, 1)
	check(0, 0)
	check(1, 1)
	s.RenewalFailed(ctx, environments.Environment{ID: 1, Name: "local"}, 42)
	if len(s.queue) != 1 {
		t.Fatal("missing failure event")
	}
	s.deliver(ctx, <-s.queue)
	_, messages := h.received()
	if len(messages) != 3 || messages[0].Event != EventCertificateExpiring || messages[2].Event != EventRenewalFailed {
		t.Fatal("unexpected events")
	}
	for _, m := range messages {
		body, err := json.Marshal(m)
		if err != nil || strings.Contains(string(body), "private") || m.Certificate == nil || m.Certificate.ID != 42 || m.Environment.ID != 1 {
			t.Fatal("invalid notification")
		}
	}
}
