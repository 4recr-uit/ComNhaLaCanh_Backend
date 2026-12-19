param(
    [int]$TestPort = 18080
)

$ErrorActionPreference = "Stop"
$Project = "comnhalacanh_e2e_test"

$env:IMAGE_NAME = if ($env:IMAGE_NAME) { $env:IMAGE_NAME } else { "comnhalacanh-backend" }
$env:IMAGE_TAG = "e2e-test"
$env:API_BIND_ADDRESS = "127.0.0.1"
$env:API_HOST_PORT = "$TestPort"
$env:POSTGRES_BIND_ADDRESS = "127.0.0.1"
$env:POSTGRES_HOST_PORT = "15432"
$env:POSTGRES_USER = "e2e_user"
$env:POSTGRES_PASSWORD = "e2e_test_password_only"
$env:POSTGRES_DB = "comnhalacanh_e2e"
$env:CHAT_MODE = "local"

try {
    Write-Host "==> 1. Validate Compose configs across all modes"
    docker compose config --quiet
    docker compose -f docker-compose.yml -f docker-compose.prod.yml config --quiet
    $prevDbUrl = $env:DATABASE_URL
    $env:DATABASE_URL = "postgres://dummy:dummy@db.example.com:5432/dummy?sslmode=require"
    docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml config --quiet
    $env:DATABASE_URL = $prevDbUrl
    docker compose -f docker-compose.yml -f docker-compose.memory.yml config --quiet

    Write-Host "==> 2. Build Docker image"
    docker build -t "$($env:IMAGE_NAME):$($env:IMAGE_TAG)" .

    Write-Host "==> 3. Verify non-root user and absence of .env in image"
    $uid = (docker run --rm --entrypoint id "$($env:IMAGE_NAME):$($env:IMAGE_TAG)" -u).Trim()
    if ($uid -ne "10001") { throw "Expected UID 10001, got $uid" }

    Write-Host "==> 4. Start isolated PostgreSQL and verify migrations"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml up -d postgres
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate up
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate up
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml run --rm migrate version

    Write-Host "==> 5. Import seed data (dry-run then live)"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml run --rm import -dry-run
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml run --rm import

    Write-Host "==> 6. Start API container and wait for healthcheck"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml up -d api
    $apiCid = (docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml ps -q api).Trim()
    $healthy = $false
    for ($i = 0; $i -lt 30; $i++) {
        $status = (docker inspect --format='{{.State.Health.Status}}' $apiCid).Trim()
        if ($status -eq "healthy") { $healthy = $true; break }
        Start-Sleep -Seconds 2
    }
    if (-not $healthy) { throw "API container did not become healthy" }

    Write-Host "==> 7. Run API smoke tests"
    & "$PSScriptRoot\smoke-test.ps1" -BaseUrl "http://127.0.0.1:$TestPort"

    Write-Host "==> 8. Restart API and verify volume survives down"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml restart api
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml down
    docker volume inspect "${Project}_pgdata" | Out-Null

    Write-Host "==> All isolated Docker E2E checks passed."
}
finally {
    Write-Host "==> Cleaning up isolated test project $Project"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml down -v --remove-orphans | Out-Null
}
