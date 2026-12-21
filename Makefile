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

# Target platforms for `make release`
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64

.PHONY: build test vet install release clean help

build: ## Development build → build/qm
	mkdir -p build
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o build/$(NAME) ./cmd/qm/
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o build/$(NAME)-ui ./cmd/qm-ui/

test: ## Run the test suite
	go test -count=1 ./...

vet: ## Run go vet static analysis
	go vet ./...

install: build ## Copy build/qm to $(DESTDIR)$(BINDIR)
	install -D -m 0755 build/$(NAME) $(DESTDIR)$(BINDIR)/$(NAME)
	@echo "Binary installed to $(DESTDIR)$(BINDIR)/$(NAME)."

release: clean ## Stripped, trimpath, multi-arch binaries + checksums → dist/
	mkdir -p dist
	@set -e; for platform in $(PLATFORMS); do \
		OS=$$(echo $$platform | cut -d/ -f1); \
		ARCH=$$(echo $$platform | cut -d/ -f2); \
		for bin in $(NAME) $(NAME)-ui; do \
			echo "building $$bin $$OS/$$ARCH"; \
			GOOS=$$OS GOARCH=$$ARCH CGO_ENABLED=0 go build -trimpath \
				-ldflags "$(RELEASE_LDFLAGS)" \
				-o dist/$${bin}_$(VERSION)_$${OS}_$${ARCH} ./cmd/$$bin/; \
		done; \
	done
	@echo "==> Checksums"
	cd dist && sha256sum * > checksums.txt && cat checksums.txt

clean: ## Remove build/ and dist/
	rm -rf build dist

help: ## Show this help message
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make \033[36m<target>\033[0m\n\nTargets:\n"} \
	     /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
