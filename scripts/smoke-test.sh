#!/usr/bin/env sh
set -eu

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
BASE_URL="${BASE_URL%/}"

echo "==> Running API smoke tests against ${BASE_URL}"

check_get() {
    path="$1"
    expected_substr="$2"
    body="$(curl -fsS --max-time 10 "${BASE_URL}${path}")"
    if [ -n "${expected_substr}" ]; then
        printf '%s' "${body}" | grep -q "${expected_substr}" || {
            echo "FAIL GET ${path}: expected '${expected_substr}', got: ${body}" >&2
            exit 1
        }
    fi
    echo "PASS GET ${path}"
}

check_get "/healthz" '"status":"ok"'
check_get "/readyz" '"status":"ready"'
check_get "/v1/ingredients?q=dau%20phu" 'dau-hu-chien'
check_get "/v1/recipes" 'thit-kho-trung'
check_get "/v1/recipes/thit-kho-trung?servings=2" '"selectedServings":2'
check_get "/v1/recipes/thit-kho-trung?servings=2" '"offlineScaling":{"version":1,"baseServings":4'

rec_payload='{"servings":4,"pantry":[{"ingredientId":"thit-ba-chi","quantity":300,"unit":"g"}]}'
rec_body="$(curl -fsS --max-time 10 -X POST -H "Content-Type: application/json" -d "${rec_payload}" "${BASE_URL}/v1/recommendations")"
printf '%s' "${rec_body}" | grep -q 'thit-kho-trung' || {
    echo "FAIL POST /v1/recommendations: missing thit-kho-trung: ${rec_body}" >&2
    exit 1
}
printf '%s' "${rec_body}" | grep -q '"missingQty":200' || {
    echo "FAIL POST /v1/recommendations: expected missingQty 200: ${rec_body}" >&2
    exit 1
}
echo "PASS POST /v1/recommendations (thit-kho-trung missing 200 g thit-ba-chi)"

chat_payload='{"turnId":"smoke-1","recipeId":"thit-kho-trung","servings":4,"message":"Neu chi co 300 g thit ba chi thi nau 4 phan con thieu bao nhieu?","pantry":[{"ingredientId":"thit-ba-chi","quantity":300,"unit":"g"}]}'
guest_code="$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' -X POST -H "Content-Type: application/json" -d "${chat_payload}" "${BASE_URL}/v1/chat")"
[ "${guest_code}" = "401" ] || { echo "FAIL guest AI access returned ${guest_code}, expected 401" >&2; exit 1; }
echo 'PASS guest POST /v1/chat requires login'
if [ -n "${SMOKE_ACCESS_TOKEN:-}" ]; then
chat_body="$(curl -fsS --max-time 10 -X POST -H "Authorization: Bearer ${SMOKE_ACCESS_TOKEN}" -H "Content-Type: application/json" -d "${chat_payload}" "${BASE_URL}/v1/chat")"
printf '%s' "${chat_body}" | grep -q '"recipeId":"thit-kho-trung"' || {
    echo "FAIL POST /v1/chat: unexpected response: ${chat_body}" >&2
    exit 1
}
echo "PASS authenticated POST /v1/chat"
else
    echo 'SKIP authenticated AI response: provide SMOKE_ACCESS_TOKEN (no anonymous fallback)'
fi
echo "==> All smoke tests passed."
