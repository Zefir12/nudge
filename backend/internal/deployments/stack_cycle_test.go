package deployments

import (
	"context"
	"testing"
)

func TestReleaseStackCycle(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	a := Target{Name: "default", ID: "default", Environment: d.Environment, Stack: d.Stack}
	b := a
	b.Name = "second"
	b.ID = "extra"
	p := []Planned{{Target: a}, {Target: b}}
	schedule := Schedule{After: map[string][]string{"default": {"second"}}}
	if err := schedule.order(p); err == nil {
		t.Fatal("accepted reverse dependency on the same stack")
	}
	// Also check a direct service caller before any queue or DB side effect.
	p[0].After = []string{"second"}
	if _, err := dt.s.StartRelease(t.Context(), d, Request{}, "", p, func(context.Context, Deployment, Run, Report) Outcome { return Outcome{} }); err == nil {
		t.Fatal("admitted duplicate stack")
	}
	b.Environment++
	if err := schedule.order([]Planned{{Target: a}, {Target: b}}); err != nil {
		t.Fatal(err)
	}
}
