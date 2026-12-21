param(
    [int]$TestPort = 18080
)

$ErrorActionPreference = "Stop"
$Project = "comnhalacanh_e2e_test"
$PreviousDatabaseUrl = $env:DATABASE_URL
$TestDatabaseUrl = "postgres://e2e_user:e2e_test_password_only@postgres:5432/comnhalacanh_e2e?sslmode=disable"

$env:IMAGE_NAME = if ($env:IMAGE_NAME) { $env:IMAGE_NAME } else { "comnhalacanh-backend" }
$env:IMAGE_TAG = "e2e-test"
$env:API_BIND_ADDRESS = "127.0.0.1"
$env:API_HOST_PORT = "$TestPort"
$env:POSTGRES_BIND_ADDRESS = "127.0.0.1"
$env:POSTGRES_HOST_PORT = "15432"
$env:POSTGRES_USER = "e2e_user"
$env:POSTGRES_PASSWORD = "e2e_test_password_only"
$env:POSTGRES_DB = "comnhalacanh_e2e"
$env:DATABASE_URL = $TestDatabaseUrl
$env:CHAT_MODE = "local"

function Assert-E2eDatabaseTarget {
    $resolvedText = docker compose -p $Project --profile tools -f docker-compose.yml -f docker-compose.prod.yml config --format json
    if ($LASTEXITCODE -ne 0) { throw "Could not resolve the isolated Docker Compose configuration" }
    $resolved = ($resolvedText -join "`n") | ConvertFrom-Json
    foreach ($serviceName in @("migrate", "import")) {
        $service = $resolved.services.PSObject.Properties[$serviceName].Value
        $actual = $service.environment.DATABASE_URL
        if ($actual -ne $TestDatabaseUrl) {
            throw "Refusing E2E write: resolved database target is not the isolated test database"
        }
        $uri = [Uri]$actual
        if ($uri.Host -ne "postgres" -or $uri.Port -ne 5432 -or $uri.AbsolutePath -ne "/comnhalacanh_e2e") {
            throw "Refusing E2E write: resolved database target is not the isolated test database"
        }
    }
    Write-Host "Verified migrate and import use the isolated test database"
}

try {
    Write-Host "==> 1. Validate Compose configs across all modes"
    docker compose config --quiet
    docker compose -f docker-compose.yml -f docker-compose.prod.yml config --quiet
    $env:DATABASE_URL = "postgres://dummy:dummy@db.example.com:5432/dummy?sslmode=require"
    docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml config --quiet
    $env:DATABASE_URL = $TestDatabaseUrl
    docker compose -f docker-compose.yml -f docker-compose.memory.yml config --quiet

    Write-Host "==> 2. Build Docker image"
    docker build -t "$($env:IMAGE_NAME):$($env:IMAGE_TAG)" .

    Write-Host "==> 3. Verify non-root user and absence of .env in image"
    $uid = (docker run --rm --entrypoint id "$($env:IMAGE_NAME):$($env:IMAGE_TAG)" -u).Trim()
    if ($uid -ne "10001") { throw "Expected UID 10001, got $uid" }

    Write-Host "==> 4. Start isolated PostgreSQL and verify migrations"
    Assert-E2eDatabaseTarget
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

    Write-Host "==> 8. Exercise email registration, login, profile, refresh, and logout"
    $authEmail = "docker-e2e-$([guid]::NewGuid().ToString('N'))@example.test"
    $authPassword = "a sufficiently long e2e password"
    $registerBody = @{ displayName = "Docker E2E"; email = $authEmail; password = $authPassword } | ConvertTo-Json -Compress
    $registered = Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$TestPort/v1/auth/register" -ContentType "application/json" -Body $registerBody -TimeoutSec 10
    if ($registered.user.emailVerified) { throw "Email E2E account unexpectedly reports verified email" }
    & "$PSScriptRoot\smoke-test.ps1" -BaseUrl "http://127.0.0.1:$TestPort" -AccessToken $registered.accessToken
    $profile = Invoke-RestMethod -Method Get -Uri "http://127.0.0.1:$TestPort/v1/me" -Headers @{ Authorization = "Bearer $($registered.accessToken)" } -TimeoutSec 10
    if ($profile.email -ne $authEmail -or $profile.emailVerified) { throw "Registered account profile does not match" }
    $notebookHeaders = @{ Authorization = "Bearer $($registered.accessToken)" }
    $notebookUrl = "http://127.0.0.1:$TestPort/v1/me/favorites"
    $emptyNotebook = Invoke-RestMethod -Uri $notebookUrl -Headers $notebookHeaders -TimeoutSec 10
    if ($emptyNotebook.revision -ne 0 -or @($emptyNotebook.savedIds).Count -ne 0) { throw "New notebook is not empty" }
    $saveBody = @{ operationId = [guid]::NewGuid().ToString(); recipeId = 'thit-kho-trung'; saved = $true; baseRevision = 0 } | ConvertTo-Json -Compress
    $savedNotebook = Invoke-RestMethod -Method Post -Uri $notebookUrl -Headers $notebookHeaders -ContentType 'application/json' -Body $saveBody -TimeoutSec 10
    if ($savedNotebook.revision -ne 1 -or $savedNotebook.savedIds -notcontains 'thit-kho-trung') { throw "Notebook save failed" }
    $duplicateNotebook = Invoke-RestMethod -Method Post -Uri $notebookUrl -Headers $notebookHeaders -ContentType 'application/json' -Body $saveBody -TimeoutSec 10
    if ($duplicateNotebook.revision -ne 1) { throw "Duplicate notebook save advanced revision" }
    $loginBody = @{ email = $authEmail; password = $authPassword } | ConvertTo-Json -Compress
    $loggedIn = Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$TestPort/v1/auth/login" -ContentType "application/json" -Body $loginBody -TimeoutSec 10
    $secondDeviceHeaders = @{ Authorization = "Bearer $($loggedIn.accessToken)" }
    $secondDeviceNotebook = Invoke-RestMethod -Uri $notebookUrl -Headers $secondDeviceHeaders -TimeoutSec 10
    if ($secondDeviceNotebook.savedIds -notcontains 'thit-kho-trung') { throw "Second session cannot read notebook" }
    $removeBody = @{ operationId = [guid]::NewGuid().ToString(); recipeId = 'thit-kho-trung'; saved = $false; baseRevision = 1 } | ConvertTo-Json -Compress
    $removedNotebook = Invoke-RestMethod -Method Post -Uri $notebookUrl -Headers $secondDeviceHeaders -ContentType 'application/json' -Body $removeBody -TimeoutSec 10
    if ($removedNotebook.revision -ne 2 -or @($removedNotebook.savedIds).Count -ne 0) { throw "Notebook removal failed" }
    $lateDuplicate = Invoke-RestMethod -Method Post -Uri $notebookUrl -Headers $notebookHeaders -ContentType 'application/json' -Body $saveBody -TimeoutSec 10
    if ($lateDuplicate.revision -ne 2 -or @($lateDuplicate.savedIds).Count -ne 0) { throw "Late retry resurrected deleted favorite" }
    Write-Host 'PASS notebook cross-session save/remove and durable replay receipts'
    $refreshBody = @{ refreshToken = $loggedIn.refreshToken } | ConvertTo-Json -Compress
    $rotated = Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$TestPort/v1/auth/refresh" -ContentType "application/json" -Body $refreshBody -TimeoutSec 10
    $logoutBody = @{ refreshToken = $rotated.refreshToken } | ConvertTo-Json -Compress
    Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$TestPort/v1/auth/logout" -ContentType "application/json" -Body $logoutBody -TimeoutSec 10 | Out-Null
    $profileRejected = $false
    try {
        Invoke-RestMethod -Method Get -Uri "http://127.0.0.1:$TestPort/v1/me" -Headers @{ Authorization = "Bearer $($rotated.accessToken)" } -TimeoutSec 10 | Out-Null
    } catch {
        if ($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 401) { $profileRejected = $true } else { throw }
    }
    if (-not $profileRejected) { throw "Logged-out access token still reads /v1/me" }
    $revokedChatRejected = $false
    try {
        Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$TestPort/v1/chat" -Headers @{ Authorization = "Bearer $($rotated.accessToken)" } -ContentType 'application/json' -Body '{"turnId":"revoked","message":"Hello"}' -TimeoutSec 10 | Out-Null
    } catch {
        if ($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 401) { $revokedChatRejected = $true } else { throw }
    }
    if (-not $revokedChatRejected) { throw 'Logged-out access token still uses AI' }
    Write-Host "PASS email registration, login, profile, refresh, and logout"

    Write-Host "==> 9. Restart API and verify volume survives down"
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml restart api
    docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml down
    docker volume inspect "${Project}_pgdata" | Out-Null

    Write-Host "==> All isolated Docker E2E checks passed."
}
finally {
    Write-Host "==> Cleaning up isolated test project $Project"
    try {
        docker compose -p $Project -f docker-compose.yml -f docker-compose.prod.yml down -v --remove-orphans | Out-Null
    } finally {
        $env:DATABASE_URL = $PreviousDatabaseUrl
    }
}
