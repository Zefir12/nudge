package npm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

type routeServer struct {
	mu     sync.Mutex
	host   Host
	writes int
	ignore bool
}

func (srv *routeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	switch r.URL.Path {
	case "/api/":
		fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
	case "/api/tokens":
		fmt.Fprint(w, `{"token":"temporary","expires":"2099-01-01T00:00:00Z"}`)
	case "/api/nginx/proxy-hosts/7":
		if r.Method == http.MethodPut {
			var in HostInput
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				http.Error(w, "bad input", http.StatusBadRequest)
				return
			}
			srv.writes++
			if !srv.ignore {
				srv.host.HostInput = in
			}
		}
		_ = json.NewEncoder(w).Encode(srv.host)
	default:
		http.NotFound(w, r)
	}
}

func routeFixture(t *testing.T) (*Service, HandoffRoute, *routeServer) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_, err = st.DB().ExecContext(ctx, `INSERT INTO environments(id,name,kind,created_at) VALUES (1,'one','local',0);
		INSERT INTO deployments(id,name,environment_id,stack,created_at,updated_at) VALUES (3,'game',1,'game',0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	host := Host{ID: 7, Enabled: true, HostInput: HostInput{
		Target: Target{Scheme: "http", Host: "blue", Port: 8080}, Domains: []string{"game.example.org"},
		CertificateID: 5, AccessID: 9, Websocket: true, SSL: true, HSTS: true, Locations: []Location{},
	}}
	online := true
	host.Meta.Online = &online
	fake := &routeServer{host: host}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	s := New(st.DB(), box)
	in := Input{Settings: Settings{URL: srv.URL, Identity: "test@example.org"}, Password: "test-only"}
	cfg, err := s.Connect(ctx, 1, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO stack_proxy_hosts VALUES (1,'game','app',7)`); err != nil {
		t.Fatal(err)
	}
	return s, HandoffRoute{Environment: 1, Deployment: 3, Connection: cfg, Stack: "game", Service: "app",
		Source: "release-1", Candidate: "nudge-release-0123456789abcdef0123456789abcdef", Original: host}, fake
}

func TestRouteRecovery(t *testing.T) {
	t.Parallel()
	s, r, fake := routeFixture(t)
	var calls []string
	step, err := s.WithRoute(r, func(_ context.Context, h deployments.Handoff) error {
		calls = append(calls, h.Phase)
		return nil
	}, func(_ context.Context, release string) error {
		calls = append(calls, "probe "+release)
		if release == r.Candidate {
			return errors.New("wrong release")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	d := deployments.New(deployments.Options{DB: s.db})
	defer d.Close()
	h, err := d.StartHandoff(t.Context(), r.Deployment, r.Source, r.Candidate, step)
	want := []string{"prepare", "freeze", "transfer", "verify", "probe " + r.Candidate, "probe " + r.Source, "abort"}
	if err == nil || h.Phase != "aborted" || !slices.Equal(calls, want) {
		t.Fatalf("handoff %+v calls %v: %v", h, calls, err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.writes != 2 || !reflect.DeepEqual(fake.host, r.Original) {
		t.Fatalf("restore failed %+v writes %d", fake.host, fake.writes)
	}
}

func TestRouteReplay(t *testing.T) {
	t.Parallel()
	s, r, fake := routeFixture(t)
	probes := 0
	step, err := s.WithRoute(r, func(context.Context, deployments.Handoff) error { return nil },
		func(context.Context, string) error { probes++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	h := deployments.Handoff{Deployment: r.Deployment, Source: r.Source, Target: r.Candidate, Phase: "switch"}
	for range 2 {
		if err := step(t.Context(), h); err != nil {
			t.Fatal(err)
		}
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	want := r.Original
	want.Host = r.Candidate
	if fake.writes != 1 || probes != 2 || !reflect.DeepEqual(fake.host, want) {
		t.Fatalf("unexpected switch %+v writes %d probes %d", fake.host, fake.writes, probes)
	}
}

func TestRouteDrift(t *testing.T) {
	t.Parallel()
	s, r, fake := routeFixture(t)
	ctx := t.Context()
	for _, change := range []string{"deployment", "link", "identity", "host", "disabled", "domain", "policy", "upstream", "offline", "ignored"} {
		t.Run(change, func(t *testing.T) {
			plan := r
			fake.mu.Lock()
			fake.host = r.Original
			switch change {
			case "deployment":
				plan.Deployment++
			case "link":
				plan.Service = "other"
			case "identity":
				plan.Connection.Identity = "other"
			case "host":
				fake.host.ID++
			case "disabled":
				fake.host.Enabled = false
			case "domain":
				fake.host.Domains = []string{"other.example.org"}
			case "policy":
				fake.host.AccessID++
			case "upstream":
				fake.host.Host = "other"
			case "offline":
				fake.host.Meta.Online = nil
			case "ignored":
				fake.ignore = true
			}
			fake.writes = 0
			fake.mu.Unlock()
			step, err := s.WithRoute(plan, func(context.Context, deployments.Handoff) error { return nil },
				func(context.Context, string) error { t.Fatal("unexpected probe"); return nil })
			if err != nil {
				t.Fatal(err)
			}
			h := deployments.Handoff{Deployment: r.Deployment, Source: r.Source, Target: r.Candidate, Phase: "switch"}
			if err := step(ctx, h); !errors.Is(err, ErrConflict) {
				t.Fatalf("unexpected error %v", err)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if (change == "ignored" && fake.writes != 1) || (change != "ignored" && fake.writes != 0) {
				t.Fatalf("unexpected writes %d", fake.writes)
			}
		})
	}
}

func TestRouteRestoreMustBeConfirmed(t *testing.T) {
	t.Parallel()
	s, r, _ := routeFixture(t)
	ctx := t.Context()
	var aborted, recovered bool
	step, err := s.WithRoute(r, func(_ context.Context, h deployments.Handoff) error {
		if h.Phase == "abort" {
			aborted = true
		}
		return nil
	}, func(_ context.Context, release string) error {
		if release == r.Source && recovered {
			return nil
		}
		return ErrConnection
	})
	if err != nil {
		t.Fatal(err)
	}
	d := deployments.New(deployments.Options{DB: s.db})
	defer d.Close()
	h, err := d.StartHandoff(ctx, r.Deployment, r.Source, r.Candidate, step)
	if !errors.Is(err, ErrConnection) || h.Phase != "restore" || aborted {
		t.Fatalf("unconfirmed restore %+v abort %v: %v", h, aborted, err)
	}
	recovered = true
	h, err = d.ResumeHandoff(ctx, r.Deployment, h.ID, step)
	if err != nil || h.Phase != "aborted" || !aborted {
		t.Fatalf("confirmed restore %+v abort %v: %v", h, aborted, err)
	}
}

func TestUnsupportedRoute(t *testing.T) {
	t.Parallel()
	s, r, _ := routeFixture(t)
	for _, change := range []func(*HandoffRoute){
		func(p *HandoffRoute) { p.Original.Advanced = "custom" },
		func(p *HandoffRoute) { p.Original.Cache = true },
		func(p *HandoffRoute) { p.Original.Locations = []Location{{Path: "/ws"}} },
		func(p *HandoffRoute) { p.Candidate = "other.example.org" },
	} {
		plan := r
		change(&plan)
		_, err := s.WithRoute(plan, func(context.Context, deployments.Handoff) error { return nil },
			func(context.Context, string) error { return nil })
		if !errors.Is(err, ErrInvalidHost) {
			t.Fatalf("unexpected result %v", err)
		}
	}
}

func TestConfirmRouteNeverWrites(t *testing.T) {
	t.Parallel()
	s, r, fake := routeFixture(t)
	if err := s.ConfirmRoute(t.Context(), r); !errors.Is(err, ErrConflict) {
		t.Fatalf("accepted old route: %v", err)
	}
	fake.mu.Lock()
	fake.host.Host = r.Candidate
	fake.mu.Unlock()
	if err := s.ConfirmRoute(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.writes != 0 {
		t.Fatalf("wrote %d times", fake.writes)
	}
}
