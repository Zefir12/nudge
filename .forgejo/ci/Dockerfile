# The image ci.yaml's Go jobs (test, lint) run in: Go, golangci-lint, and Node for the
# JavaScript actions (checkout, cache), so no job installs Node on every run.
# ci-image.yaml builds and pushes it as registrydedic.zefirlabs.net/nudge-ci:go<GO>-lint<LINT>,
# the tag made from the two versions below; ci.yaml names that tag.
# Keep GO_VERSION in sync with backend/go.mod, the Dockerfile and the Makefile (GO_IMAGE),
# and LINT_VERSION with the Makefile (LINT_IMAGE). Change ci.yaml's image tags with them.
ARG GO_VERSION=1.27.5
ARG LINT_VERSION=2.15.0

FROM golangci/golangci-lint:v${LINT_VERSION} AS lint

FROM golang:${GO_VERSION}
COPY --from=lint /usr/bin/golangci-lint /usr/bin/golangci-lint
RUN apt-get update -qq \
    && apt-get install -y -qq --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
