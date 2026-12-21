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
export DATABASE_URL="postgres://e2e_user:e2e_test_password_only@postgres:5432/comnhalacanh_e2e?sslmode=disable"
export CHAT_MODE="local"
export GOOGLE_WEB_CLIENT_ID="123456-ci.apps.googleusercontent.com"

cleanup() {
    echo "==> Cleaning up isolated test project ${PROJECT}"
    docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT

assert_isolated_database_target() {
    docker compose -p "${PROJECT}" --profile tools -f docker-compose.yml -f docker-compose.prod.yml config --format json |
        python3 -c 'import json, os, sys, urllib.parse
config = json.load(sys.stdin)
expected = os.environ["DATABASE_URL"]
for name in ("migrate", "import"):
    service = config["services"][name]
    actual = service.get("environment", {}).get("DATABASE_URL")
    parsed = urllib.parse.urlparse(actual or "")
    if actual != expected or parsed.hostname != "postgres" or parsed.path != "/comnhalacanh_e2e":
        raise SystemExit("Refusing E2E write: resolved database target is not the isolated test database")
print("Verified migrate and import use the isolated test database")'
}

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
assert_isolated_database_target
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

# A real configured auth service must read the migrated challenge table.
curl -fsS -X POST "http://127.0.0.1:${TEST_PORT}/v1/auth/google/challenge" | grep -q '"challengeId"'
auth_status=$(curl -sS -o /dev/null -w '%{http_code}' -X POST \
    -H 'Content-Type: application/json' \
    -d '{"idToken":"invalid","challengeId":"00000000-0000-4000-8000-000000000001"}' \
    "http://127.0.0.1:${TEST_PORT}/v1/auth/google")
[ "${auth_status}" = "401" ] || { echo "Invalid Google token was not rejected" >&2; exit 1; }

echo "==> 8. Exercise email registration, login, profile, refresh, and logout"
auth_email="docker-e2e-$(date +%s)-$$@example.test"
auth_password="a sufficiently long e2e password"
register_body="$(printf '{"displayName":"Docker E2E","email":"%s","password":"%s"}' "$auth_email" "$auth_password")"
register_response="$(curl -fsS -X POST -H 'Content-Type: application/json' --data-binary "$register_body" "http://127.0.0.1:${TEST_PORT}/v1/auth/register")"
SMOKE_ACCESS_TOKEN="$(printf '%s' "$register_response" | python3 -c 'import json,sys; print(json.load(sys.stdin)["accessToken"])')" BASE_URL="http://127.0.0.1:${TEST_PORT}" sh scripts/smoke-test.sh
printf '%s' "$register_response" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d["user"]["emailVerified"] is False'
me_response="$(curl -fsS -H "Authorization: Bearer $(printf '%s' "$register_response" | python3 -c 'import json,sys; print(json.load(sys.stdin)["accessToken"])')" "http://127.0.0.1:${TEST_PORT}/v1/me")"
printf '%s' "$me_response" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d["emailVerified"] is False'
login_body="$(printf '{"email":"%s","password":"%s"}' "$auth_email" "$auth_password")"
login_response="$(curl -fsS -X POST -H 'Content-Type: application/json' --data-binary "$login_body" "http://127.0.0.1:${TEST_PORT}/v1/auth/login")"
REGISTER_RESPONSE="$register_response" LOGIN_RESPONSE="$login_response" NOTEBOOK_BASE_URL="http://127.0.0.1:${TEST_PORT}" python3 - <<'PY'
import json, os, urllib.request, uuid
base = os.environ['NOTEBOOK_BASE_URL'] + '/v1/me/favorites'
first = json.loads(os.environ['REGISTER_RESPONSE'])['accessToken']
second = json.loads(os.environ['LOGIN_RESPONSE'])['accessToken']
def call(token, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base, data=data, headers={'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=10) as response:
        assert response.headers['Cache-Control'] == 'no-store'
        return json.load(response)
assert call(first) == {'revision': 0, 'savedIds': []}
save = {'operationId': str(uuid.uuid4()), 'recipeId': 'thit-kho-trung', 'saved': True, 'baseRevision': 0}
assert call(first, save) == {'revision': 1, 'savedIds': ['thit-kho-trung']}
assert call(second) == {'revision': 1, 'savedIds': ['thit-kho-trung']}
assert call(first, save)['revision'] == 1
remove = {'operationId': str(uuid.uuid4()), 'recipeId': 'thit-kho-trung', 'saved': False, 'baseRevision': 1}
assert call(second, remove) == {'revision': 2, 'savedIds': []}
assert call(first, save) == {'revision': 2, 'savedIds': []}
print('PASS notebook cross-session save/remove and durable replay receipts')
PY
refresh_token="$(printf '%s' "$login_response" | python3 -c 'import json,sys; print(json.load(sys.stdin)["refreshToken"])')"
refresh_body="$(printf '{"refreshToken":"%s"}' "$refresh_token")"
refresh_response="$(curl -fsS -X POST -H 'Content-Type: application/json' --data-binary "$refresh_body" "http://127.0.0.1:${TEST_PORT}/v1/auth/refresh")"
rotated_refresh="$(printf '%s' "$refresh_response" | python3 -c 'import json,sys; print(json.load(sys.stdin)["refreshToken"])')"
rotated_access="$(printf '%s' "$refresh_response" | python3 -c 'import json,sys; print(json.load(sys.stdin)["accessToken"])')"
logout_body="$(printf '{"refreshToken":"%s"}' "$rotated_refresh")"
logout_status="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary "$logout_body" "http://127.0.0.1:${TEST_PORT}/v1/auth/logout")"
[ "$logout_status" = "204" ] || { echo "Email session logout returned ${logout_status}, expected 204" >&2; exit 1; }
me_after_logout="$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${rotated_access}" "http://127.0.0.1:${TEST_PORT}/v1/me")"
[ "$me_after_logout" = "401" ] || { echo "Logged-out access token returned ${me_after_logout}, expected 401" >&2; exit 1; }
chat_after_logout="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer ${rotated_access}" -H 'Content-Type: application/json' -d '{"turnId":"revoked","message":"Hello"}' "http://127.0.0.1:${TEST_PORT}/v1/chat")"
[ "$chat_after_logout" = "401" ] || { echo "Logged-out access token still uses AI" >&2; exit 1; }
echo "PASS email registration, login, profile, refresh, and logout"

echo "==> 9. Restart & recreate API container and verify data + SIGTERM"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml restart api
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml logs --tail=50 api | grep -q "server stopped cleanly" || {
    echo "FAIL: expected clean SIGTERM shutdown log" >&2
    exit 1
}
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml up -d --force-recreate api
BASE_URL="http://127.0.0.1:${TEST_PORT}" sh scripts/smoke-test.sh

echo "==> 10. Verify volume survives docker compose down"
docker compose -p "${PROJECT}" -f docker-compose.yml -f docker-compose.prod.yml down
docker volume inspect "${PROJECT}_pgdata" >/dev/null

echo "==> All isolated Docker E2E checks passed."
