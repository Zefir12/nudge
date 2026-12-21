package stacks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"git.zefirlabs.net/zefir/nudge/backend/internal/docker/dockertest"
)

func TestRetire(t *testing.T) {
	t.Parallel()
	r := ReleaseContainer{ID: strings.Repeat("a", 64), Project: "blue", Service: "app"}
	f := &dockertest.Fake{}
	f.ContainerDetails = map[string]container.InspectResponse{r.ID: {
		ID: r.ID, State: &container.State{Running: true},
		Config: &container.Config{Labels: map[string]string{ProjectLabel: "blue", ServiceLabel: "app"}},
	}}
	ctx := t.Context()
	ok := func(context.Context) error { return nil }
	fail := func(context.Context) error { return errors.New("route changed") }
	if err := r.Retire(ctx, f, fail); err == nil {
		t.Fatal("ignored route error")
	}
	bad := r
	bad.Service = "db"
	if err := bad.Retire(ctx, f, ok); err == nil || len(f.Actions()) != 0 {
		t.Fatal("wrong service removed")
	}
	if err := r.Retire(ctx, f, ok); err != nil {
		t.Fatal(err)
	}
	acts := f.Actions()
	if len(acts) != 2 || acts[0].Name != "stop" || acts[1].Name != "remove" || acts[1].ID != r.ID {
		t.Fatalf("actions %v", acts)
	}
	if opts := acts[1].Options.(client.ContainerRemoveOptions); opts.Force || opts.RemoveVolumes {
		t.Fatal("unsafe cleanup")
	}
	delete(f.ContainerDetails, r.ID)
	if err := r.Retire(ctx, f, ok); err != nil {
		t.Fatal(err)
	}
}
