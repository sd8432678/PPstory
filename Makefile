.PHONY: build run test vet fmt

# 版本号可在构建时覆盖：make build VERSION=0.6.0-stage2b
VERSION ?= 0.6.0-stage2b
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -X main.version=$(VERSION) -X main.revision=$(REVISION)

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/ppstory-server ./cmd/server

run:
	go run ./cmd/server -config config/config.json

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .
