.PHONY: dev dev-api dev-web build-web build-go build test clean

BINARY := bin/payabase

dev-api:
	go run ./cmd/payabase

dev-web:
	cd web && npm run dev

build-web:
	cd web && npm run build

build-go:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/payabase

# Build frontend and embed it into one standalone Go binary.
build: build-web build-go

test:
	go test -race -v ./...

clean:
	rm -rf bin/ internal/webui/dist/*
	touch internal/webui/dist/.keep
