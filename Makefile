SHELL := /bin/bash
export GOWORK := off
export GOTOOLCHAIN := local

GO ?= go
PYTHON ?= python3
export GO
GOLANGCI_VERSION := v2.15.0
GOLANGCI := .tools/golangci-lint-$(GOLANGCI_VERSION)$(if $(filter Windows_NT,$(OS)),.exe)
VERSION ?= dev

.PHONY: build brokers bundle release test packaging-test lint fmt fmt-check check tools demo clean

build:
	$(PYTHON) scripts/package.py build

brokers:
	$(PYTHON) scripts/package.py brokers

bundle:
	$(PYTHON) scripts/package.py bundle --version "$(VERSION)"

release:
	$(PYTHON) scripts/package.py release --version "$(VERSION)"

test:
	$(GO) test -mod=readonly -race -count=1 ./...

packaging-test:
	PYTHONDONTWRITEBYTECODE=1 $(PYTHON) -m unittest discover -s scripts -p 'test_*.py'

lint: $(GOLANGCI)
	$(GOLANGCI) run --timeout=10m ./...

fmt: $(GOLANGCI)
	$(GOLANGCI) fmt ./...

fmt-check: $(GOLANGCI)
	@set -euo pipefail; diff=$$($(GOLANGCI) fmt --diff ./...); \
	[[ -z "$$diff" ]] || { printf 'Files need golangci-lint fmt:\n%s\n' "$$diff" >&2; exit 1; }

check: fmt-check lint test packaging-test build

tools: $(GOLANGCI)

$(GOLANGCI):
	bash scripts/tools.sh lint

demo:
	DEMO_TAPE="$(DEMO_TAPE)" bash scripts/demo.sh

clean:
	$(PYTHON) scripts/package.py clean
