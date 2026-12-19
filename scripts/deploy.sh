#!/usr/bin/env bash
set -euo pipefail

image_ref=${1:-}
mode=${2:-deploy}
if [[ ! $image_ref =~ ^ghcr\.io/4recr-uit/comnhalacanh_backend@sha256:[0-9a-f]{64}$ ]]; then
  echo 'Usage: bash deploy.sh ghcr.io/4recr-uit/comnhalacanh_backend@sha256:<digest> [deploy|rollback-api]' >&2
  exit 2
fi
if [[ $mode != deploy && $mode != rollback-api ]]; then
  echo 'Expected deploy or rollback-api.' >&2
  exit 2
fi

case ${DEPLOY_DB_MODE:-internal} in
  internal) production_file=docker-compose.prod.yml ;;
  external) production_file=docker-compose.prod.external-db.yml ;;
  *)
    echo 'DEPLOY_DB_MODE must be internal or external.' >&2
    exit 2
    ;;
esac

exec 9>.deploy.lock
if ! flock -n 9; then
  echo 'Another deployment holds the lock for this Compose project.' >&2
  exit 1
fi

export BACKEND_IMAGE_REF="$image_ref"
compose=(docker compose --env-file .env.production
         -f docker-compose.yml -f "$production_file")

# Fail before pulling or migrating if the server still has an older Compose file.
for service in api migrate; do
  configured_images=$("${compose[@]}" config --images "$service")
  if ! grep -Fxq -- "$image_ref" <<< "$configured_images"; then
    echo "The Compose service $service must use the release digest. Update docker-compose.yml on the server." >&2
    exit 1
  fi
done

"${compose[@]}" pull api
if [[ $mode == deploy ]]; then
  "${compose[@]}" run --rm --no-deps --pull never -T migrate up
fi

"${compose[@]}" up -d --no-deps --no-build --pull never --wait --wait-timeout 90 api
"${compose[@]}" exec -T api /app/api -healthcheck -healthcheck-path=/readyz
printf 'API ready with %s\n' "$image_ref"
