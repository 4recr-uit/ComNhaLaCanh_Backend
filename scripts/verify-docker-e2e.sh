#!/usr/bin/env sh
set -eu

# Isolated end-to-end Docker verification using a dedicated Compose project name and port.
# Never modifies or deletes production/dev pgdata volumes.
PROJECT="comnhalacanh_e2e_test"
TEST_PORT="${TEST_PORT:-18080}"
export IMAGE_NAME="${IMAGE_NAME:-comnhalacanh-backend}"
export IMAGE_TAG="${IMAGE_TAG:-e2e-test}"
export API_BIND_ADDRESS="127.0.0.1"
export API_HOST_PORT="${TEST_PORT}"
export POSTGRES_BIND_ADDRESS="127.0.0.1"
export POSTGRES_HOST_PORT="15432"
export POSTGRES_USER="e2e_user"
export POSTGRES_PASSWORD="e2e_test_password_only"
export POSTGRES_DB="comnhalacanh_e2e"
export CHAT_MODE="local"

cleanup() {
    echo "==> Cleaning up isolated test project ${PROJECT}"
    docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "==> 1. Validate Compose configs across all modes"
docker compose config --quiet
docker compose -f docker-compose.yml -f docker-compose.prod.yml config --quiet
DATABASE_URL="postgres://dummy:dummy@db.example.com:5432/dummy?sslmode=require" \
    docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml config --quiet
docker compose -f docker-compose.yml -f docker-compose.memory.yml config --quiet

echo "==> 2. Build Docker image"
docker build -t "${IMAGE_NAME}:${IMAGE_TAG}" .

echo "==> 3. Verify non-root user and absence of .env in image"
uid="$(docker run --rm --entrypoint id "${IMAGE_NAME}:${IMAGE_TAG}" -u)"
[ "${uid}" = "10001" ] || { echo "Expected UID 10001, got ${uid}" >&2; exit 1; }
if docker run --rm --entrypoint sh "${IMAGE_NAME}:${IMAGE_TAG}" -c 'ls -la /app/.env* 2>/dev/null'; then
    echo "FAIL: .env file found inside image" >&2
    exit 1
fi

echo "==> 4. Start isolated PostgreSQL and verify migrations (idempotent)"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml up -d postgres
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate up
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate up
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate version

echo "==> 5. Import seed data (dry-run then live)"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml run --rm import -dry-run
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml run --rm import

echo "==> 6. Start API container and wait for healthcheck"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml up -d api
i=0
while [ "${i}" -lt 30 ]; do
    status="$(docker inspect --format='{{.State.Health.Status}}' "$(docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml ps -q api)")"
    if [ "${status}" = "healthy" ]; then
        break
    fi
    i=$((i + 1))
    sleep 2
done
[ "${status}" = "healthy" ] || { echo "API container failed to become healthy (status=${status})" >&2; exit 1; }

echo "==> 7. Run API smoke tests"
BASE_URL="http://127.0.0.1:${TEST_PORT}" sh scripts/smoke-test.sh

echo "==> 8. Restart & recreate API container and verify data + SIGTERM"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml restart api
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml logs --tail=50 api | grep -q "server stopped cleanly" || {
    echo "FAIL: expected clean SIGTERM shutdown log" >&2
    exit 1
}
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml up -d --force-recreate api
BASE_URL="http://127.0.0.1:${TEST_PORT}" sh scripts/smoke-test.sh

echo "==> 9. Verify volume survives docker compose down"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml down
docker volume inspect "${PROJECT}_pgdata" >/dev/null

echo "==> All isolated Docker E2E checks passed."
