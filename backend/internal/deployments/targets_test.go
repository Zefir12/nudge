package deployments

import "testing"

func TestTargetBindings(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop", "IMAGE")
	ctx := t.Context()
	read := func() Configuration {
		c, err := dt.s.Targets(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := read()
	if c.Default.Stack != d.Stack || c.Default.Name != "default" || len(c.Targets) != 0 {
		t.Fatal(c)
	}
	c.Targets = []Target{{Name: "worker", Environment: dt.env, Stack: "agent"}}
	c.Groups = map[string][]string{"all": {"default", "worker"}}
	save := func() error { return dt.s.ReplaceTargets(ctx, d, c) }
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if save() == nil {
		t.Fatal("accepted stale revision")
	}
	c = read()
	id := c.Targets[0].ID
	if id == "" || len(c.Groups["all"]) != 2 {
		t.Fatal(c)
	}
	c.Targets[0].Stack = d.Stack
	if save() == nil || read().Targets[0].ID != id {
		t.Fatal("duplicate binding changed configuration")
	}
	c.Targets[0].Stack = "other"
	if save() != nil || read().Targets[0].ID == id {
		t.Fatal("rebind must invalidate old ID")
	}
	if bound, err := dt.s.StackBound(ctx, dt.env, "other"); err != nil || !bound {
		t.Fatal(bound, err)
	}
}

func TestReorderTargets(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "shop")
	c := Configuration{Targets: []Target{{Name: "one", Environment: dt.env, Stack: "a"}, {Name: "two", Environment: dt.env, Stack: "b"}}}
	save := func() {
		if err := dt.s.ReplaceTargets(t.Context(), d, c); err != nil {
			t.Fatal(err)
		}
		var err error
		c, err = dt.s.Targets(t.Context(), d)
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	id := c.Targets[0].ID
	c.Targets[0], c.Targets[1] = c.Targets[1], c.Targets[0]
	save()
	if c.Targets[1].ID != id {
		t.Fatal("ID changed on reorder")
	}
	c.Groups = map[string][]string{"one": {"two"}}
	if c.Validate() == nil {
		t.Fatal("ambiguous name")
	}
	members := make([]string, 101)
	for i := range members {
		members[i] = "one"
	}
	c.Groups = map[string][]string{"workers": members}
	if c.Validate() == nil {
		t.Fatal("unbounded group")
	}
}
