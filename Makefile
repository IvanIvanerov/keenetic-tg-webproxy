SHELL := /usr/bin/env bash
GO ?= go
VERSION ?= 0.2.0
BIN_DIR := dist

.PHONY: all build fmt fmt-check vet test ci shellcheck python-check clean

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION)" \
		-o $(BIN_DIR)/tg-webproxy-ingress ./cmd/tg-webproxy-ingress
	CGO_ENABLED=0 $(GO) build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION)" \
		-o $(BIN_DIR)/tg-webproxy-tui ./cmd/tg-webproxy-tui

fmt:
	gofmt -w cmd internal

fmt-check:
	@test -z "$$(gofmt -l cmd internal)" || { echo "gofmt needed on:"; gofmt -l cmd internal; exit 1; }

vet:
	$(GO) vet ./...

test:
	$(GO) test -race ./...

shellcheck:
	shellcheck scripts/install.sh scripts/uninstall.sh scripts/doctor.sh

python-check:
	python3 -m py_compile tools/mtproto_probe.py tools/webproxy_probe.py
	rm -rf tools/__pycache__

ci: fmt-check vet test shellcheck python-check
	@python3 -m json.tool deploy/config.json.tmpl >/dev/null
	@python3 -m json.tool deploy/profiles.json.tmpl >/dev/null
	@echo "CI checks passed"

clean:
	rm -rf $(BIN_DIR) tools/__pycache__
