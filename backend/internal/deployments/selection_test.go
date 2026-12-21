package deployments

import (
	"slices"
	"testing"
)

func TestSelectionResolve(t *testing.T) {
	t.Parallel()
	targets := []string{"game", "trainer", "worker"}
	groups := map[string][]string{"training": {"worker", "trainer"}, "workers": {"worker"}}
	for _, tc := range []struct {
		name string
		pick Selection
		want []string
	}{
		{"single", Selection{Targets: []string{"trainer"}}, []string{"trainer"}},
		{"all", Selection{All: true}, targets},
		{"group", Selection{Groups: []string{"training"}}, []string{"trainer", "worker"}},
		{"union", Selection{Targets: []string{"worker", "game", "game"}, Groups: []string{"workers", "training"}}, targets},
		{"missing selection", Selection{}, nil},
		{"unknown target", Selection{Targets: []string{"game", "missing"}}, nil},
		{"unknown group", Selection{Groups: []string{"training", "missing"}}, nil},
		{"all with targets", Selection{All: true, Targets: targets}, nil},
		{"all with groups", Selection{All: true, Groups: []string{"workers"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.pick.Resolve(targets, groups)
			if (err != nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
				t.Fatalf("Resolve = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestSelectionConfiguration(t *testing.T) {
	t.Parallel()
	single := []string{"game"}
	got, err := (Selection{}).Resolve(single, nil)
	if err != nil || !slices.Equal(got, single) {
		t.Fatalf("implicit selection = %v, %v", got, err)
	}
	for _, tc := range []struct {
		targets []string
		groups  map[string][]string
	}{
		{nil, nil},
		{[]string{"game", "game"}, nil},
		{[]string{"bad name"}, nil},
		{single, map[string][]string{"bad name": single}},
		{single, map[string][]string{"empty": {}}},
		{single, map[string][]string{"broken": {"missing"}}},
	} {
		if got, err := (Selection{All: true}).Resolve(tc.targets, tc.groups); err == nil || got != nil {
			t.Errorf("accepted invalid configuration %+v: %v, %v", tc, got, err)
		}
	}
}
