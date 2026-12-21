package stacks

import (
	"context"
	"errors"
	"regexp"

	"github.com/moby/moby/client"

	"git.zefirlabs.net/zefir/nudge/backend/internal/docker"
)

var fullContainerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

// ReleaseContainer identifies one container captured before switching. Never
// resolve its name again for cleanup, as a replacement may now be using it.
type ReleaseContainer struct {
	ID      string
	Project string
	Service string
}

// Retire checks ownership and routing immediately before stopping the old
// container. Keep volumes, other services and the original stack definition.
func (r ReleaseContainer) Retire(ctx context.Context, c docker.Client, confirm func(context.Context) error) error {
	if !fullContainerID.MatchString(r.ID) || !ValidName(r.Project) || r.Service == "" || confirm == nil {
		return errors.New("invalid release container")
	}
	if err := confirm(ctx); err != nil {
		return err
	}
	result, err := c.ContainerInspect(ctx, r.ID, client.ContainerInspectOptions{})
	if docker.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	ct := result.Container
	if ct.ID != r.ID || ct.Config == nil || ct.State == nil ||
		ct.Config.Labels[ProjectLabel] != r.Project || ct.Config.Labels[ServiceLabel] != r.Service {
		return errors.New("release container identity changed")
	}
	if ct.State.Running {
		if _, err := c.ContainerStop(ctx, r.ID, client.ContainerStopOptions{}); err != nil && !docker.NotFound(err) {
			return err
		}
	}
	_, err = c.ContainerRemove(ctx, r.ID, client.ContainerRemoveOptions{})
	if docker.NotFound(err) {
		return nil
	}
	return err
}
