# --- CONFIG ---
REGISTRY ?= registrydedic.zefirlabs.net
IMAGE ?= $(REGISTRY)/nudge
AGENT_IMAGE ?= $(REGISTRY)/nudge-agent
TAG ?= latest

# Keep in sync with backend/go.mod, the Dockerfile, .forgejo/ci/Dockerfile (the CI image),
# .forgejo/workflows/ci.yaml and nightly.yaml.
GO_IMAGE ?= golang:1.27.5
# golangci-lint must be built with a Go >= go.mod's language version.
# Keep in sync with .forgejo/ci/Dockerfile (the CI image) and ci.yaml.
LINT_IMAGE ?= golangci/golangci-lint:v2.15.0
# The frontend's toolchain (Vite+, from frontend/package.json).
NODE_IMAGE ?= node:24.22.1

# vMAJOR.MINOR.PATCH (scripts/version.sh: version.txt, PRs into main since it changed, PRs
# into develop since the last release).
VERSION ?= $(shell scripts/version.sh 2>/dev/null || echo dev)
LDFLAGS := -s -w -X git.zefirlabs.net/zefir/nudge/backend/internal/version.Version=$(VERSION)

# Tooling runs in Docker by default (only Docker and make needed on the host).
# `make test LOCAL=1` uses the host's go / golangci-lint / npm instead. Module and build
# caches live in named volumes so repeated runs are fast.
# Git inside the tool containers sees the bind mount under another owner.
GITENV := -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*'
ifeq ($(LOCAL),1)
GO := cd backend && go
LINT := cd backend && golangci-lint
NPM := cd frontend && npm
NPX := cd frontend && npx
SH := sh
NPX_GIT := $(NPX)
LINT_GIT := $(LINT)
NOGIT :=
else
DOCKER_RUN := docker run --rm -v "$(CURDIR)":/src \
	-v nudge-gomod:/go/pkg/mod -v nudge-gocache:/root/.cache
GO := $(DOCKER_RUN) -w /src/backend $(GO_IMAGE) go
LINT := $(DOCKER_RUN) -w /src/backend $(LINT_IMAGE) golangci-lint
WEB_RUN := docker run --rm -v "$(CURDIR)/frontend":/web -w /web $(NODE_IMAGE)
NPM := $(WEB_RUN) npm
NPX := $(WEB_RUN) npx
SH := $(DOCKER_RUN) -w /src $(GO_IMAGE) sh
# The changed-file targets need git (and the whole checkout) inside the container.
NPX_GIT := docker run --rm -v "$(CURDIR)":/src $(GITENV) -w /src/frontend $(NODE_IMAGE) npx
LINT_GIT := $(DOCKER_RUN) $(GITENV) -w /src/backend $(LINT_IMAGE) golangci-lint
# In a git worktree .git is a file pointing outside the mount, so git can't work in the
# containers: the focused targets fall back to the full ones (or use LOCAL=1).
NOGIT := $(shell test -f .git && echo 1)
endif
BASE_REF ?= origin/develop

# Checks print a one-line summary on success and the full output on failure.
# `make test VERBOSE=1` prints everything (CI-style).
ifeq ($(VERBOSE),1)
quiet = $(2)
else
quiet = out=$$(mktemp) && if ( $(2) ) >"$$out" 2>&1; then echo "ok: $(1)"; rm -f "$$out"; \
	else s=$$?; cat "$$out"; rm -f "$$out"; echo "FAIL: $(1)"; exit $$s; fi
endif

.PHONY: test lint test-changed lint-changed check-rules format tidy run web-install web-test web-check web-format web-build web-dev web-mock \
	build push publish publish-hash

# --- DEV ---

# Go tests (race detector), the shell scripts', then the frontend's.
test: frontend/node_modules
	@$(call quiet,go test,$(GO) test -race ./...)
	@$(call quiet,version script test,$(SH) scripts/version_test.sh)
	@$(call quiet,compose-check test,$(SH) scripts/compose-check_test.sh)
	@$(call quiet,check-rules test,$(SH) scripts/check-rules_test.sh)
	@$(call quiet,frontend tests,$(NPX) vp test run)

# golangci-lint (vet, staticcheck, gosec, gofmt/goimports …; backend/.golangci.yml),
# then the frontend's format, lint and type checks.
lint: frontend/node_modules
	@$(call quiet,golangci-lint,$(LINT) run ./...)
	@$(call quiet,vp check,$(NPX) vp check)
	@$(call quiet,vue-tsc,$(NPX) vue-tsc --noEmit)
	@$(MAKE) --no-print-directory check-rules

# Deterministic review rules (scripts/check-rules.sh): prints `file:line rule: message`.
check-rules:
	@$(call quiet,check-rules,sh scripts/check-rules.sh)

# Focused checks for use while working (CI and `make test lint` stay the full gate): only
# what changed since origin/develop (committed, staged, unstaged, untracked). Falls back to
# the full target when shared config changed (Makefile, CI, Dockerfile, go.mod/sum, lint and
# frontend build config, scripts/). The agent's import test (cmd/nudge-agent) runs whenever
# anything under internal/ changed. Run `git fetch origin develop` first for a fresh base.
CHANGED := scripts/changed.sh

test-changed:
	@$(CHANGED) check || exit 1; \
	if [ -n "$(NOGIT)" ]; then echo "git worktree without LOCAL=1: full test"; $(MAKE) --no-print-directory test; exit $$?; fi; \
	if [ -n "$$($(CHANGED) full)" ]; then echo "shared config changed: full test"; $(MAKE) --no-print-directory test; exit $$?; fi; \
	$(MAKE) --no-print-directory frontend/node_modules >/dev/null; \
	pkgs="$$($(CHANGED) gopkgs)"; \
	if [ "$$($(CHANGED) internal)" = yes ]; then pkgs="$$pkgs ./cmd/nudge-agent"; fi; \
	pkgs=$$(echo $$pkgs | tr ' ' '\n' | sort -u | tr '\n' ' '); \
	rc=0; \
	if [ -n "$$pkgs" ]; then $(MAKE) --no-print-directory test-go-pkgs PKGS="$$pkgs" || rc=1; fi; \
	if [ -n "$$($(CHANGED) webfiles)" ]; then $(MAKE) --no-print-directory test-web-changed || rc=1; fi; \
	if [ -z "$$pkgs" ] && [ -z "$$($(CHANGED) webfiles)" ]; then echo "ok: nothing to test"; fi; \
	exit $$rc

test-go-pkgs:
	@$(call quiet,go test (changed),$(GO) test -race $(PKGS))

test-web-changed:
	@$(call quiet,frontend tests (changed),$(NPX_GIT) vp test run --changed $(BASE_REF) --passWithNoTests)

lint-changed:
	@$(CHANGED) check || exit 1; \
	if [ -n "$(NOGIT)" ]; then echo "git worktree without LOCAL=1: full lint"; $(MAKE) --no-print-directory lint; exit $$?; fi; \
	if [ -n "$$($(CHANGED) full)" ]; then echo "shared config changed: full lint"; $(MAKE) --no-print-directory lint; exit $$?; fi; \
	$(MAKE) --no-print-directory frontend/node_modules >/dev/null; \
	rc=0; \
	if [ -n "$$($(CHANGED) gofiles)" ]; then $(MAKE) --no-print-directory lint-go-new || rc=1; fi; \
	web="$$($(CHANGED) webfiles)"; \
	if [ -n "$$web" ]; then $(MAKE) --no-print-directory lint-web-files WEB="$$web" || rc=1; fi; \
	$(MAKE) --no-print-directory check-rules || rc=1; \
	exit $$rc

lint-go-new:
	@$(call quiet,golangci-lint (changed),$(LINT_GIT) run --new-from-rev=$(BASE_REF) ./...)

lint-web-files:
	@$(call quiet,vp check (changed),$(NPX) vp check $(WEB))
	@$(call quiet,vue-tsc,$(NPX) vue-tsc --noEmit)

# Applies gofmt + goimports, and the frontend's formatter and lint fixes.
format: frontend/node_modules
	$(LINT) fmt ./...
	$(NPX) vp check --fix

tidy:
	$(GO) mod tidy

# Builds the frontend into the backend and runs the server on the host's Docker
# (http://localhost:8080). Needs a Go toolchain on the host; otherwise use `make build`
# and `docker compose -f deploy/compose.yml up`.
run: web-build
	cd backend && NUDGE_DATA=$(CURDIR)/.data go run -ldflags "$(LDFLAGS)" ./cmd/nudge serve

# --- FRONTEND (frontend/: Vue 3 + Vite+) ---

frontend/node_modules: frontend/package.json frontend/package-lock.json
	$(NPM) ci --no-audit --no-fund --ignore-scripts
	@touch $@

web-install: frontend/node_modules

web-test: frontend/node_modules
	@$(call quiet,frontend tests,$(NPX) vp test run)

web-check: frontend/node_modules
	@$(call quiet,vp check,$(NPX) vp check)
	@$(call quiet,vue-tsc,$(NPX) vue-tsc --noEmit)

web-format: frontend/node_modules
	$(NPX) vp check --fix

# Builds frontend/dist and copies it to backend/internal/web/dist, which the binary embeds.
web-build: frontend/node_modules
	$(NPM) run build
	find backend/internal/web/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
	cp -r frontend/dist/. backend/internal/web/dist/

# Vite dev server with hot reload on :5173, proxying /api to a server on :8080.
# Uses the host's Vite+ (`vp`), since it serves on the host.
web-dev:
	cd frontend && vp install && vp dev

# The same dev server in the Node image with a mock API (frontend/mock/), so the UI can be
# previewed without a nudge server or Docker access. MOCK_ADDR picks the host address it
# listens on (e.g. a VPN address); the default keeps it on this machine.
MOCK_ADDR ?= 127.0.0.1
web-mock:
	docker run --rm --init -p $(MOCK_ADDR):5173:5173 -e NUDGE_DEV_MOCK=1 \
		-v "$(CURDIR)/frontend":/web -w /web $(NODE_IMAGE) npx vp dev --host 0.0.0.0

# --- IMAGE (publishing is done by zefir, not by Claude) ---

# Two images with the same tag: nudge (the Dockerfile's server target) and nudge-agent.
build:
	docker build --build-arg VERSION=$(VERSION) --target server -t $(IMAGE):$(TAG) .
	docker build --build-arg VERSION=$(VERSION) --target agent -t $(AGENT_IMAGE):$(TAG) .

push:
	docker push $(IMAGE):$(TAG)
	docker push $(AGENT_IMAGE):$(TAG)

publish:
	docker buildx build --build-arg VERSION=$(VERSION) --target server -t $(IMAGE):$(TAG) --push .
	docker buildx build --build-arg VERSION=$(VERSION) --target agent -t $(AGENT_IMAGE):$(TAG) --push .

publish-hash:
	tag=$$(git rev-parse --short HEAD) && \
	docker buildx build --build-arg VERSION=$(VERSION) --target server -t $(IMAGE):$$tag --push . && \
	docker buildx build --build-arg VERSION=$(VERSION) --target agent -t $(AGENT_IMAGE):$$tag --push .
