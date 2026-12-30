VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test test-go test-web build build-web build-linux run-mock dev-go dev-web clean

test: test-go test-web

test-go:
	go test -race -v ./...

test-web:
	npm --prefix web run typecheck
	npm --prefix web run build

build-web:
	npm --prefix web run build

build: build-web
	mkdir -p bin
	go build -trimpath -ldflags="$(LDFLAGS)" -o bin/q8528board ./cmd/q8528board

build-linux: build-web
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/q8528board-linux-amd64 ./cmd/q8528board

run-mock: build
	./bin/q8528board --mock --addr :8528

dev-go:
	go run ./cmd/q8528board --mock --addr :8528

dev-web:
	npm --prefix web run dev

clean:
	rm -rf bin
	find web/dist -mindepth 1 ! -name '.keep' -delete
