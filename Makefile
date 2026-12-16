.PHONY: test vet build run import-dry

test:
	go test -v ./...

vet:
	go vet ./...

build:
	go build -o bin/api ./cmd/api
	go build -o bin/import ./cmd/import

run:
	go run ./cmd/api

import-dry:
	go run ./cmd/import -file data/seed.json -dry-run
