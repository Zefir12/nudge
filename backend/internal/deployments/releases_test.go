package deployments

import (
	"context"
	"testing"
)

func TestReleaseIsolation(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	ctx := t.Context()
	plan := []Planned{{Target: Target{ID: "default", Name: "default", Environment: dt.env, Stack: "web"}}, {Target: Target{ID: "worker", Name: "agent", Environment: dt.env, Stack: "agent"}}}
	started := make(chan string, 2)
	unblock := make(chan struct{})
	defer func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
	}()
	deploy := func(_ context.Context, d Deployment, _ Run, report Report) Outcome {
		started <- d.Stack
		report(Progress{Step: StepPulling})
		<-unblock
		if d.Stack == "agent" {
			return Outcome{Status: StatusFailed, Error: "offline"}
		}
		return Outcome{Status: StatusSucceeded}
	}
	id, err := dt.s.StartRelease(ctx, d, Request{ActorKind: ActorUser, ActorName: "alice"}, "abc", plan, deploy)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if _, err := dt.s.Release(ctx, d.ID, id, []string{"default"}); err == nil {
		t.Fatal("partial access")
	}
	close(unblock)
	dt.s.scheduler.wg.Wait()
	r, err := dt.s.Release(ctx, d.ID, id, nil)
	if err != nil || r.Status != StatusFailed || r.Tasks[0].Status != StatusSucceeded || r.Tasks[1].Message != "offline" {
		t.Fatal(r, err)
	}
	if _, err := dt.s.db.ExecContext(ctx, "UPDATE release_tasks SET status='running' WHERE position=1"); err != nil {
		t.Fatal(err)
	}
	if err := dt.s.FailStale(ctx); err != nil {
		t.Fatal(err)
	}
	r, err = dt.s.Release(ctx, d.ID, id, nil)
	if err != nil || r.Status != StatusFailed || r.Tasks[0].Status != StatusSucceeded {
		t.Fatal(r, err)
	}
}

func TestCanaryFailure(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	cfg := Configuration{Default: Target{ID: "default", Name: "default", Stack: "web", Environment: dt.env}, Targets: []Target{{Name: "worker", ID: "one", Stack: "worker", Environment: dt.env}}}
	req := ReleaseRequest{Selection: Selection{All: true}, Schedule: Schedule{Canary: true}}
	plan, err := cfg.Plan(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := dt.s.StartRelease(t.Context(), d, Request{ActorName: "alice", ActorKind: ActorUser}, "", plan, func(_ context.Context, d Deployment, _ Run, _ Report) Outcome {
		if d.Stack != "web" {
			t.Error("dependent target ran after failed canary")
		}
		return Outcome{Status: StatusFailed}
	})
	if err != nil {
		t.Fatal(err)
	}
	dt.s.scheduler.wg.Wait()
	r, err := dt.s.Release(t.Context(), d.ID, id, nil)
	if err != nil || r.Tasks[1].Message != "dependency failed" {
		t.Fatal(r, err)
	}
	req.After = map[string][]string{"default": {"worker"}}
	if _, err := cfg.Plan(req, nil); err == nil {
		t.Fatal("cycle accepted")
	}
	req.All = false
	req.Targets = []string{"default"}
	if _, err := cfg.Plan(req, nil); err == nil {
		t.Fatal("dependency implicitly selected")
	}
}

func TestCancelPausedRelease(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	started := make(chan struct{})
	unblock := make(chan struct{})
	plan := []Planned{{Target: Target{Name: "default", Stack: "web", Environment: dt.env}}, {Target: Target{Name: "agent", Stack: "worker", Environment: dt.env}, After: []string{"default"}}}
	id, err := dt.s.StartRelease(t.Context(), d, Request{ActorKind: ActorUser, ActorName: "alice"}, "", plan, func(_ context.Context, d Deployment, _ Run, _ Report) Outcome {
		if d.Stack != "web" {
			t.Error("cancelled target started")
			return Outcome{Status: StatusFailed}
		}
		close(started)
		<-unblock
		return Outcome{Status: StatusSucceeded}
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := dt.s.PauseRelease(t.Context(), d.ID, id, true); err != nil {
		t.Error(err)
	}
	if err := dt.s.CancelPending(t.Context(), d.ID, id); err != nil {
		t.Error(err)
	}
	close(unblock)
	dt.s.scheduler.wg.Wait()
	r, err := dt.s.Release(t.Context(), d.ID, id, nil)
	if err != nil || r.Tasks[0].Status != StatusSucceeded || r.Tasks[1].Status != StatusFailed {
		t.Fatal(r, err)
	}
}
