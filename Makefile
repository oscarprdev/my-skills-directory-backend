-include .env
export

.PHONY: install dev test

install:
	go mod download

dev:
	go run ./cmd/server

test:
	go vet ./cmd/... ./internal/... && go test ./cmd/... ./internal/...
