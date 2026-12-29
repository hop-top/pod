# pod — local + CI tooling
#
# All targets idempotent, run from repo root.
# `make help` lists everything.

GO ?= /usr/bin/env go
# -buildvcs=false is required, not stylistic: this repo is checked out
# as a bare-hub worktree, where the VCS stamp lookup fails the build.
GOFLAGS ?= -buildvcs=false
BINARY_NAME := pod
BIN_DIR := bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS = -ldflags "-X hop.top/pod/internal/cli.version=$(VERSION)"
DOCS_DIR ?= docs
MARKDOWNLINT ?= markdownlint-cli2
COVERAGE_MIN ?= 70
DUPES_MAX ?= 5
GOVULNCHECK_VERSION ?= v1.1.4
DEADCODE_VERSION ?= v0.48.0
JSCPD_VERSION ?= 4.0.5
SHELL := /bin/bash

# Detected once and reused by every dev-* target.
UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Darwin)
  OS := macos
  PKG := brew install
  CASK := brew install --cask
else ifeq ($(UNAME_S),Linux)
  OS := linux
  PKG := $(shell command -v apt-get >/dev/null 2>&1 && echo "sudo apt-get install -y" || echo "sudo dnf install -y")
  CASK := $(PKG)
else
  OS := unknown
  PKG := @echo "unsupported OS $(UNAME_S); install manually:"; echo
  CASK := $(PKG)
endif

.PHONY: help os setup build install clean test test-e2e test-aws-emulator test-drift \
        check-hsd-env-table fmt fmt-check vet lint lint-go lint-workflows \
        lint-shell lint-md lint-prose lint-links vale-sync docs-gen docs-check \
        quality audit unused pkgcheck coverage dupes mutation check \
        12fcc-record 12fcc-grade 12fcc-badge \
        dev dev-all dev-lint dev-daytona dev-aws dev-digitalocean dev-gcloud \
        dev-hetzner dev-openshell dev-skypilot dev-docker \
        docs-list docs-stats

help: ## Show this help.
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

os: ## Report the detected OS and package manager.
	@echo "os:      $(OS) ($(UNAME_S))"
	@echo "install: $(PKG)"

setup: ## Download module dependencies for local/CI runs.
	$(GO) mod download

# === Build & test ===

build: ## Build the binary to bin/ and compile every package.
	@mkdir -p $(BIN_DIR)
	$(GO) build $(GOFLAGS) $(LDFLAGS) -o $(BIN_DIR)/$(BINARY_NAME) ./cmd/pod
	$(GO) build $(GOFLAGS) ./...

install: ## Install the binary to GOBIN (default: GOPATH/bin).
	$(GO) install $(GOFLAGS) $(LDFLAGS) ./cmd/pod

clean: ## Remove build and coverage outputs.
	rm -rf $(BIN_DIR)/ dist/ coverage.out

test: ## Run unit tests.
	$(GO) test $(GOFLAGS) ./...

# The docker e2e tests need a reachable daemon and skip without one.
# For a remote daemon: DOCKER_HOST=ssh://<host> make test-e2e
test-e2e: ## Run the e2e suite.
	$(GO) test $(GOFLAGS) -tags=e2e ./...

# aws adapter against the aws-emulator (no AWS account, no network
# after the first image build). Uses aws-emulator + aws on PATH when
# both exist, else builds the pinned image and drives the CLI inside
# the container; skips when neither is possible. Telemetry is off.
# Force a backend with AWSEMU_MODE=native|docker.
test-aws-emulator: ## Run the aws adapter against the aws-emulator.
	$(GO) test $(GOFLAGS) -tags=aws_emulator_e2e -count=1 -v ./internal/adapter/aws/...

# Asks the installed provider CLIs whether the subcommands the
# adapters call still exist. Needs the CLIs on PATH (skips what is
# absent); needs no credentials and provisions nothing. Not part of
# `check` -- it fails on upstream's schedule, not on a change here.
test-drift: ## Check provider CLIs for subcommand drift.
	$(GO) test $(GOFLAGS) -tags=drift -count=1 ./tests/drift/

# Compares the secret env table with an hsd checkout's driver AllowEnv
# lists. Usage: make check-hsd-env-table HSD_SRC=/path/to/hsd
# A skipped test is a failure here: the point is that the check ran.
check-hsd-env-table: ## Check the secret env table against an hsd checkout (HSD_SRC=).
	@test -n "$(HSD_SRC)" || { echo "HSD_SRC=<hsd checkout> required" >&2; exit 2; }
	@out=$$(POD_HSD_SRC="$(HSD_SRC)" $(GO) test $(GOFLAGS) -count=1 -v \
	    -run '^TestSecretEnvTableMatchesHSD$$' ./internal/runtime/ 2>&1); rc=$$?; \
	  echo "$$out"; \
	  [ $$rc -eq 0 ] || exit $$rc; \
	  echo "$$out" | grep -q -e '--- PASS: TestSecretEnvTableMatchesHSD' \
	    || { echo "check-hsd-env-table: test did not run to PASS" >&2; exit 1; }

# === Dev dependencies ===
#
# Granular by design: someone working on the daytona adapter needs
# daytona and nothing else. `make dev` installs only the tools every
# contributor needs; `make dev-all` adds every provider CLI.

dev: dev-lint ## Install the tools every contributor needs.
	@echo "provider CLIs are opt-in: make dev-<adapter>, or make dev-all"

dev-all: dev dev-daytona dev-aws dev-digitalocean dev-gcloud dev-hetzner dev-openshell dev-skypilot ## Install every provider CLI.

dev-lint: ## Install doc linting tools.
	@command -v $(MARKDOWNLINT) >/dev/null 2>&1 && command -v vale >/dev/null 2>&1 && command -v lychee >/dev/null 2>&1 \
		|| $(PKG) markdownlint-cli2 vale lychee

dev-daytona: ## Install the Daytona CLI (daytona adapter).
	@command -v daytona >/dev/null 2>&1 || $(PKG) daytonaio/cli/daytona

dev-aws: ## Install the AWS CLI (aws adapter).
	@command -v aws >/dev/null 2>&1 || $(PKG) awscli

dev-digitalocean: ## Install doctl (digitalocean adapter).
	@command -v doctl >/dev/null 2>&1 || $(PKG) doctl

dev-gcloud: ## Install the gcloud SDK (gcloud adapter).
	@command -v gcloud >/dev/null 2>&1 || $(CASK) google-cloud-sdk

dev-hetzner: ## Install hcloud (hetzner adapter).
	@command -v hcloud >/dev/null 2>&1 || $(PKG) hcloud

dev-openshell: ## Install the OpenShell CLI (openshell adapter).
	@command -v openshell >/dev/null 2>&1 || curl -LsSf https://raw.githubusercontent.com/ai-openshell/openshell/v0.1.10/install.sh | OPENSHELL_VERSION=v0.1.10 sh

dev-skypilot: ## Install SkyPilot (skypilot adapter). Python, not brew.
	@command -v sky >/dev/null 2>&1 || pipx install "skypilot[aws]"

dev-docker: ## Report how to get Docker (docker adapter).
	@command -v docker >/dev/null 2>&1 && echo "docker: $$(command -v docker)" \
		|| echo "install Docker Desktop, OrbStack, or Colima — no unattended install"

# === Lint ===

lint: fmt-check vet lint-workflows lint-shell lint-md lint-prose lint-links docs-check ## Run every linter.

fmt: ## Format Go sources with gofmt.
	gofmt -w .

fmt-check: ## Fail when Go sources are not gofmt-clean.
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

vet: ## Run go vet across all packages.
	$(GO) vet $(GOFLAGS) ./...

lint-go: ## Run golangci-lint across all packages.
	golangci-lint run ./...

lint-workflows: ## Lint GitHub Actions workflows with actionlint.
	actionlint .github/workflows/*.yml .github/workflows/*.yaml

lint-shell: ## Lint shell scripts with shellcheck.
	shellcheck scripts/*.sh

COG := uvx --from cogapp==3.6.0 cog
COG_FILES := README.md $(DOCS_DIR)/configuration.md $(DOCS_DIR)/pod/cli-reference.md

docs-gen: ## Regenerate provider lists in docs (cog markers).
	$(COG) -r $(COG_FILES)

docs-check: ## Fail when generated doc regions are stale.
	$(COG) --check $(COG_FILES)

lint-md: ## Lint markdown.
	$(MARKDOWNLINT) "$(DOCS_DIR)/**/*.md" "*.md"

lint-prose: vale-sync ## Check prose style with Vale.
	vale --config .vale.ini $(DOCS_DIR)/

vale-sync: ## Download Vale packages.
	@test -d .vale/styles/Google && test -d .vale/styles/write-good || vale sync

lint-links: ## Check for broken links.
	lychee --config .lychee.toml "$(DOCS_DIR)/**/*.md" "*.md"

# === Quality gates ===

quality: audit unused pkgcheck coverage dupes ## Run pre-release quality gates.

audit: ## Check dependencies for known vulnerabilities (govulncheck).
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	else \
		$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...; \
	fi

unused: ## Check go.mod tidiness and unreachable functions (deadcode).
	$(GO) mod tidy -diff
	@out=$$(if command -v deadcode >/dev/null 2>&1; then \
		deadcode -test -tags=e2e,aws_emulator_e2e,drift ./...; \
	else \
		$(GO) run golang.org/x/tools/cmd/deadcode@$(DEADCODE_VERSION) -test -tags=e2e,aws_emulator_e2e,drift ./...; \
	fi); \
	if [ -n "$$out" ]; then printf '%s\n' "$$out"; exit 1; fi

pkgcheck: ## Validate release packaging config (.goreleaser.yaml) or CLI build.
	@if [ -f .goreleaser.yaml ] || [ -f .goreleaser.yml ]; then \
		goreleaser check; \
	else \
		$(GO) build $(GOFLAGS) ./cmd/pod; \
	fi

coverage: ## Run tests with coverage and enforce COVERAGE_MIN (%).
	$(GO) test $(GOFLAGS) -coverprofile=coverage.out ./...
	@total=$$($(GO) tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}'); \
	echo "total coverage: $${total}% (min: $(COVERAGE_MIN)%)"; \
	awk -v got="$$total" -v min="$(COVERAGE_MIN)" 'BEGIN { exit (got + 0 >= min + 0 ? 0 : 1) }' \
		|| { echo "coverage $${total}% is below $(COVERAGE_MIN)%" >&2; exit 1; }

dupes: ## Check copy-paste duplication threshold with jscpd (DUPES_MAX %).
	@if command -v jscpd >/dev/null 2>&1; then \
		jscpd --min-lines 15 --min-tokens 100 --threshold $(DUPES_MAX) \
			--ignore '**/*_test.go,**/testdata/**,**/cassettes/**,.vale/**,.xray/**,docs/**' ./cmd ./internal; \
	else \
		npx --yes jscpd@$(JSCPD_VERSION) --min-lines 15 --min-tokens 100 --threshold $(DUPES_MAX) \
			--ignore '**/*_test.go,**/testdata/**,**/cassettes/**,.vale/**,.xray/**,docs/**' ./cmd ./internal; \
	fi

mutation: ## Run mutation testing report (gremlins; report-only).
	@command -v gremlins >/dev/null 2>&1 || { echo "gremlins not installed; see https://gremlins.dev" >&2; exit 1; }
	gremlins unleash

# === Conformance (12fcc) ===

12fcc-record: ## Re-record conformance cassettes from real binary runs (KIT_BIN=).
	./scripts/12fcc-record.sh

12fcc-grade: ## Grade recorded conformance cassettes (KIT_BIN=, STRICT=1).
	./scripts/12fcc-grade.sh

12fcc-badge: ## Regenerate .12fc.json from verify leaves + verdicts (KIT_BIN=).
	./scripts/12fcc-badge.sh

# === Gates ===

check: build test lint ## Full pre-push gate.

# === Docs ===

docs-list: ## List all doc files.
	@find $(DOCS_DIR) -name '*.md' -type f | sort

docs-stats: ## Doc file counts and line totals.
	@echo "=== Doc Stats ==="
	@echo "Files: $$(find $(DOCS_DIR) -name '*.md' | wc -l | tr -d ' ')"
	@echo "Lines: $$(find $(DOCS_DIR) -name '*.md' -exec cat {} + | wc -l | tr -d ' ')"
	@echo ""
	@echo "By directory:"
	@for dir in adr stories personas plans; do \
		count=$$(find $(DOCS_DIR)/$$dir -name '*.md' 2>/dev/null | wc -l | tr -d ' '); \
		echo "  $$dir: $$count files"; \
	done
