# CI

Workflows live in `.forgejo/workflows/`: `ci.yaml` (tests and lint on every PR and on
pushes to develop and main), `image.yaml` (the app images), `ci-image.yaml` (the CI image)
and `nightly.yaml`. They run on the shared `runs-on: docker` runners, which give jobs no
Docker socket.

## The CI image

`ci.yaml`'s Go jobs (test, lint) run in `registrydedic.zefirlabs.net/nudge-ci:go<GO>-lint<LINT>`,
built from `.forgejo/ci/Dockerfile`: the Go image, golangci-lint copied from its image, and
Node for the JavaScript actions (checkout, cache). Before it, each job spent about three
minutes installing Node with apt.

`ci-image.yaml` builds it with kaniko. It pushes on a push to develop that touches
`.forgejo/ci/`, builds without pushing on such a PR, and pushes when run by hand. Images are
only ever pushed by that workflow, never from a workstation.

To bump Go or golangci-lint:
1. Change `GO_VERSION`/`LINT_VERSION` in `.forgejo/ci/Dockerfile`, the image tags in
   `ci.yaml`, and the other places the Go version is pinned (backend/go.mod, Dockerfile,
   Makefile, nightly.yaml).
2. Push the branch and run `ci-image` by hand on it (Actions, ci-image, Run workflow, pick the
   branch). That pushes the new tag, which the branch's `ci` needs; re-run `ci` after it.
   The tag is made from the versions, so it stays valid once the branch is merged.

The registry rejects anonymous pulls, so the test and lint jobs log in with
`container.credentials` (`REGISTRY_USER` / `REGISTRY_PASSWORD`). These are the same
push-capable secrets `ci-image.yaml` pushes with, used for the pull by choice instead of a
separate pull-only account.

## Go caches on the runner

The test and lint jobs ask for the named volume `nudge-ci-go` at `/ci-cache`. When it is
mounted, `GOMODCACHE`, `GOCACHE` and `GOLANGCI_LINT_CACHE` point into it, so runs share
downloaded modules and compiled packages with nothing to restore or save. Go's caches are
safe for concurrent use by the parallel jobs and drop entries unused for a few days on
their own.

The runner mounts a job's volume only when its `container.valid_volumes` allows it, and
otherwise drops it with a warning. The jobs check `/proc/self/mountinfo` and, without the
mount, fall back to `actions/cache` for the modules only (the old cache also held the
build cache, a ~750 MB tarball that took nearly two minutes to restore); the build then
starts cold.

### Runner config (runner Tadzik)

In the runner's `config.yaml`, allow the volume and restart the runner:

```yaml
container:
  valid_volumes:
    - nudge-ci-go
```

Allow only this name: the list is what keeps a workflow from mounting anything else on the
runner host.

The volume lives on the Docker daemon that runs the job containers (the runner's dind),
which creates it on first use. It lasts as long as that daemon's `/var/lib/docker` does. To
keep it in a host directory instead, create it once on that daemon as a bind volume before
the first run, with a directory that daemon can see:

```sh
docker volume create --driver local \
  --opt type=none --opt o=bind --opt device=/srv/ci-cache/nudge-go nudge-ci-go
```

To start over (a broken or oversized cache), remove the volume on that daemon while no job
runs: `docker volume rm nudge-ci-go`.

## Timeouts

The test and lint jobs have 20 minutes. The Tests step has 10 and runs
`go test -race -timeout 8m ./...`, so a hung test panics first, printing the test's name
and every goroutine's stack in the step's log instead of the job being killed silently.

Tests that open the database use `storetest.Open` (internal/store/storetest), which copies a
database migrated once per test binary: migrating a new one in every test made
`internal/api`'s tests take minutes under -race.
