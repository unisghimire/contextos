# ContextOS — developer task runner.
#
# The entire core is pure Go standard library with zero third-party
# dependencies, so every target below works with just the Go toolchain, on any
# platform, with CGO disabled. No go.sum, no vendoring, no C compiler.

BINARY  := contextos
PKG     := github.com/unisghimire/contextos
CMD     := ./cmd/contextos
BIN_DIR := bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X '$(PKG)/internal/telemetry.Version=$(VERSION)' \
	-X '$(PKG)/internal/telemetry.Commit=$(COMMIT)' \
	-X '$(PKG)/internal/telemetry.BuildDate=$(DATE)'

GO := go
export CGO_ENABLED ?= 0

.DEFAULT_GOAL := build

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-14s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: ## Build the static binary into ./bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(CMD)

.PHONY: install
install: ## Install the binary into GOBIN
	$(GO) install -trimpath -ldflags "$(LDFLAGS)" $(CMD)

.PHONY: run
run: ## Build and run (use ARGS="index .")
	$(GO) run $(CMD) $(ARGS)

.PHONY: test
test: ## Run tests with the race detector and coverage
	$(GO) test -race -covermode=atomic -coverprofile=coverage.txt ./...

.PHONY: bench
bench: ## Run benchmarks
	$(GO) test -run '^$$' -bench=. -benchmem ./...

.PHONY: vet
vet: ## Run go vet
	$(GO) vet ./...

.PHONY: lint
lint: ## Run golangci-lint (if installed)
	golangci-lint run ./...

.PHONY: fmt
fmt: ## Format all Go source
	gofmt -s -w .

.PHONY: cover
cover: test ## Open the HTML coverage report
	$(GO) tool cover -html=coverage.txt -o coverage.html

.PHONY: docker
docker: ## Build the Docker image
	docker build -t unisghimire/contextos:$(VERSION) -f deployments/Dockerfile .

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf $(BIN_DIR) dist coverage.txt coverage.html

.PHONY: ci
ci: fmt vet test ## Run the local CI gate
