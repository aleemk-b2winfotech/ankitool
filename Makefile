# Common development tasks. Everything here is plain `go` underneath.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Keep in step with .github/workflows/ci.yml.
GOLANGCI_LINT_VERSION := v2.16.0

.PHONY: build install test race cover lint tools fmt tidy clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/ankitool ./cmd/ankitool

install:
	go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/ankitool

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

lint:
	go vet ./...
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	@command -v golangci-lint >/dev/null || (echo "golangci-lint not found: run 'make tools'"; exit 1)
	golangci-lint run

# Installs the linter CI uses into $$(go env GOPATH)/bin.
tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf bin coverage.out
