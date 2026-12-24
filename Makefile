.PHONY: sqlc sqlc-verify openapi build-server build-agent web-codegen web-build test test-race vet lint

SQLC ?= go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest
SERVER_BIN ?= bin/oasis-server
AGENT_BIN ?= bin/oasis-agent-linux-amd64

sqlc:
	$(SQLC) generate -f internal/store/sqlc.yaml

sqlc-verify:
	$(SQLC) compile -f internal/store/sqlc.yaml
	$(SQLC) vet -f internal/store/sqlc.yaml

openapi:
	go run ./cmd/server openapi -out openapi.json

web-codegen:
	cd apps/web && npm run codegen

web-build:
	cd apps/web && npm run typecheck && npm test && npm run build

build-server:
	CGO_ENABLED=0 go build -o $(SERVER_BIN) ./cmd/server

build-agent:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(AGENT_BIN) ./cmd/agent

test:
	go test -v ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...
