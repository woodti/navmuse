GOFLAGS ?= -p=2
export GOFLAGS
VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

.PHONY: web build test e2e
web:
	cd web && npm ci && npm run build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/navmuse .

test:
	go vet ./...
	go test ./...

e2e: build
	cd e2e && npm test
