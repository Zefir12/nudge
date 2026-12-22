package deployments

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPromoteImages(t *testing.T) {
	t.Parallel()
	digest := "registry/app@sha256:" + strings.Repeat("a", 64)
	source := Release{ID: 1, Tasks: []Task{{Name: "api", Status: StatusSucceeded, Plan: Planned{Values: map[string]string{"IMAGE": digest, "TOKEN": "private", "OTHER_IMAGE": "app:latest"}}}}}
	for _, key := range []string{"IMAGE", "TOKEN", "OTHER_IMAGE", "MISSING"} {
		req := ReleaseRequest{Promotion: &Promotion{Release: 1, Images: []ImageMapping{{From: "api", Variable: key, To: "web", Set: "APP_IMAGE"}}}}
		err := req.Promote(source)
		if key == "IMAGE" {
			if err != nil || len(req.Variables["web"]) != 1 || req.Variables["web"]["APP_IMAGE"] != digest {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatalf("copied %s", key)
		}
	}
}

func TestOfflineSupersession(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	started, ready := make(chan struct{}), make(chan struct{})
	p := Planned{Target: Target{Name: "default", ID: "default", Stack: "web", Environment: dt.env}, Reconnect: 60}
	old, err := dt.s.StartRelease(t.Context(), d, Request{ActorKind: ActorUser, ActorName: "alice", Online: func(context.Context, Target) bool { close(started); <-ready; return true }}, "", []Planned{p}, func(context.Context, Deployment, Run, Report) Outcome {
		t.Error("stale release deployed")
		return Outcome{Status: StatusFailed}
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	p.Reconnect = 0
	_, err = dt.s.StartRelease(t.Context(), d, Request{ActorKind: ActorUser, ActorName: "alice"}, "", []Planned{p}, func(context.Context, Deployment, Run, Report) Outcome { return Outcome{Status: StatusSucceeded} })
	close(ready)
	if err != nil {
		t.Fatal(err)
	}
	dt.s.scheduler.wg.Wait()
	r, err := dt.s.Release(t.Context(), d.ID, old, nil)
	if err != nil || r.Status != StatusFailed {
		t.Fatal(r, err)
	}
}

func TestReconnectKeepsDeadline(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	deadline := dt.clock.Now().Add(time.Minute)
	task := Planned{Target: Target{Environment: dt.env, Stack: "web"}, Reconnect: 60}
	tail := make(chan struct{})
	dt.s.scheduler.tails = map[stackRef]chan struct{}{{dt.env, "web"}: tail}
	dt.s.scheduler.slots = make(chan struct{}, 1)
	probes := 0
	actor := Request{Online: func(context.Context, Target) bool { probes++; return true }}
	if !dt.s.awaitHost(1, task, actor, tail, deadline) {
		t.Fatal("online host unavailable")
	}
	dt.clock.Advance(time.Minute)
	if dt.s.awaitHost(1, task, actor, tail, deadline) || probes != 1 {
		t.Fatal("expired wait restarted")
	}
	if _, err := dt.s.waitForResume(1, deadline); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("pause did not expire", err)
	}
}
