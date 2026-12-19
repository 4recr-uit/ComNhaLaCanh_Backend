.PHONY: test vet build run import-dry \
	docker-build docker-up docker-down docker-logs docker-ps \
	docker-migrate docker-migrate-status docker-import docker-import-dry \
	docker-restart docker-smoke-test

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

docker-build:
	docker compose build

docker-up:
	docker compose up -d

docker-down:
	docker compose down

docker-logs:
	docker compose logs -f --tail=100 api

docker-ps:
	docker compose ps

docker-migrate:
	docker compose run --rm migrate up

docker-migrate-status:
	docker compose run --rm migrate status

docker-import:
	docker compose run --rm import

docker-import-dry:
	docker compose run --rm import -dry-run

docker-restart:
	docker compose restart api

docker-smoke-test:
ifeq ($(OS),Windows_NT)
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/smoke-test.ps1
else
	sh scripts/smoke-test.sh
endif
