package deployments

import (
	"context"
	"errors"
	"testing"
)

func TestReleaseAdmissionAndCancellation(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	ctx := t.Context()
	plan := []Planned{{Target: Target{ID: "default", Name: "default", Environment: d.Environment, Stack: d.Stack}}}
	first := make(chan struct{})
	unblock := make(chan struct{})
	defer func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
	}()
	start := func(n int) (int64, error) {
		return dt.s.StartRelease(ctx, d, Request{ActorKind: ActorUser, ActorName: "alice"}, "", plan, func(context.Context, Deployment, Run, Report) Outcome {
			if n == 0 {
				close(first)
				<-unblock
			} else {
				select {
				case <-unblock:
				default:
					t.Error("overlapping stack runs")
				}
				if n == 1 {
					t.Error("cancelled task executed")
				}
			}
			return Outcome{Status: StatusSucceeded}
		})
	}
	if _, err := start(0); err != nil {
		t.Fatal(err)
	}
	<-first
	var second int64
	for i := 1; i < 16; i++ {
		id, err := start(i)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			second = id
		}
	}
	if _, err := start(16); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
	if err := dt.s.CancelPending(ctx, d.ID, second); err != nil {
		t.Fatal(err)
	}
	close(unblock)
	dt.s.scheduler.wg.Wait()
	r, err := dt.s.Release(ctx, d.ID, second, nil)
	if err != nil || r.Tasks[0].Message != "cancelled before start" {
		t.Fatal(r, err)
	}
}

func TestConcurrentDelivery(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	plan := []Planned{{Target: Target{ID: "default", Name: "default", Stack: "web", Environment: d.Environment}}}
	ids := make(chan int64, 2)
	start := func() {
		id, err := dt.s.StartRelease(t.Context(), d, Request{ActorKind: ActorUser, ActorName: "alice", Delivery: "build"}, "", plan, func(context.Context, Deployment, Run, Report) Outcome { return Outcome{Status: StatusSucceeded} })
		if err != nil {
			t.Error(err)
		}
		ids <- id
	}
	go start()
	start()
	first, second := <-ids, <-ids
	if first == 0 || first != second {
		t.Fatal(first, second)
	}
	dt.s.scheduler.wg.Wait()
}
