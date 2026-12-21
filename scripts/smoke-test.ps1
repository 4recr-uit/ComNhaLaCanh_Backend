param(
    [string]$BaseUrl = $(if ($env:BASE_URL) { $env:BASE_URL } else { "http://127.0.0.1:8080" })
)

$ErrorActionPreference = "Stop"
$BaseUrl = $BaseUrl.TrimEnd('/')

Write-Host "==> Running API smoke tests against $BaseUrl"

# 1. GET /healthz
$health = Invoke-RestMethod -Method Get -Uri "$BaseUrl/healthz" -TimeoutSec 10
if ($health.status -ne "ok") {
    throw "FAIL GET /healthz: unexpected status $($health | ConvertTo-Json -Compress)"
}
Write-Host "PASS GET /healthz"

# 2. GET /readyz
$ready = Invoke-RestMethod -Method Get -Uri "$BaseUrl/readyz" -TimeoutSec 10
if ($ready.status -ne "ready") {
    throw "FAIL GET /readyz: unexpected status $($ready | ConvertTo-Json -Compress)"
}
Write-Host "PASS GET /readyz"

# 3. GET /v1/ingredients?q=dau%20phu
$ings = Invoke-RestMethod -Method Get -Uri "$BaseUrl/v1/ingredients?q=dau%20phu" -TimeoutSec 10
$ingIds = @($ings.items | ForEach-Object { $_.id })
if ($ingIds -notcontains "dau-hu-chien" -or $ingIds -notcontains "dau-hu-trang") {
    throw "FAIL GET /v1/ingredients?q=dau%20phu: missing expected tofu items: $($ingIds -join ', ')"
}
Write-Host "PASS GET /v1/ingredients?q=dau%20phu"

# 4. GET /v1/recipes
$recipes = Invoke-RestMethod -Method Get -Uri "$BaseUrl/v1/recipes" -TimeoutSec 10
if ($recipes.total -lt 9) {
    throw "FAIL GET /v1/recipes: expected total >= 9, got $($recipes.total)"
}
Write-Host "PASS GET /v1/recipes (total=$($recipes.total))"

# 5. GET /v1/recipes/thit-kho-trung?servings=2
$detail = Invoke-RestMethod -Method Get -Uri "$BaseUrl/v1/recipes/thit-kho-trung?servings=2" -TimeoutSec 10
$porkLine = $detail.ingredients | Where-Object { $_.ingredientId -eq "thit-ba-chi" } | Select-Object -First 1
if ($detail.selectedServings -ne 2 -or $null -eq $porkLine -or $porkLine.quantity -ne 250) {
    throw "FAIL GET /v1/recipes/thit-kho-trung?servings=2: unexpected scaling"
}
Write-Host "PASS GET /v1/recipes/thit-kho-trung?servings=2"
if ($detail.offlineScaling.version -ne 1 -or $detail.offlineScaling.baseServings -ne 4 -or
    $detail.offlineScaling.ingredientQuantities.PSObject.Properties[$porkLine.id].Value -ne 500 -or
    $null -eq $detail.offlineScaling.nutritionPerServing) {
    throw "FAIL recipe offline scaling basis is missing or rounded"
}
Write-Host "PASS recipe offline scaling basis"

# 6. POST /v1/recommendations (4 servings, 300 g thit-ba-chi -> missing 200 g)
$recPayload = @{
    servings = 4
    pantry   = @(
        @{
            ingredientId = "thit-ba-chi"
            quantity     = 300
            unit         = "g"
        }
    )
} | ConvertTo-Json -Depth 4

$recResp = Invoke-RestMethod -Method Post -Uri "$BaseUrl/v1/recommendations" -ContentType "application/json" -Body $recPayload -TimeoutSec 10
$tktMatch = $recResp.needMore | Where-Object { $_.recipe.id -eq "thit-kho-trung" } | Select-Object -First 1
if ($null -eq $tktMatch) {
    throw "FAIL POST /v1/recommendations: thit-kho-trung not found in needMore"
}
$porkMiss = $tktMatch.missingItems | Where-Object { $_.ingredientId -eq "thit-ba-chi" } | Select-Object -First 1
if ($null -eq $porkMiss -or $porkMiss.missingQty -ne 200 -or $porkMiss.unit -ne "g") {
    throw "FAIL POST /v1/recommendations: expected thit-ba-chi missingQty=200 g, got $($porkMiss | ConvertTo-Json -Compress)"
}
Write-Host "PASS POST /v1/recommendations (thit-kho-trung missing 200 g thit-ba-chi)"

# 7. POST /v1/chat (CHAT_MODE=local compatible)
$chatPayload = @{
    turnId   = "smoke-1"
    recipeId = "thit-kho-trung"
    servings = 4
    message  = "Nếu chỉ có 300 g thịt ba chỉ thì nấu 4 phần còn thiếu bao nhiêu?"
    pantry   = @(
        @{
            ingredientId = "thit-ba-chi"
            quantity     = 300
            unit         = "g"
        }
    )
} | ConvertTo-Json -Depth 4

$chatResp = Invoke-RestMethod -Method Post -Uri "$BaseUrl/v1/chat" -ContentType "application/json" -Body $chatPayload -TimeoutSec 10
if ([string]::IsNullOrWhiteSpace($chatResp.reply) -or $chatResp.calculation.recipeId -ne "thit-kho-trung") {
    throw "FAIL POST /v1/chat: unexpected response $($chatResp | ConvertTo-Json -Compress)"
}
Write-Host "PASS POST /v1/chat"
Write-Host "==> All smoke tests passed."
