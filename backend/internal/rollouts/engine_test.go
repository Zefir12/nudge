package rollouts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker/dockertest"
	"git.zefirlabs.net/zefir/nudge/backend/internal/lifecycle"
	"git.zefirlabs.net/zefir/nudge/backend/internal/npm"
	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

type fakeApp struct {
	activity *lifecycle.Activity
	active   bool
}

func (f *fakeApp) Step(context.Context, deployments.Handoff) error {
	return errors.New("unexpected transfer")
}
func (f *fakeApp) DrainStep(_ context.Context, h deployments.Handoff) error {
	if h.Phase == "activate" {
		f.active = true
	}
	return nil
}
func (f *fakeApp) Active(context.Context, deployments.Handoff) error {
	if !f.active {
		return ErrSource
	}
	return nil
}
func (f *fakeApp) Remaining(context.Context, deployments.Handoff) (*lifecycle.Activity, error) {
	if f.activity == nil {
		return nil, ErrSource
	}
	return f.activity, nil
}

func TestRollout(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.DB().ExecContext(ctx, `INSERT INTO environments(id,name,kind,created_at) VALUES (1,'one','local',0);
 INSERT INTO deployments(id,name,environment_id,stack,created_at,updated_at) VALUES(2,'shop',1,'game',0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	n := npm.New(db.DB(), box)
	var mu sync.Mutex
	online := true
	host := npm.Host{ID: 5, Enabled: true, HostInput: npm.HostInput{Target: npm.Target{Host: "blue", Scheme: "http", Port: 8080}, Domains: []string{"game.example.org"}}}
	host.Meta.Online = &online
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/":
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
		case "/api/tokens":
			fmt.Fprint(w, `{"token":"temporary","expires":"2099-01-01T00:00:00Z"}`)
		case "/api/nginx/proxy-hosts/5":
			if r.Method == http.MethodPut {
				if err := json.NewDecoder(r.Body).Decode(&host.HostInput); err != nil {
					t.Error(err)
				}
			}
			_ = json.NewEncoder(w).Encode(host)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, err = n.Connect(ctx, 1, npm.Input{Settings: npm.Settings{URL: srv.URL, Identity: "test@example.org"}, Password: "test"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx, "INSERT INTO stack_proxy_hosts VALUES (1,'game','app',5)"); err != nil {
		t.Fatal(err)
	}
	old := strings.Repeat("a", 64)
	docker := &dockertest.Fake{}
	docker.ContainerDetails = map[string]container.InspectResponse{old: {ID: old, State: &container.State{Running: true}, Config: &container.Config{Labels: map[string]string{stacks.ProjectLabel: "game", stacks.ServiceLabel: "app"}}}}
	deps := deployments.New(deployments.Options{DB: db.DB()})
	defer deps.Close()
	now := time.Unix(1000, 0)
	p := Platform{NPM: n, Deployments: deps, Docker: docker, Now: func() time.Time { return now },
		Probe: func(_ context.Context, _, release string) error {
			mu.Lock()
			defer mu.Unlock()
			if host.Host != release {
				return ErrSource
			}
			return nil
		},
		Container: func(_ context.Context, project, service string) (stacks.ReleaseContainer, error) {
			id := old
			if project != "game" {
				id = strings.Repeat("b", 64)
			}
			return stacks.ReleaseContainer{ID: id, Project: project, Service: service}, nil
		},
		Runner: stacks.NewLocal(stacks.LocalOptions{Dir: stacks.NewDir(t.TempDir()), Exec: func(_ context.Context, cmd stacks.Command) (int, error) {
			project := cmd.Args[1]
			_, err := fmt.Fprintf(cmd.Stdout, `{"name":"%s","services":{"app":{"image":"web","networks":{"default":null}}},"networks":{"default":{"name":"%s_default"}}}`, project, project)
			return 0, err
		}})}
	s := New(db.DB(), box)
	d := deployments.Deployment{ID: 2, Environment: 1, Stack: "game"}
	in := Input{Mode: "drain", Compose: "definition", Network: "npm", Service: "app", Domain: "game.example.org", HostID: 5, SourceID: "blue", SourceOrigin: "https://blue", TargetOrigin: "https://{release}", SourceToken: "private-old", TargetToken: "private-new", Wait: 30, Grace: 10}
	st, err := s.Start(ctx, p, d, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Start(ctx, p, d, in); !errors.Is(err, ErrBusy) {
		t.Fatal("duplicate start")
	}
	if !s.Protected(ctx, 1, "game") || !s.Protected(ctx, 1, st.Candidate) {
		t.Fatal("unlocked stack")
	}
	var blob []byte
	if err := db.DB().QueryRowContext(ctx, "SELECT plan FROM deployment_rollouts").Scan(&blob); err != nil || bytes.Contains(blob, []byte("private-")) {
		t.Fatal("unsealed plan")
	}
	if _, err = db.DB().ExecContext(ctx, "DELETE FROM deployments WHERE id=2"); err == nil {
		t.Fatal("deleted pending rollout")
	}
	app := &fakeApp{}
	advance := func(want string) {
		t.Helper()
		now = now.Add(5 * time.Second)
		s = New(db.DB(), box)
		j, err := s.Load(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.advance(ctx, p, j, app); err != nil {
			t.Fatal(err)
		}
		got, err := s.Load(ctx, 2)
		if err != nil || got.Status.Phase != want {
			t.Fatalf("want %s got %+v %v", want, got.Status, err)
		}
	}
	advance("handoff")
	advance("draining")
	advance("draining")
	zero := uint64(0)
	app.activity = &lifecycle.Activity{Sessions: &zero, Requests: &zero, WebSockets: &zero, Jobs: &zero}
	advance("draining")
	advance("draining")
	advance("retiring")
	app.activity = nil
	advance("draining")
	if _, err := s.Control(ctx, 2, "stale", 0, now); !errors.Is(err, ErrBusy) {
		t.Fatal("stale control accepted")
	}
	if _, err := s.Control(ctx, 2, st.Candidate, 0, now); err != nil {
		t.Fatal(err)
	}
	advance("retiring")
	app.active = false
	advance("retiring")
	if len(docker.Actions()) != 0 {
		t.Fatal("retired without activation")
	}
	app.active = true
	advance("complete")
	if len(docker.Actions()) != 2 {
		t.Fatal("missing cleanup")
	}
	j, err := s.Load(ctx, 2)
	if err != nil || j.Input.SourceToken != "" || j.CurrentProject != st.Candidate {
		t.Fatal("did not finalize")
	}
}
