BIN := notoolbench
VERSION ?= 0.1.0-dev
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG := github.com/xen0bit/notoolbench/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)
SHELL := /bin/bash

.PHONY: all
all: build

.PHONY: build
build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/notoolbench

.PHONY: install
install:
	CGO_ENABLED=0 go install -trimpath -ldflags="$(LDFLAGS)" ./cmd/notoolbench

.PHONY: test
test:
	go test -race ./...

.PHONY: lint
lint:
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else echo "golangci-lint not found, skipping"; fi

.PHONY: fmt
fmt:
	gofmt -w cmd internal

.PHONY: snapshot
snapshot:
	goreleaser release --snapshot --clean --skip=sign,publish,announce

.PHONY: clean
clean:
	go clean ./...
	$(RM) $(BIN) coverage.out
	$(RM) -r dist

.PHONY: version
version:
	@echo "$(VERSION) ($(COMMIT))"

.PHONY: help
help:
	@echo "make build      build ./notoolbench"
	@echo "make install    go install"
	@echo "make test       Go tests (-race)"
	@echo "make lint       go vet + golangci-lint"
	@echo "make snapshot   goreleaser dry run into dist/"
	@echo "make clean"
