# TrackCore developer workflow (TC-00-006). Run `make help` for targets.
# Requires Go (version in go.mod), Node >= 22 for web/, Docker for
# compose/integration targets.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

# Optional local overrides: `cp .env.example .env` (git-ignored). Plain
# KEY=value lines; every key is exported to the commands make runs and
# replaces the ?= defaults below (make VAR=... on the command line still wins).
ifneq (,$(wildcard .env))
include .env
export $(shell sed -n 's/^[[:space:]]*\([A-Za-z_][A-Za-z0-9_]*\)[[:space:]]*=.*/\1/p' .env)
endif

GO        ?= go
NPM       ?= npm
DOCKER    ?= docker
COMPOSE   ?= $(DOCKER) compose
BIN_DIR   ?= bin
BINARY    ?= $(BIN_DIR)/trackcore
CONFIG    ?= config/config.dev.yaml
IMAGE     ?= trackcore:local

VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS    := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(BUILD_DATE)

# local development database (the PostGIS test container by default)
DEV_DB  ?= postgres://trackcore:trackcore@127.0.0.1:55432/trackcore?sslmode=disable
TEST_DB ?= $(DEV_DB)
export TRACKCORE_SETUP_TOKEN ?= dev-setup-token-change-me

GOLANGCI_LINT ?= golangci-lint
SYFT          ?= syft
CYCLONEDX_GOMOD ?= cyclonedx-gomod
FUZZTIME      ?= 30s

WEBASSETS := internal/webassets/dist

.PHONY: help
help: ## list targets
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | sort | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ---------------------------------------------------------------- build

.PHONY: web
web: ## build the Vue UI into internal/webassets/dist
	cd web && $(NPM) ci --no-audit --no-fund && $(NPM) run build
	@test -f $(WEBASSETS)/index.html || { echo "web build did not produce $(WEBASSETS)/index.html"; exit 1; }
	@touch $(WEBASSETS)/.gitkeep

.PHONY: build
build: web ## build the single binary with the embedded UI
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/trackcore
	@echo "built $(BINARY) ($(VERSION))"

.PHONY: build-go
build-go: ## build the binary with whatever is in internal/webassets/dist (placeholder ok)
	@mkdir -p $(WEBASSETS) && touch $(WEBASSETS)/.gitkeep
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/trackcore

.PHONY: dev
dev: ## run the server against DEV_DB with config/config.dev.yaml (UI: cd web && npm run dev)
	@mkdir -p $(WEBASSETS) && touch $(WEBASSETS)/.gitkeep
	TRACKCORE_DATABASE_URL='$(DEV_DB)' $(GO) run ./cmd/trackcore serve -config $(CONFIG)

.PHONY: web-dev
web-dev: ## Vite dev server proxying /api and /ws to 127.0.0.1:8082
	cd web && $(NPM) run dev

# ---------------------------------------------------------------- quality

.PHONY: test
test: ## unit tests (DB tests skip without TRACKCORE_TEST_DATABASE_URL)
	$(GO) test ./...

.PHONY: race
race: ## all tests with the race detector
	$(GO) test -race ./...

.PHONY: integration
integration: ## all tests incl. PostgreSQL/PostGIS integration (needs TEST_DB)
	TRACKCORE_TEST_DATABASE_URL='$(TEST_DB)' $(GO) test -race -count=1 ./...

.PHONY: integration-docker
integration-docker: ## Docker-backed tests (compose DB bootstrap, real pg_dump round trip)
	TRACKCORE_TEST_DATABASE_URL='$(TEST_DB)' TRACKCORE_TEST_DOCKER=1 TRACKCORE_TEST_DOCKER_PGDUMP=trackcore-testdb \
	  $(GO) test -count=1 ./internal/modules/operations/... ./internal/modules/admin/...

.PHONY: vet
vet: ## go vet
	$(GO) vet ./...

.PHONY: lint
lint: vet ## golangci-lint + web lint/typecheck
	$(GOLANGCI_LINT) run ./...
	cd web && $(NPM) run lint && $(NPM) run typecheck

.PHONY: fuzz
fuzz: ## run every Go fuzz target for FUZZTIME each
	@set -e; for pkg in $$($(GO) list ./...); do \
	  for f in $$($(GO) test -list '^Fuzz' $$pkg 2>/dev/null | grep '^Fuzz' || true); do \
	    echo "fuzz $$pkg $$f"; $(GO) test -run '^$$' -fuzz "^$$f$$" -fuzztime $(FUZZTIME) $$pkg; \
	  done; \
	done

.PHONY: web-test
web-test: ## web unit tests (Vitest)
	cd web && $(NPM) test

.PHONY: e2e
e2e: ## browser end-to-end tests (Playwright; starts/uses a dev server)
	cd web && $(NPM) run e2e:install && $(NPM) run e2e

.PHONY: sbom
sbom: ## CycloneDX SBOMs for Go modules and the web workspace
	@mkdir -p dist
	@if command -v $(CYCLONEDX_GOMOD) >/dev/null; then \
	  $(CYCLONEDX_GOMOD) mod -licenses -json -output dist/sbom-go.cdx.json; \
	else \
	  $(SYFT) dir:. --exclude ./web/node_modules -o cyclonedx-json=dist/sbom-go.cdx.json; \
	fi
	$(SYFT) dir:web -o cyclonedx-json=dist/sbom-web.cdx.json
	@echo "SBOMs in dist/"

# ---------------------------------------------------------------- containers & data

.PHONY: docker
docker: ## build the container image (multi-stage: web → go → runtime)
	$(DOCKER) build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t $(IMAGE) .

.PHONY: setup
setup: ## generate config.yaml + .env with fresh secrets (PUBLIC_URL=https://...)
	$(GO) run ./scripts/setup -public-url '$(or $(PUBLIC_URL),http://127.0.0.1:8082)' -out .

.PHONY: compose-up
compose-up: ## start the two-container stack (run `make setup` first)
	@test -f .env -a -f config.yaml || { echo "missing .env/config.yaml: run make setup"; exit 1; }
	$(COMPOSE) up -d --build
	$(COMPOSE) ps

.PHONY: compose-down
compose-down: ## stop the stack (volumes are kept)
	$(COMPOSE) down

.PHONY: migrate
migrate: ## apply database migrations to DEV_DB (owner DSN)
	TRACKCORE_DATABASE_URL='$(DEV_DB)' $(GO) run ./cmd/trackcore migrate -config $(CONFIG)

.PHONY: seed
seed: ## seed a demo tenant, groups, devices and synthetic positions (server must run)
	@test -n "$${TRACKCORE_SEED_ADMIN_PASSWORD:-}" || { echo "set TRACKCORE_SEED_ADMIN_PASSWORD (>= 10 chars)"; exit 1; }
	$(GO) run ./scripts/seed -server http://127.0.0.1:8082 -gt06 127.0.0.1:5023

.PHONY: clean
clean: ## remove build outputs (keeps the committed UI placeholder)
	rm -rf $(BIN_DIR) dist coverage.out
	find $(WEBASSETS) -mindepth 1 ! -name .gitkeep ! -name index.html -delete 2>/dev/null || true
