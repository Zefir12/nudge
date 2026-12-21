package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

type exchange struct {
	request, state, snapshot string
}

// Each server authenticates independently. Both use httptest's TLS certificate.
func scripted(t *testing.T, script []exchange) *Controller {
	t.Helper()
	var count atomic.Int32
	start := func(id string) *httptest.Server {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var m message
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer key-"+id ||
				json.NewDecoder(r.Body).Decode(&m) != nil || m.Release != id || m.Source != "blue" ||
				m.Target != "green" || m.Deployment != 2 || m.ID != 1 || r.URL.Path != path+m.Action {
				t.Error("invalid lifecycle request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			i := int(count.Add(1)) - 1
			got := strings.TrimSpace(id + " " + m.Action + " " + m.Snapshot)
			if i >= len(script) || script[i].request != got {
				t.Errorf("unexpected request %d: %s", i, got)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			x := script[i]
			switch x.state {
			case "lost":
				http.Error(w, "private diagnostic", http.StatusBadGateway)
				return
			case "redirect":
				http.Redirect(w, r, "/wrong", http.StatusTemporaryRedirect)
				return
			case "oversized":
				m.State = "passive"
				m.Snapshot = strings.Repeat("x", maxReply)
			case "stale":
				m.ID++
				m.State = "passive"
			default:
				m.State, m.Snapshot = x.state, x.snapshot
			}
			_ = json.NewEncoder(w).Encode(m)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	blue, green := start("blue"), start("green")
	t.Cleanup(func() {
		if got := int(count.Load()); got != len(script) {
			t.Errorf("got %d calls, want %d", got, len(script))
		}
	})
	step, err := newController(2, Release{"blue", blue.URL, "key-blue"}, Release{"green", green.URL, "key-green"}, time.Minute, blue.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return step
}

func TestLifecycleRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, err = st.DB().ExecContext(ctx, `INSERT INTO environments(id,name,kind,created_at) VALUES (1,'one','local',0);
		INSERT INTO deployments(id,name,environment_id,stack,created_at,updated_at) VALUES (2,'game',1,'game',0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	app := scripted(t, []exchange{
		{"green prepare", "passive", ""},
		{"blue prepare", "prepared", ""},
		{"blue freeze", "frozen", "s1"},
		{"blue status", "frozen", "s1"},
		{"blue transfer s1", "transferred", "s1"},
		{"blue status", "frozen", "s1"},
		{"green verify s1", "verified", "s1"},
		{"blue status", "frozen", "s1"},
		{"green status", "verified", "s1"},
		{"green activate s1", "lost", ""},
		{"blue status", "frozen", "s1"},
		{"green status", "active", "s1"},
	})
	var switches int
	step := func(ctx context.Context, h deployments.Handoff) error {
		if h.Phase == "switch" {
			switches++
			return nil
		}
		return app.Step(ctx, h)
	}
	d := deployments.New(deployments.Options{DB: st.DB()})
	h, err := d.StartHandoff(ctx, 2, "blue", "green", step)
	d.Close()
	if !errors.Is(err, errReply) || h.Phase != "activate" || strings.Contains(err.Error(), "private") {
		t.Fatalf("lost response: %+v %v", h, err)
	}
	next := deployments.New(deployments.Options{DB: st.DB()})
	defer next.Close()
	h, err = next.ResumeHandoff(ctx, 2, h.ID, step)
	if err != nil || h.Phase != "active" || switches != 1 {
		t.Fatalf("resume: %+v %v switches %d", h, err, switches)
	}
}

func TestLifecycleChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		phase string
		calls []exchange
		ok    bool
	}{
		{"prepare", []exchange{{"green prepare", "redirect", ""}}, false},
		{"prepare", []exchange{{"green prepare", "oversized", ""}}, false},
		{"prepare", []exchange{{"green prepare", "stale", ""}}, false},
		{"prepare", []exchange{{"green prepare", "active", ""}}, false},
		{"freeze", []exchange{{"blue freeze", "frozen", ""}}, false},
		{"transfer", []exchange{{"blue status", "active", "s1"}}, false},
		{"verify", []exchange{{"blue status", "frozen", "s1"}, {"green verify s1", "verified", "s2"}}, false},
		{"activate", []exchange{{"blue status", "frozen", "s1"}, {"green status", "active", "s2"}}, false},
		{"activate", []exchange{{"blue status", "frozen", "s1"}, {"green status", "verified", "s1"}, {"green activate s1", "active", "s1"}}, true},
		{"abort", []exchange{{"green abort", "active", ""}}, false},
		{"abort", []exchange{{"green abort", "discarded", ""}, {"blue abort", "active", ""}}, true},
		{"switch", nil, false},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			step := scripted(t, tc.calls)
			err := step.Step(t.Context(), deployments.Handoff{ID: 1, Deployment: 2, Source: "blue", Target: "green", Phase: tc.phase})
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result %v", err)
			}
		})
	}
}

func TestLifecycleConfiguration(t *testing.T) {
	t.Parallel()
	blue := Release{"blue", "https://blue", "source-key"}
	green := Release{"green", "https://green", "target-key"}
	for i, origin := range []string{"http://green", "https://BLUE", "https://user@green", "https://green/path", "https://green?query", ""} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			bad := green
			bad.Origin = origin
			if _, err := New(2, blue, bad, time.Second); err == nil {
				t.Fatal("accepted invalid origin")
			}
		})
	}
	step, err := New(2, blue, green, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := step(t.Context(), deployments.Handoff{ID: 1, Deployment: 2, Source: "blue", Target: "wrong", Phase: "prepare"}); err == nil {
		t.Fatal("accepted wrong release")
	}
}
