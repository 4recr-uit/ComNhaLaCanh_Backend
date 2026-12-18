.PHONY: test vet build run import-dry migrate test-integration

test:
	go test -v ./...

vet:
	go vet ./...

build:
	go build -o bin/api ./cmd/api
	go build -o bin/import ./cmd/import
	go build -o bin/migrate ./cmd/migrate

run:
	go run ./cmd/api

import-dry:
	go run ./cmd/import -file data/seed.json -dry-run

migrate:
	go run ./cmd/migrate

# TEST_DATABASE_URL must point at a dedicated PostgreSQL test database.
test-integration:
	go test -count=1 -v ./migrations ./internal/auth
