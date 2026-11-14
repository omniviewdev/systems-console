SHELL := /bin/sh
export GOWORK := off
export GOTOOLCHAIN := local

GO ?= go
GOLANGCI_VERSION := v2.15.0
GOLANGCI := .tools/golangci-lint

.PHONY: build test lint fmt fmt-check check tools clean

build:
	$(GO) build -trimpath -o dist/systems-console ./cmd/systems-console

test:
	$(GO) test -race ./...

lint: $(GOLANGCI)
	$(GOLANGCI) run ./...

fmt: $(GOLANGCI)
	$(GOLANGCI) fmt

fmt-check: $(GOLANGCI)
	$(GOLANGCI) fmt --diff

check: fmt-check lint test build

tools: $(GOLANGCI)

$(GOLANGCI):
	mkdir -p .tools
	GOBIN="$(CURDIR)/.tools" $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)

clean:
	rm -rf dist
