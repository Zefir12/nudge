package lifecycle

import (
	"testing"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

func TestDrainStep(t *testing.T) {
	t.Parallel()
	c := scripted(t, []exchange{
		{"green prepare", "passive", ""},
		{"blue prepare", "prepared", ""},
		{"blue drain", "draining", ""},
		{"blue status", "draining", ""},
		{"green status", "passive", ""},
		{"blue status", "draining", ""},
		{"green status", "passive", ""},
		{"green admit", "active", ""},
		{"blue status", "draining", ""},
		{"green status", "active", ""},
		{"green status", "active", ""},
		{"blue status", "draining", ""},
	})
	h := deployments.Handoff{ID: 1, Deployment: 2, Source: "blue", Target: "green"}
	for _, phase := range []string{"prepare", "freeze", "transfer", "verify", "activate", "activate"} {
		h.Phase = phase
		if err := c.DrainStep(t.Context(), h); err != nil {
			t.Fatalf("%s: %v", phase, err)
		}
	}
	h.Phase = "active"
	if err := c.Active(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Remaining(t.Context(), h); err == nil {
		t.Fatal("missing counters treated as idle")
	}
}

func TestDrainWindow(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0)
	zero, one := uint64(0), uint64(1)
	idle := &Activity{&zero, &zero, &zero, &zero}
	for _, busy := range []*Activity{nil, {}, {&one, &zero, &zero, &zero}, {&zero, &one, &zero, &zero}, {&zero, &zero, &one, &zero}, {&zero, &zero, &zero, &one}} {
		var w DrainWindow
		check := func(sec int, a *Activity, want bool) {
			t.Helper()
			if w.Ready(start.Add(time.Duration(sec)*time.Second), 5*time.Second, a) != want {
				t.Fatalf("unexpected readiness at %d with %+v", sec, a)
			}
		}
		check(0, idle, false)
		check(4, busy, false)
		check(5, idle, false)
		check(10, idle, true)
		check(11, busy, false)
		w.Deadline = start.Add(15 * time.Second)
		check(14, busy, false)
		check(15, busy, true)
	}
}
