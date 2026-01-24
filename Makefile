GO ?= go

# Detect Go bin directory portably
GOBIN := $(shell go env GOBIN)
ifeq ($(GOBIN),)
	GOBIN := $(shell go env GOPATH)/bin
endif

BINARY := chromerang
BUILD_DIR := ./build
COVERAGE_DIR := ./coverage

# Enable SQLite FTS5 for full-text search
export CGO_CFLAGS := -DSQLITE_ENABLE_FTS5

.PHONY: all build test fmt fmt-check vet revive gosec lint clean coverage install deps

all: lint test build

build:
	@mkdir -p $(BUILD_DIR)
	$(GO) build -mod=mod -tags sqlite_fts5 -o $(BUILD_DIR)/$(BINARY) ./cmd/chromerang

install:
	$(GO) install -mod=mod -tags sqlite_fts5 ./cmd/chromerang

test:
	$(GO) test -mod=mod -tags sqlite_fts5 -race -v ./...

coverage:
	@mkdir -p $(COVERAGE_DIR)
	$(GO) test -mod=mod -tags sqlite_fts5 -race -coverprofile=$(COVERAGE_DIR)/coverage.out -covermode=atomic ./...
	$(GO) tool cover -html=$(COVERAGE_DIR)/coverage.out -o $(COVERAGE_DIR)/coverage.html
	@$(GO) tool cover -func=$(COVERAGE_DIR)/coverage.out | grep total | awk '{print "Total coverage: " $$3}'

clean:
	rm -rf $(BUILD_DIR) $(COVERAGE_DIR)
	$(GO) clean -cache -testcache

deps:
	$(GO) mod tidy
	$(GO) mod download

# Format all Go files
fmt:
	@echo "Formatting Go files..."
	@$(GO) fmt ./...
	@echo "✅ All files formatted"

# Check if files need formatting (for CI)
fmt-check:
	@echo "Checking Go file formatting..."
	@test -z "$$(gofmt -l .)" || (echo "❌ Files need formatting. Run 'make fmt'" && gofmt -l . && exit 1)
	@echo "✅ All files properly formatted"

# Run go vet on the codebase
vet:
	@echo "Running go vet..."
	@$(GO) vet -mod=mod ./...
	@echo "✅ go vet passed"

# Run revive linter
revive:
	@echo "Running revive linter..."
	@if [ ! -f $(GOBIN)/revive ]; then \
		echo "revive not found. Installing..."; \
		$(GO) install -mod=mod github.com/mgechev/revive@latest; \
	fi
	@$(GOBIN)/revive ./...
	@echo "✅ Revive passed - no issues found!"

# Run security scanner
gosec:
	@echo "Running security scanner (gosec)..."
	@if [ ! -f $(GOBIN)/gosec ]; then \
		echo "gosec not found. Installing..."; \
		$(GO) install -mod=mod github.com/securego/gosec/v2/cmd/gosec@latest; \
	fi
	@GOFLAGS=-mod=mod $(GOBIN)/gosec ./...
	@echo "✅ Security scan passed - no issues found!"

lint: fmt-check vet revive gosec
