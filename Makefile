# Project metadata
NAME     := qm
VERSION  := $(shell git describe --tags --abbrev=0 2>/dev/null || echo "dev")
BUILT_BY ?= DemiCloud

# Install destination
PREFIX  ?= $(HOME)/.local
BINDIR  ?= $(PREFIX)/bin

# Base linker flags (dev builds — version only)
LDFLAGS := -X github.com/demicloud/quartermaster/internal/version.Version=$(VERSION)

# Release linker flags (strip + trim + full metadata)
RELEASE_LDFLAGS := $(LDFLAGS) -s -w \
	-X github.com/demicloud/quartermaster/internal/version.Commit=$(shell git rev-parse --short HEAD 2>/dev/null || echo "none") \
	-X github.com/demicloud/quartermaster/internal/version.BuildDate=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ") \
	-X github.com/demicloud/quartermaster/internal/version.BuiltBy=$(BUILT_BY)

# Shared release, clean and help targets from DemiBase
CMDS            := $(NAME) $(NAME)-ui
PLATFORMS       := linux/amd64 linux/arm64 darwin/arm64
ASSET_VERSION   := _$(VERSION)

.PHONY: build test vet lint install

build: ## Development build → build/qm
	mkdir -p build
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o build/$(NAME) ./cmd/qm/
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o build/$(NAME)-ui ./cmd/qm-ui/

test: ## Run the test suite
	go test -count=1 ./...

vet: ## Run go vet static analysis
	go vet ./...

lint: vet ## gofmt check, windows vet, golangci-lint when installed
	@out=$$(gofmt -l .); [ -z "$$out" ] || { echo "gofmt:"; echo "$$out"; exit 1; }
	GOOS=windows go vet ./...
	@command -v golangci-lint >/dev/null && golangci-lint run ./... || echo "golangci-lint not installed; skipped"

install: build ## Copy build/qm to $(DESTDIR)$(BINDIR)
	install -D -m 0755 build/$(NAME) $(DESTDIR)$(BINDIR)/$(NAME)
	@echo "Binary installed to $(DESTDIR)$(BINDIR)/$(NAME)."

# Windows ships only the GUI (native qm on Windows is later); windowsgui hides the console,
# so qm-ui calls AttachConsole for --help/--version.
.PHONY: release-windows
release-windows: release ## release plus qm-ui.exe (windowsgui), SBOM and refreshed checksums
	out=dist/$(NAME)-ui$(ASSET_VERSION)_windows_amd64; \
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(RELEASE_LDFLAGS) -H=windowsgui" -o $$out.exe ./cmd/$(NAME)-ui && \
	go run $(CYCLONEDX) bin -json -licenses -noserial -version "$(VERSION)" -output $$out.cdx.json $$out.exe
	cd dist && rm -f checksums.txt && sha256sum * > checksums.txt

DEMIBASE := github.com/DemiCloud/DemiBase
include $(shell go mod download $(DEMIBASE) && go list -m -f '{{.Dir}}' $(DEMIBASE))/mk/release.mk
