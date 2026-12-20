.DEFAULT_GOAL := tui

.PHONY: tui desktop desktop-run desktop-gio desktop-gio-run run dev build size install install-desktop run-bin clean test test-architecture test-architecture-desktop test-desktop test-desktop-gio test-race test-e2e test-install bench bench-cpu bench-mem fmt vet lint deadcode tag tag-push help

# Binary configuration
BIN_DIR := bin
BIN_NAME := protonman
BINARY := $(BIN_DIR)/$(BIN_NAME)
DESKTOP_GIO_BINARY := $(BIN_DIR)/protonman-desktop-gio
DESKTOP_DATA_HOME ?= $(or $(XDG_DATA_HOME),$(HOME)/.local/share)
DESKTOP_APP_ID := dev.protonman.desktop
INSTALL_DIR ?= $(HOME)/.local/bin
INSTALL_BINARY := $(INSTALL_DIR)/$(BIN_NAME)
GO_SOURCES := $(shell find cmd internal pkg -type f -name '*.go' ! -name '*_test.go')
VERSION ?= $(shell git describe --tags --always --dirty --match 'v[0-9]*' 2>/dev/null || echo dev)
VERSION_LDFLAGS := -X github.com/phongsathornpt/protonman/internal/base/buildinfo.version=$(VERSION)
DEFAULT_LDFLAGS ?= -s -w
BUILD_LDFLAGS := $(strip $(DEFAULT_LDFLAGS) $(LDFLAGS) $(VERSION_LDFLAGS))
DESKTOP_LDFLAGS := $(strip $(BUILD_LDFLAGS) -X gioui.org/app.ID=$(DESKTOP_APP_ID))
VERSION_KEY := $(subst /,_,$(VERSION))
VERSION_STAMP := $(BIN_DIR)/.version-$(VERSION_KEY)
GO_TMPDIR ?= $(HOME)/.cache/protonman/tmp
GO_ENV := GOTMPDIR="$(GO_TMPDIR)"

## tui: Run Protonman TUI from the cached binary (default)
tui: run

## desktop: Build the Gio desktop client
desktop: $(DESKTOP_GIO_BINARY)

## desktop-run: Build and run the Gio desktop client against the local CLI
desktop-run: $(BINARY) $(DESKTOP_GIO_BINARY)
	PROTONMAN_BINARY="$(abspath $(BINARY))" ./$(DESKTOP_GIO_BINARY)

## desktop-gio: Alias for the Gio desktop client
desktop-gio: desktop

## desktop-gio-run: Alias for the Gio desktop run target
desktop-gio-run: desktop-run

## run: Build Protonman only when sources changed, then run it
run: $(BINARY)
	./$(BINARY)

## dev: Run Protonman through go run (always invokes the Go toolchain)
dev:
	@mkdir -p "$(GO_TMPDIR)"
	$(GO_ENV) go run -ldflags "$(BUILD_LDFLAGS)" ./cmd/protonman

## build: Build the protonman binary when sources or resolved version changed
build: $(BINARY)

## size: Report release-style CLI size; set SIZE_INCLUDE_DESKTOP=1 to include desktop
size:
	./scripts/report_binary_size.sh

$(VERSION_STAMP):
	@mkdir -p "$(BIN_DIR)"
	@rm -f "$(BIN_DIR)"/.version-*
	@touch "$@"

$(BINARY): $(GO_SOURCES) go.mod go.sum Makefile $(VERSION_STAMP)
	@mkdir -p $(BIN_DIR) "$(GO_TMPDIR)"
	$(GO_ENV) go build -trimpath -ldflags "$(BUILD_LDFLAGS)" -o $(BINARY) ./cmd/protonman

$(DESKTOP_GIO_BINARY): $(GO_SOURCES) go.mod go.sum Makefile $(VERSION_STAMP)
	@mkdir -p $(BIN_DIR) "$(GO_TMPDIR)"
	$(GO_ENV) go build -tags desktop -trimpath -ldflags "$(DESKTOP_LDFLAGS)" -o $(DESKTOP_GIO_BINARY) ./cmd/protonman-desktop-gio

## install: Build from the current source tree and install into ~/.local/bin by default
install: build
	@mkdir -p "$(INSTALL_DIR)"
	install -m 0755 "$(BINARY)" "$(INSTALL_BINARY)"
	@printf 'installed %s (%s)\n' "$(INSTALL_BINARY)" "$$($(INSTALL_BINARY) --version)"

## install-desktop: Build and install the Gio desktop app with its bundled runtime and launcher
install-desktop: build desktop
	@mkdir -p "$(INSTALL_DIR)/libexec"
	install -m 0755 "$(BINARY)" "$(INSTALL_DIR)/libexec/protonman"
	install -m 0755 "$(DESKTOP_GIO_BINARY)" "$(INSTALL_DIR)/protonman-desktop-gio"
	@printf '%s\n' '#!/bin/sh' 'set -eu' 'root=$$(CDPATH= cd -- "$$(dirname -- "$$0")" && pwd)' 'export PROTONMAN_BINARY="$${PROTONMAN_BINARY:-$$root/libexec/protonman}"' 'exec "$$root/protonman-desktop-gio" "$$@"' > "$(INSTALL_DIR)/protonman-desktop"
	@chmod 0755 "$(INSTALL_DIR)/protonman-desktop"
ifeq ($(shell uname -s),Linux)
	@mkdir -p "$(DESKTOP_DATA_HOME)/applications" "$(DESKTOP_DATA_HOME)/icons/hicolor/scalable/apps"
	@exec_path="$(INSTALL_DIR)/protonman-desktop"; \
		escaped=$$(printf '%s' "$$exec_path" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e 's/`/\\`/g' -e 's/\$$/\\\$$/g'); \
		while IFS= read -r line || [ -n "$$line" ]; do \
			case "$$line" in \
			Exec=*) printf 'Exec="%s"\n' "$$escaped" ;; \
			TryExec=*) ;; \
			*) printf '%s\n' "$$line" ;; \
			esac; \
		done < packaging/linux/$(DESKTOP_APP_ID).desktop > "$(DESKTOP_DATA_HOME)/applications/$(DESKTOP_APP_ID).desktop"
	@install -m 0644 packaging/linux/$(DESKTOP_APP_ID).svg "$(DESKTOP_DATA_HOME)/icons/hicolor/scalable/apps/$(DESKTOP_APP_ID).svg"
endif
	@printf 'installed %s (%s)\n' "$(INSTALL_DIR)/protonman-desktop" "$$($(INSTALL_DIR)/protonman-desktop --version)"

## run-bin: Alias for run
run-bin: run

## test: Run the complete repository test suite
test:
	go test ./...

## test-architecture: Run architecture and SDK ownership regression guards
test-architecture:
	go test ./test/architecture/...
	go test ./pkg/proton-sdk/...

## test-architecture-desktop: Run architecture guards with the Gio desktop client visible
test-architecture-desktop:
	go test -tags desktop ./test/architecture/...

## test-desktop: Run the Gio desktop frontend tests (build-tag gated)
test-desktop:
	go test -tags desktop ./internal/feature/desktop ./internal/adapter/in/desktop/gioui/... ./cmd/protonman-desktop-gio ./test/e2e/...

## test-desktop-gio: Alias for the Gio desktop tests
test-desktop-gio: test-desktop

## test-race: Run all tests with race detector
test-race:
	go test -race ./...

## test-e2e: Run end-to-end tests
test-e2e:
	go test -v ./test/e2e/...

## test-install: Run offline installer integration tests
test-install:
	./test/install/install_test.sh

## bench: Run all benchmarks with memory allocation profiling
bench:
	go test -run=^$$ -bench=. -benchmem ./...

## bench-cpu: Run benchmarks with CPU profiling to cpu.pprof
bench-cpu:
	go test -run=^$$ -bench=. -benchmem -cpuprofile=cpu.pprof ./internal/core/permission/...

## bench-mem: Run benchmarks with memory profiling to mem.pprof
bench-mem:
	go test -run=^$$ -bench=. -benchmem -memprofile=mem.pprof ./internal/core/permission/...

## fmt: Format all Go source files
fmt:
	gofmt -w .

## vet: Run go vet linter
vet:
	go vet ./...

## lint: Check formatting and vet code
lint: vet
	@test -z "$$(gofmt -l .)" || (echo "Unformatted files exist:" && gofmt -l . && exit 1)

## deadcode: Report unreachable functions with pinned x/tools deadcode (advisory)
deadcode:
	go run golang.org/x/tools/cmd/deadcode@v0.51.0 -tags=desktop -test ./...

## clean: Remove built binaries
clean:
	rm -rf $(BIN_DIR)

## tag: Create an annotated release tag (usage: make tag TAG=v1.2.3)
tag:
	@test -n "$(TAG)" || (echo "TAG is required, e.g. make tag TAG=v1.2.3" >&2; exit 1)
	@printf '%s\n' "$(TAG)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?$$' || (echo "invalid release tag: $(TAG)" >&2; exit 1)
	@test -z "$$(git status --porcelain)" || (echo "working tree must be clean before tagging" >&2; exit 1)
	@! git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null || (echo "tag already exists: $(TAG)" >&2; exit 1)
	git tag -a "$(TAG)" -m "Protonman $(TAG)"
	@echo "created tag $(TAG)"

## tag-push: Push an existing release tag to origin (usage: make tag-push TAG=v1.2.3)
tag-push:
	@test -n "$(TAG)" || (echo "TAG is required, e.g. make tag-push TAG=v1.2.3" >&2; exit 1)
	@git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null || (echo "local tag does not exist: $(TAG)" >&2; exit 1)
	git push origin "$(TAG)"

## help: Display this help message
help:
	@echo "Protonman - Go Coding Agent"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'
