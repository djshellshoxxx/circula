# Circula build, test and release targets. Run `make help` for the list.
GO        ?= go
VERSION   ?= dev
COMMIT    := $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
DATE      := $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
LDFLAGS   := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
BIN       := bin/circula
export CGO_ENABLED ?= 0

.PHONY: help build test test-race vet fmt-check lint vuln actions-check hygiene traceability traceability-check release-gate restore-drill check e2e e2e-install load contract protocol-conformance release-local clean

help:
	@echo "build          build $(BIN) for the host (CGO_ENABLED=0, -trimpath)"
	@echo "test           go test ./..."
	@echo "test-race      go test -race ./... (needs cgo)"
	@echo "vet            go vet ./..."
	@echo "fmt-check      fail if gofmt would change files"
	@echo "lint           golangci-lint run"
	@echo "vuln           vulnerability gate: called findings fail, uncalled warn, waivers in .github/vuln-waivers.json (needs network)"
	@echo "actions-check  workflow action pin and permission checks"
	@echo "traceability   regenerate docs/TRACEABILITY.md from docs/specs and the source tree (QA-042)"
	@echo "traceability-check  fail if docs/TRACEABILITY.md is out of date"
	@echo "check          everything CI runs except the release build"
	@echo "contract       validate the JSON API against docs/api/openapi.yaml (also part of test)"
	@echo "protocol-conformance  run cross-language protocol conformance and Rust/WASM SDK verification"
	@echo "e2e            build the binary, then axe-core accessibility and keyboard tests in headless Chromium (needs node; see docs/qa/E2E.md)"
	@echo "load           concurrent-trade load test (CIRCULA_LOAD=1), prints throughput and latency"
	@echo "release-local  package all OPS-003 targets into bin/dist (VERSION=v1.2.3)"
	@echo "clean          remove bin/"

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/circula

test:
	$(GO) test -count=1 ./...

test-race: export CGO_ENABLED = 1
test-race:
	CGO_ENABLED=1 $(GO) test -race -count=1 -timeout=30m ./...

vet:
	$(GO) vet ./...

fmt-check:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "needs gofmt:"; echo "$$unformatted"; exit 1; fi

lint:
	golangci-lint run

vuln:
	python3 scripts/check_govulncheck.py

hygiene:
	scripts/check-hygiene.sh

release-gate:
	scripts/release-gate.sh

restore-drill:
	scripts/restore-drill-full.sh

actions-check:
	scripts/check-action-pins.sh

traceability:
	$(GO) run ./scripts/traceability -head "$$(git rev-parse --short HEAD)" -o docs/TRACEABILITY.md

traceability-check:
	$(GO) run ./scripts/traceability -check -o docs/TRACEABILITY.md

check: fmt-check vet test-race lint vuln actions-check hygiene traceability-check

contract:
	$(GO) test -count=1 -run TestAPIMatchesOpenAPI -v ./internal/contract

protocol-conformance:
	bash scripts/run-protocol-conformance.sh --with-rust

# E2E needs Node 20+ and a Chromium (CHROMIUM_PATH, default /opt/pw-browsers). It is not part of `make check`.
e2e-install:
	cd e2e && PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci

e2e: build e2e-install
	cd e2e && CIRCULA_BIN=$(CURDIR)/$(BIN) npx playwright test

load:
	CIRCULA_LOAD=1 $(GO) test -count=1 -v -run LoadConcurrentTrades ./internal/service

release-local:
	VERSION=$(VERSION) OUT=bin/dist GO=$(GO) scripts/package-release.sh

clean:
	rm -rf bin/
