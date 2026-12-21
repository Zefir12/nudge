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
