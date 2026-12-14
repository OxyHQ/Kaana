# The gates CI runs, in one executable place.
#
# AGENTS.md asks for "the commands CI runs, not near-equivalents". Until now
# those commands existed only as prose in AGENTS.md and docs/operating.md and as
# YAML in .github/workflows/ci.yml, which is three copies and no single source
# anyone can execute. This file is that source: every recipe below is the exact
# command from ci.yml, and the pinned versions are the same literals.
#
# It deliberately does NOT wrap the toolchain. There is no version manager here
# and nothing is installed for you: a Makefile that silently fetched a different
# Go than CI pins would reintroduce the near-equivalent it exists to remove.
# `make tools` reports what is missing and what version is expected.

# Pinned to match .github/workflows/ci.yml. A bump is a change to both. Bun's
# pin is packageManager in package.json, which CI's setup-bun reads; a bump is a
# change to both.
GO_VERSION       := 1.26.7
GOLANGCI_VERSION := v2.13.2
BUN_VERSION      := 1.4.5

CONTRACT_DIR := tools/contract
PACKAGE_DIR  := packages/contracts
SDK_DIR      := packages/sdk
DESCRIPTOR   := internal/contract/descriptor.json
OPENAPI      := $(PACKAGE_DIR)/openapi.json

.DEFAULT_GOAL := check

.PHONY: check ci docs fmt build vet lint test test-integration contract contract-lint contract-package contract-generate contract-types contract-validate sdk-package lockfile dockerignore cloudflare tools help

## check: every gate CI runs, in CI's order. The one command to run before a PR.
check: lockfile dockerignore docs fmt build vet lint test contract sdk-package cloudflare
	@echo "all gates passed"

## ci: alias for check, for anyone reaching for the conventional name.
ci: check

## docs: every documentation link resolves and every docs/*.md is indexed.
docs:
	node tools/check-docs.mjs

## fmt: gofmt over the tree.
#
# `gofmt -l` prints unformatted files and exits 0 either way, so the exit status
# is not the gate — the OUTPUT is. A recipe that just ran `gofmt -l .` would
# pass forever while printing the files it was supposed to fail on.
fmt:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "these files are not gofmt'd:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

## build: compile every package and command.
build:
	go build ./...

## vet: the standard vet suite.
vet:
	go vet ./...

## lint: golangci-lint at the pinned version.
#
# The version is checked rather than assumed: a locally installed lint that is
# newer than CI's reports findings CI will not, and one that is older misses the
# findings CI will fail you for. Both waste a round trip.
lint:
	@if ! command -v golangci-lint >/dev/null 2>&1; then \
		echo "golangci-lint is not installed; CI pins $(GOLANGCI_VERSION)"; \
		exit 1; \
	fi
	@installed="$$(golangci-lint version 2>&1 | grep -oE 'v?[0-9]+\.[0-9]+\.[0-9]+' | head -1)"; \
	want="$(GOLANGCI_VERSION)"; \
	if [ "$${installed#v}" != "$${want#v}" ]; then \
		echo "golangci-lint $$installed is installed; CI pins $$want"; \
		exit 1; \
	fi
	golangci-lint run ./...

## test: the unit and conformance suites.
#
# -race because the data plane is concurrent by nature: a stream, a cancellation
# and an upstream read all touch the same request. -count=1 because a cached
# pass is not a run.
test:
	go test -race -count=1 ./...

## test-integration: the PostgreSQL suites, which need a real database.
#
# CI provides postgres:17-alpine with credential and admission roles created. Locally
# you supply KAANA_POSTGRES_TEST_URL yourself. This target REFUSES an unset
# variable rather than skipping: the Go tests skip silently without it, so a
# target that inherited that skip would report a green integration run that
# executed no SQL at all.
test-integration:
ifndef KAANA_POSTGRES_TEST_URL
	$(error KAANA_POSTGRES_TEST_URL is unset; these suites would skip and report green. See docs/operating.md)
endif
	go test -race -count=1 ./internal/credentialstore/... ./internal/nativeadmission/... ./internal/billing/... ./internal/billingaccounts/... ./internal/commercialadmission/... ./internal/peablebilling/... ./cmd/kaana-native/... ./cmd/kaana-credentials/...

## contract: the full contract-drift gate.
contract: contract-lint contract-package contract-generate contract-types contract-validate

## contract-lint: Biome over the TypeScript workspace (packages/** and tools/**).
#
# The root biome.jsonc includes ONLY packages/** and tools/** (Kaana ADR 0002):
# configs/**, .github/*.json, $(DESCRIPTOR) and $(OPENAPI) are byte-exact
# inputs or outputs that a formatter must never touch.
contract-lint:
	bun install --frozen-lockfile
	bunx biome ci .

## contract-package: @kaana.ai/contracts typechecks, passes its suites and builds.
contract-package:
	bun install --frozen-lockfile
	cd $(PACKAGE_DIR) && bun run typecheck && bun run test && bun run build

## sdk-package: @kaana.ai/sdk typechecks, passes its suites against the fake server and builds.
#
# The SDK imports @kaana.ai/contracts through the workspace, whose entry point
# is its built dist, so the contracts package is built first.
sdk-package:
	bun install --frozen-lockfile
	cd $(PACKAGE_DIR) && bun run build
	cd $(SDK_DIR) && bun run typecheck && bun run test && bun run build

## contract-generate: regenerate the descriptor and openapi.json and fail on any diff.
#
# Both derive from the @kaana.ai/contracts workspace source, so the input is the
# commit and regeneration is deterministic: any diff is a contract change
# nobody re-derived, or a hand edit. Never edit either file by hand.
contract-generate:
	bun install --frozen-lockfile
	cd $(CONTRACT_DIR) && bun run generate
	@if ! git diff --exit-code -- $(DESCRIPTOR) $(OPENAPI); then \
		echo "$(DESCRIPTOR) or $(OPENAPI) does not match the @kaana.ai/contracts source."; \
		echo "Run 'bun install --frozen-lockfile && bun run generate' in $(CONTRACT_DIR) and review the diff."; \
		exit 1; \
	fi

## contract-types: the Go types match the contract.
contract-types:
	go test -count=1 ./internal/contract/...

## contract-validate: the shapes Kaana produces parse under the contract's Zod schemas.
#
# Reads the fixtures contract-types wrote, so it runs after it and not before.
# It fails on an empty fixture directory and on any rejection control it
# accepts, so a silent no-op cannot pass as a clean run.
contract-validate:
	cd $(CONTRACT_DIR) && bun run validate

## lockfile: bun.lock records every workspace's own name and version. A stale
# entry is what `bun publish` turns a `workspace:*` dependency into, so this runs
# first. No install, no network.
lockfile:
	node tools/check-lockfile-sync.mjs

## dockerignore: every configs/ file the Dockerfile copies is admitted by
# .dockerignore's exact-name allow-list. Otherwise only the deploy's docker build
# notices.
dockerignore:
	node tools/check-dockerignore.mjs

## cloudflare: the reconcilers fail closed. Pure Python, no dependencies.
#
# -B so a gate run leaves no __pycache__ behind. The directory is not ignored,
# and a target that dirties `git status` every time it runs trains people to
# ignore `git status`.
cloudflare:
	python3 -B .github/scripts/credential_admin_workflow_test.py
	python3 -B .github/scripts/native_policy_deploy_guard_test.py
	python3 -B .github/scripts/cloudflare_rate_limit_test.py
	python3 -B .github/scripts/cloudflare_dns_test.py

## tools: report which pinned tools are present, and at what version.
tools:
	@printf '%-16s %s\n' "expected" "found"
	@printf '%-16s ' "go $(GO_VERSION)"; command -v go >/dev/null 2>&1 && go version || echo "NOT INSTALLED"
	@printf '%-16s ' "golangci $(GOLANGCI_VERSION)"; command -v golangci-lint >/dev/null 2>&1 && golangci-lint version 2>&1 | head -1 || echo "NOT INSTALLED"
	@printf '%-16s ' "bun $(BUN_VERSION)"; command -v bun >/dev/null 2>&1 && bun --version || echo "NOT INSTALLED"
	@printf '%-16s ' "python3"; command -v python3 >/dev/null 2>&1 && python3 --version || echo "NOT INSTALLED"

## help: list the targets.
help:
	@grep -hE '^## ' $(MAKEFILE_LIST) | sed -e 's/## //' -e 's/:/\t/' | awk -F'\t' '{printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'
