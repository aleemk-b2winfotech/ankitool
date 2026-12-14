# Common development tasks. Everything here is plain `go` underneath.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build install test race cover lint fmt tidy clean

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
	golangci-lint run

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf bin coverage.out
