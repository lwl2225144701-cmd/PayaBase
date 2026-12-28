.PHONY: dev build test clean

BINARY := bin/payabase

dev:
	go run ./cmd/payabase

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/payabase

test:
	go test -race -v ./...

clean:
	rm -rf bin/
