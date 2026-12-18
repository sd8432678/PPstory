.PHONY: build run test vet fmt

build:
	go build -trimpath -ldflags "-X main.version=0.1.0-dev" -o bin/ppstory-server ./cmd/server

run:
	go run ./cmd/server -config config/config.json

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .
