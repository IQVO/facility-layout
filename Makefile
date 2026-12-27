# facility-layout — local quality gate.
#
# These targets mirror the sensors in .github/workflows/ci.yml so the same
# feedback is available BEFORE a commit leaves the machine, not only after a
# push. `make check` is the fast self-correction loop; `make check-all` is the
# fuller pre-push gate.

GOLANGCI_LINT_VERSION := v2.13.1
GREMLINS_VERSION      := v0.6.0
COVERAGE_THRESHOLD    := 90
COVERPKG              := ./internal/domain/...,./internal/application/...
# The per-PR mutation loop, kept in sync with the `mutation-fast` CI job (which runs `make mutation`).
# Every domain package that passes .gremlins.yaml's thresholds on its own is mutated separately, so a weak
# package cannot hide behind a strong one; the stateful aggregates (aisle, site, slot, zone) are measured by
# their model-based tests. travel (class B, Dijkstra tie-break survivors, MUTATION.md) is only in the final
# whole-layer run, which keeps the historical aggregate gate.
MUTATION_FAST_PKGS    := ./internal/domain/aisle ./internal/domain/placement ./internal/domain/shared ./internal/domain/site ./internal/domain/slot ./internal/domain/structure ./internal/domain/zone

.DEFAULT_GOAL := help
.PHONY: help build vet fmt fmt-check lint test coverage integration bdd contract arch-test mutation vuln check check-all

help: ## Print the available targets
	@echo "facility-layout — make targets"
	@echo ""
	@echo "  help          print this list (default target)"
	@echo "  build         go build ./..."
	@echo "  vet           go vet ./..."
	@echo "  fmt           gofmt -w . (formats in place)"
	@echo "  fmt-check     fail if any file is not gofmt-clean"
	@echo "  lint          golangci-lint run ./... (pin: $(GOLANGCI_LINT_VERSION))"
	@echo "  test          go test ./... -race (unit + httptest + bdd; no DB needed)"
	@echo "  coverage      coverage run + $(COVERAGE_THRESHOLD)% gate over domain+application"
	@echo "  integration   go test -tags=integration ./... -race (testcontainers; needs only Docker)"
	@echo "  bdd           go test ./... -run TestFeatures -v (godog acceptance suite)"
	@echo "  contract      scripts/contract-test.sh (Schemathesis vs apis/openapi.yaml;"
	@echo "                boots the service against real Postgres + Kafka (set"
	@echo "                DATABASE_URL and KAFKA_BROKERS; docker compose up -d --wait);"
	@echo "                needs st: pip install"
	@echo "                'schemathesis==4.28.0')"
	@echo "  arch-test     go test ./internal/architecture/... -v (arch-go fitness tests)"
	@echo "  mutation      gremlins per domain package, then ./internal/domain (same as CI mutation-fast)"
	@echo "  vuln          govulncheck ./... (supply-chain sensor)"
	@echo "  prop           property tests (rapid) at 1000 checks per property"
	@echo "  fuzz-smoke     every Fuzz* target for $(FUZZTIME) each (CI prop-fuzz job; not in check)"
	@echo "  check         FAST pre-commit bundle: fmt-check vet build lint test"
	@echo "  check-all     check + coverage arch-test bdd (pre-push gate)"

build: ## go build ./...
	go build ./...

vet: ## go vet ./...
	go vet ./...

fmt: ## gofmt -w .
	gofmt -w .

fmt-check: ## fail if gofmt -l . is non-empty
	@files=$$(gofmt -l .); \
	if [ -n "$$files" ]; then \
		echo "gofmt: the following files are not formatted:"; \
		echo "$$files"; \
		echo "run 'make fmt' to fix them"; \
		exit 1; \
	fi; \
	echo "gofmt: clean"

lint: ## golangci-lint run ./...
	@if ! command -v golangci-lint >/dev/null 2>&1; then \
		echo "golangci-lint is not installed."; \
		echo "install the version CI pins with:"; \
		echo "  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)"; \
		exit 1; \
	fi
	golangci-lint run ./...

test: ## go test ./... -race
	go test ./... -race

# The ONLY definition of the coverage scope and gate: the CI `test` job runs
# `make coverage` (gap 16d). Harness repo_lint rule R11 (coverage-scope)
# forbids a workflow running `go test -coverpkg=...` itself, so the package
# set cannot drift again. Change the scope or threshold here only.
coverage: ## coverage run + gate, identical to the CI test job
	go test ./... -race -coverprofile=coverage.out -coverpkg=$(COVERPKG)
	@COVERAGE=$$(go tool cover -func=coverage.out | awk '/^total:/ {print $$3}' | tr -d '%'); \
	echo "Coverage: $${COVERAGE}% (gate: $(COVERAGE_THRESHOLD)%, scope: $(COVERPKG))"; \
	if [ -n "$$GITHUB_STEP_SUMMARY" ]; then \
		echo "### Coverage: $${COVERAGE}% (gate: $(COVERAGE_THRESHOLD)%, scope: \`$(COVERPKG)\`)" >> "$$GITHUB_STEP_SUMMARY"; \
	fi; \
	if awk -v c="$$COVERAGE" -v t="$(COVERAGE_THRESHOLD)" 'BEGIN { exit !(c < t) }'; then \
		echo "::error::coverage $${COVERAGE}% is below the $(COVERAGE_THRESHOLD)% gate"; \
		exit 1; \
	fi

integration: ## build-tagged integration tests — testcontainers boots its own Postgres/Kafka (needs only Docker)
	go test -tags=integration ./... -race -count=1

bdd: ## godog/Gherkin acceptance suite
	go test ./... -run TestFeatures -v

# Property-based contract tests against apis/openapi.yaml — mirrors the
# `contract` CI job. Not part of check/check-all (needs Python tooling
# installed); CI runs it as its own job on every push and PR.
contract: ## scripts/contract-test.sh (Schemathesis property-based contract tests)
	./scripts/contract-test.sh

arch-test: ## arch-go hexagonal fitness tests
	go test ./internal/architecture/... -v

mutation: ## gremlins per domain package, then the whole layer, honouring .gremlins.yaml (the CI mutation-fast job)
	@if ! command -v gremlins >/dev/null 2>&1; then \
		echo "gremlins is not installed."; \
		echo "install the version CI pins with:"; \
		echo "  go install github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)"; \
		exit 1; \
	fi
	@for p in $(MUTATION_FAST_PKGS); do \
		echo "== gremlins unleash $$p"; \
		gremlins unleash "$$p" || exit 1; \
	done
	gremlins unleash ./internal/domain

vuln: ## govulncheck ./...
	@if ! command -v govulncheck >/dev/null 2>&1; then \
		echo "govulncheck is not installed."; \
		echo "install it with:"; \
		echo "  go install golang.org/x/vuln/cmd/govulncheck@v1.10.0"; \
		exit 1; \
	fi
	govulncheck ./...

# --- property-based and fuzz tests (harness-template v4, fleet rule property-and-fuzz-testing) ---------
# Property tests use pgregory.net/rapid (`rapid.Check`, `rapid.T.Repeat`); fuzz tests are native Go `Fuzz*`.
# Both already run under `make test` (rapid at its default 100 checks, fuzz targets on their committed seed
# corpus), so these two targets only turn the volume up.
FUZZTIME ?= 10s
prop: ## property tests at 1000 checks per property (only the packages that import rapid)
	GO=$(GO) ./scripts/prop.sh 1000

fuzz-smoke: ## every Fuzz* target for $(FUZZTIME) each (the CI prop-fuzz job and the nightly run this)
	GO=$(GO) ./scripts/fuzz-smoke.sh $(FUZZTIME)

check: fmt-check vet build lint test ## FAST pre-commit bundle
	@echo "make check: OK"

check-all: check coverage arch-test bdd ## fuller pre-push gate (still no DB, no mutation)
	@echo "make check-all: OK"

# --- agent harness (harness-template v3) -----------------------------------
.PHONY: check-fast guide-lint harness-test
# Fast local gate used by the agent Stop hook: format, vet, fitness tests, and the tests of
# the packages changed vs HEAD. The full gate stays `make check` / `make check-all`.
check-fast: fmt-check vet arch-test
	@pkgs="$$(python3 scripts/harness/hook.py changed-pkgs)"; \
	if [ -n "$$pkgs" ]; then go test $$pkgs; else echo "check-fast: no changed Go packages"; fi

guide-lint: ## lint agent guides: skills load, references resolve, context budget
	python3 scripts/harness/guide_lint.py

harness-test: ## unit-test the agent hooks (pre/post/stop)
	python3 scripts/harness/test_hook.py
	python3 scripts/harness/test_red_issue.py
	python3 scripts/harness/test_contract_hooks.py
