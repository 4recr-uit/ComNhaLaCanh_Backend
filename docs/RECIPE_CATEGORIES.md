# Application recipe categories

The Android groups stay `main` (Món mặn), `soup` (Món canh), and `vegetable` (Món rau).
`other` is returned for standalone meals, desserts/drinks, or insufficient evidence; those
recipes remain available in All/search/saved IDs. IDs, recipe lines, quantities, steps,
bookmarks, and offline download keys are unchanged.

## Source storage and API projection

The existing PostgreSQL `recipes.category` column retains its source value, such as
`mon_xao` or `mon_canh`. No backend schema migration or catalog reimport is required.
The API projects this value into `category` and adds optional `sourceCategory` to recipe
summaries/details (including recommendation/chat cards). Canonical seed categories keep
working. Normalization runs when importing into MemoryStore and when loading PostgreSQL
snapshots/details, so previously imported source-only rows work after an API restart.
An upsert writes the preserved source category back, never the derived category.

The shared policy is `internal/catalog/recipe_category_policy.json`, mirrored verbatim in
`vietnamese_recipe_dataset/src/recipe_dataset/processing/recipe_category_policy.json`.
The pipeline's source `category` remains unchanged and additive `app_category` is the
corresponding API category. Keep both policy copies in sync.

## Ordered rules (version 1)

1. Keep established application categories (`main`, `soup`, `vegetable`).
2. Keep desserts, drinks and standalone meals outside these groups (`other`).
3. Recognize soup source categories and soup titles, avoiding `cánh gà` / `canh ga chien`.
4. Recognize explicit meat/fish source categories.
5. Use primary animal-protein evidence for `main`; seasonings/optional ingredients do not count.
6. Use primary vegetable/tofu/mushroom evidence or an explicit vegetable category for `vegetable`.
7. Leave insufficient evidence as `other`; never label every stir-fry as `main`.

Names use word boundaries and Vietnamese normalization. Botanical `cà` names, butter `bơ`,
fish sauce and vegetarian substitutes must not become fish/beef evidence. Rules are
conservative and not an allergy/vegetarian certification. Ambiguous data can be reviewed
by its retained source category and original recipe ID.

Canonical filters are applied to the normalized category before counts/pagination. Legacy
source-category filters remain available (`mon_xao` etc.); reserved canonical `other` always
means the application group. Search, saved-ID filtering, recipe detail, recommendations,
and chat cards use the same normalized catalog.

## Verification

```powershell
$env:TEST_DATABASE_URL='postgres://category_test:category_test_local@127.0.0.1:15439/category_test?sslmode=disable'
$env:CHECK_PIPELINE_CATEGORY_POLICY='1'
go test -race -count=1 ./...
go vet ./...
go build ./cmd/...
.venv-contract/Scripts/python.exe scripts/validate_auth_contract.py --android ../ComNhaLaCanh --dataset ../vietnamese_recipe_dataset
```

Use only an isolated test database. PostgreSQL tests cover source-only rows, restart,
idempotent import, stable IDs and surviving account bookmarks/revision. Shared policy cases
also run in Python; Android checks wire mapping and offline provenance persistence.

For real Android integration, build an extended local test catalog:

```powershell
python scripts/build_category_test_seed.py
```

Run migrations/import and start the API against an isolated local DB with this seed,
`CHAT_MODE=local`, port 18081 and a high test rate limit. Reverse that port for the chosen
emulator, then pass both `notebookTestBaseUrl` and `categoryTestBaseUrl`:

```powershell
.\gradlew.bat :app:connectedDebugAndroidTest "-Pandroid.testInstrumentationRunnerArguments.notebookTestBaseUrl=http://127.0.0.1:18081/" "-Pandroid.testInstrumentationRunnerArguments.categoryTestBaseUrl=http://127.0.0.1:18081/"
```

The Gradle command runs from the Android checkout. Omitting `categoryTestBaseUrl` skips
only the category-specific real-backend test, preserving existing seed-only test setups.
Existing downloaded recipes keep their IDs/content; refresh their offline copies to receive
new category metadata. This change does not deploy the backend or rewrite production data.

## Verification results for this implementation

- Go: 192 passing test/subtest results with `-race -count=1` and isolated PostgreSQL 16;
  no failures. The optional `TestRun014Chat` full-corpus/gateway case was skipped because
  its external fixture configuration was not supplied. Category memory/PostgreSQL cases ran.
- `go vet ./...`, `go build ./cmd/...`, OpenAPI validation, Android fixture equality and
  Go/Python category policy equality passed. Existing 9 auth, 6 notebook and 70 offline
  contract cases remain valid.
- Docker E2E passed: fresh Linux image, migrations 1–6, idempotent import, API smoke,
  authenticated chat, cross-session notebook replay, refresh/logout and restart.
- Python: 98 tests passed, coverage 88% (new classifier 100%); Ruff lint/format and JSON
  Schema checks passed. PostgreSQL export was imported into a separate test database,
  then reimported after removing its new projection column to simulate an older schema;
  the recipe ID/source category remained stable and the application category was restored.
- Android: 157 unit tests and 77 instrumentation tests passed with no failures/skips.
  Instrumentation used a fresh isolated API 37 emulator and a local Go/PostgreSQL API
  containing the original 9 seed recipes plus 45 category regression cases. Lint had
  0 errors / 30 existing warnings; debug/release builds passed.
- A synthetic 14,984-recipe source-category catalog passed dry-run validation and repeated
  in-memory import without writing to a database. This is a size/regression check, not a
  claim that all production recipes have been manually classified.

No production deployment, production import, tag creation or source-data ID rewrite was
performed. Backend deployment/restart activates the projection for existing catalog rows.
