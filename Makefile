.DEFAULT_GOAL := tui

.PHONY: tui desktop desktop-run templ-generate native-term-macos desktop-wails-app run dev build size install install-desktop clean test test-architecture test-architecture-desktop test-desktop test-race test-e2e test-install bench bench-cpu bench-mem fmt vet vet-desktop lint deadcode tag tag-push help

# Binary configuration
BIN_DIR := bin
BIN_NAME := protonman
BINARY := $(BIN_DIR)/$(BIN_NAME)
DESKTOP_BINARY := $(BIN_DIR)/protonman-desktop
ifeq ($(shell uname -s),Linux)
DESKTOP_BUILD_TAGS ?= desktop_wails,production,gtk3
DESKTOP_TEST_TAGS ?= desktop_wails,gtk3
else
DESKTOP_BUILD_TAGS ?= desktop_wails,production
DESKTOP_TEST_TAGS ?= desktop_wails
endif
DESKTOP_DATA_HOME ?= $(or $(XDG_DATA_HOME),$(HOME)/.local/share)
DESKTOP_APP_ID := dev.protonman.desktop
INSTALL_DIR ?= $(HOME)/.local/bin
INSTALL_BINARY := $(INSTALL_DIR)/$(BIN_NAME)
GO_SOURCES := $(shell find apps packages -type f -name '*.go' ! -name '*_test.go')
VERSION ?= $(shell git describe --tags --always --dirty --match 'v[0-9]*' 2>/dev/null || echo dev)
VERSION_LDFLAGS := -X github.com/phongsathornpt/protonman/packages/shared/buildinfo.version=$(VERSION)
DEFAULT_LDFLAGS ?= -s -w
BUILD_LDFLAGS := $(strip $(DEFAULT_LDFLAGS) $(LDFLAGS) $(VERSION_LDFLAGS))
VERSION_KEY := $(subst /,_,$(VERSION))
VERSION_STAMP := $(BIN_DIR)/.version-$(VERSION_KEY)
GO_TMPDIR ?= $(HOME)/.cache/protonman/tmp
GO_ENV := GOTMPDIR="$(GO_TMPDIR)"
ifeq ($(shell uname -s),Darwin)
SWIFT_RUNTIME_LDFLAGS := $(shell swiftc -print-target-info 2>/dev/null | sed -n 's/^[[:space:]]*"\([^"]*\/swift\/macosx\)".*/-L\1/p' | sort -u | tr '\n' ' ')
DESKTOP_CGO_ENV := CGO_LDFLAGS="$(strip $(CGO_LDFLAGS) $(SWIFT_RUNTIME_LDFLAGS))"
endif

## tui: Run Protonman TUI from the cached binary (default)
tui: run

## native-term-macos: Build SwiftTerm native NSView bridge static library on macOS
native-term-macos:
ifeq ($(shell uname -s),Darwin)
	@cd apps/desktop/native/macos/ProtonTermBridge && swift build -c release && \
		mkdir -p .build/lib && \
		cp "$$(swift build -c release --show-bin-path)/libProtonTermBridge.a" .build/lib/libProtonTermBridge.a
endif

## desktop: Build the Wails v3.1 desktop client (protonman-desktop)
desktop: templ-generate native-term-macos $(DESKTOP_BINARY)

## desktop-run: Build and run the Wails v3.1 desktop client against the local CLI
desktop-run: $(BINARY) desktop
	PROTONMAN_BINARY="$(abspath $(BINARY))" ./$(DESKTOP_BINARY)

## templ-generate: Generate Go code for Wails v3.1 Templ views
templ-generate:
	cd apps/desktop && templ generate ./internal/wails/views/...

## desktop-wails-app: Package the Wails v3.1 desktop client as a macOS .app bundle
desktop-wails-app: desktop build
	@test "$$(uname -s)" = "Darwin" || { echo "desktop-wails-app is supported on macOS only"; exit 1; }
	@rm -rf "$(BIN_DIR)/Protonman.app"
	@mkdir -p "$(BIN_DIR)/Protonman.app/Contents/MacOS/libexec" "$(BIN_DIR)/Protonman.app/Contents/Resources"
	@install -m 0755 "$(DESKTOP_BINARY)" "$(BIN_DIR)/Protonman.app/Contents/MacOS/protonman-desktop"
	@install -m 0755 "$(BINARY)" "$(BIN_DIR)/Protonman.app/Contents/MacOS/libexec/protonman"
	@install -m 0644 apps/desktop/build/assets/Info.plist "$(BIN_DIR)/Protonman.app/Contents/Info.plist"
	@install -m 0644 apps/desktop/packaging/macos/AppIcon.icns "$(BIN_DIR)/Protonman.app/Contents/Resources/AppIcon.icns"
	@printf 'packaged %s\n' "$(BIN_DIR)/Protonman.app"

## run: Build Protonman only when sources changed, then run it
run: $(BINARY)
	./$(BINARY)

## dev: Run Protonman through go run (always invokes the Go toolchain)
dev:
	@mkdir -p "$(GO_TMPDIR)"
	$(GO_ENV) go run -C apps/cli -ldflags "$(BUILD_LDFLAGS)" ./cmd/protonman

## build: Build the protonman binary when sources or resolved version changed
build: $(BINARY)

## size: Report release-style CLI size; set SIZE_INCLUDE_DESKTOP=1 to include desktop
size:
	./scripts/report_binary_size.sh

$(VERSION_STAMP):
	@mkdir -p "$(BIN_DIR)"
	@rm -f "$(BIN_DIR)"/.version-*
	@touch "$@"

$(BINARY): $(GO_SOURCES) apps/cli/go.mod apps/cli/go.sum Makefile $(VERSION_STAMP)
	@mkdir -p $(BIN_DIR) "$(GO_TMPDIR)"
	cd apps/cli && $(GO_ENV) go build -trimpath -ldflags "$(BUILD_LDFLAGS)" -o "$(abspath $(BINARY))" ./cmd/protonman

$(DESKTOP_BINARY): $(GO_SOURCES) apps/desktop/go.mod apps/desktop/go.sum Makefile $(VERSION_STAMP)
	@mkdir -p $(BIN_DIR) "$(GO_TMPDIR)"
	cd apps/desktop && $(GO_ENV) $(DESKTOP_CGO_ENV) go build -tags "$(DESKTOP_BUILD_TAGS)" -trimpath -ldflags "$(BUILD_LDFLAGS)" -o "$(abspath $(DESKTOP_BINARY))" ./cmd/protonman-desktop-wails

## install: Build from the current source tree and install into ~/.local/bin by default
install: build
	@mkdir -p "$(INSTALL_DIR)"
	install -m 0755 "$(BINARY)" "$(INSTALL_BINARY)"
	@printf 'installed %s (%s)\n' "$(INSTALL_BINARY)" "$$($(INSTALL_BINARY) --version)"

## install-desktop: Build and install the Wails v3.1 desktop app with its bundled runtime
install-desktop: build desktop
	@mkdir -p "$(INSTALL_DIR)/libexec"
	install -m 0755 "$(BINARY)" "$(INSTALL_DIR)/libexec/protonman"
	install -m 0755 "$(DESKTOP_BINARY)" "$(INSTALL_DIR)/protonman-desktop"
ifeq ($(shell uname -s),Linux)
	@mkdir -p "$(DESKTOP_DATA_HOME)/applications" "$(DESKTOP_DATA_HOME)/icons/hicolor/scalable/apps"
	@exec_path="$(INSTALL_DIR)/protonman-desktop"; \
		escaped=$$(printf '%s' "$$exec_path" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e 's/`/\\`/g' -e 's/\$$/\\\$$/g' -e 's/%/%%/g'); \
		while IFS= read -r line || [ -n "$$line" ]; do \
			case "$$line" in \
			Exec=*) printf 'Exec="%s"\n' "$$escaped" ;; \
			TryExec=*) ;; \
			*) printf '%s\n' "$$line" ;; \
			esac; \
		done < apps/desktop/packaging/linux/$(DESKTOP_APP_ID).desktop > "$(DESKTOP_DATA_HOME)/applications/$(DESKTOP_APP_ID).desktop"
	@install -m 0644 apps/desktop/packaging/linux/$(DESKTOP_APP_ID).svg "$(DESKTOP_DATA_HOME)/icons/hicolor/scalable/apps/$(DESKTOP_APP_ID).svg"
endif
	@printf 'installed %s (%s)\n' "$(INSTALL_DIR)/protonman-desktop" "$$($(INSTALL_DIR)/protonman-desktop --version)"

## test: Run the default (non-GUI) monorepo test suite
test:
	cd packages/proton-sdk && go test ./...
	cd packages/shared && go test ./...
	cd apps/cli && go test ./...

## test-architecture: Run architecture and SDK ownership regression guards
test-architecture:
	cd apps/cli && go test ./test/architecture/...
	cd packages/proton-sdk && go test ./...
	cd packages/shared && go test ./...

## test-architecture-desktop: Run architecture guards with the Wails v3.1 desktop client visible
test-architecture-desktop: templ-generate
	cd apps/desktop && $(DESKTOP_CGO_ENV) go test -tags "$(DESKTOP_TEST_TAGS)" ./test/architecture/...

## test-desktop: Run the Wails v3.1 + Templ + HTMX v4 desktop tests
test-desktop: templ-generate native-term-macos
	cd apps/desktop && $(DESKTOP_CGO_ENV) go test -tags "$(DESKTOP_TEST_TAGS)" ./cmd/... ./internal/... ./test/...

## test-race: Run all tests with race detector
test-race: native-term-macos
	cd packages/proton-sdk && go test -race ./...
	cd packages/shared && go test -race ./...
	cd apps/cli && go test -race ./...
	cd apps/desktop && $(DESKTOP_CGO_ENV) go test -race -tags "$(DESKTOP_TEST_TAGS)" ./cmd/... ./internal/... ./test/architecture/...

## test-e2e: Run end-to-end tests
test-e2e:
	cd apps/cli && go test -v ./test/e2e/...

## test-install: Run offline installer integration tests
test-install:
	./tests/install/install_test.sh

## bench: Run all benchmarks with memory allocation profiling
bench:
	cd packages/proton-sdk && go test -run=^$$ -bench=. -benchmem ./...
	cd packages/shared && go test -run=^$$ -bench=. -benchmem ./...
	cd apps/cli && go test -run=^$$ -bench=. -benchmem ./...
	cd apps/desktop && $(DESKTOP_CGO_ENV) go test -tags desktop_wails -run=^$$ -bench=. -benchmem ./...

## bench-cpu: Run benchmarks with CPU profiling to cpu.pprof
bench-cpu:
	cd apps/cli && go test -run=^$$ -bench=. -benchmem -cpuprofile="$(abspath cpu.pprof)" ./internal/core/permission/...

## bench-mem: Run benchmarks with memory profiling to mem.pprof
bench-mem:
	cd apps/cli && go test -run=^$$ -bench=. -benchmem -memprofile="$(abspath mem.pprof)" ./internal/core/permission/...

## fmt: Format all Go source files
fmt:
	gofmt -w .

## vet: Run go vet linter across default (non-GUI) modules
vet:
	cd packages/proton-sdk && go vet ./...
	cd packages/shared && go vet ./...
	cd apps/cli && go vet ./...

## vet-desktop: Run go vet linter for the Wails desktop module
vet-desktop:
	cd apps/desktop && $(DESKTOP_CGO_ENV) go vet -tags "$(DESKTOP_TEST_TAGS)" ./...

## lint: Check formatting and vet code
lint: vet
	@test -z "$$(gofmt -l .)" || (echo "Unformatted files exist:" && gofmt -l . && exit 1)

## deadcode: Report unreachable functions with pinned x/tools deadcode (advisory)
deadcode:
	cd apps/cli && go run golang.org/x/tools/cmd/deadcode@v0.51.0 -test ./...
	cd apps/desktop && go run golang.org/x/tools/cmd/deadcode@v0.51.0 -tags=desktop_wails -test ./...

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
