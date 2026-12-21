# API contracts — authentication and account notebook

`openapi.yaml` is the wire contract. `auth-v1.json` contains synthetic request/response
examples consumed by Go model tests and Android MockWebServer tests. `auth-policy.json`
checks Unicode code point limits and email normalization in both implementations.
`notebook-v1.json` contains six sequential favorites cases replayed against the real
Go HTTP/PostgreSQL implementation and parsed by Android's HTTP tests.

The canonical files live here. Android keeps identical copies in
`app/src/test/resources/contracts/` so each repository can build independently.
When changing the contract, update both copies and run:

```powershell
python -m pip install -r scripts/requirements-contract.txt
python scripts/validate_auth_contract.py --android ../ComNhaLaCanh
```

Google challenge/login, refresh, logout and me are implemented with PostgreSQL.
Email registration/login implement direct account creation and shared sessions.
Forgot/reset-password use a durable email queue and migration 000005. Email verification/OTP operations
were removed. See [AUTH_GOOGLE.md](../docs/AUTH_GOOGLE.md).
The Google token in the fixture is synthetic; only tests replace the external verifier.
Runtime never accepts a mock token and has no in-memory authentication fallback.

## Notebook protocol (migration 000006)

`GET /v1/me/favorites` returns the complete `{revision, savedIds}` snapshot, including
IDs whose recipes are temporarily unavailable. There is no incremental cursor or
separate tombstone: clients replace the server snapshot and overlay their durable outbox.

`POST /v1/me/favorites` requires `operationId` (lowercase UUID), `recipeId`, `saved`
(including false) and `baseRevision` (including zero). A row lock serializes operations
per account. A matching revision applies one intent, increments revision even for a
no-op, and stores a receipt in the same transaction. Replaying an identical receipt
returns the current snapshot; changing its body is a 400. Receipts are account scoped
and retained until the account is deleted. An active collection has at most 5000 IDs.

409 returns the standard error plus `current`, without applying or recording the
operation. Clients overlay still-pending intents onto `current`, assign a new operation
ID/revision to the rejected intent and retry. A newer local intent for the same recipe
supersedes that rejected intent. For a recipe changed on two devices, the last
server-accepted intent wins; unrelated recipes are preserved. Unsent removals may be
sent before additions so a full collection can recover.

After a lost response, retain the exact UUID/body until acknowledged, even across app
restarts. Persist the prepared request before sending and persist the returned snapshot
and outbox acknowledgement together. Honor `Retry-After`; HTTP/network failures never
clear local bookmarks. Android synchronizes at foreground entry, after local edits,
on manual retry and every 30 seconds while foreground. Failed requests use backoff.
There is no synchronization while the app is closed in this version.

All notebook responses use `Cache-Control: no-store`. Identity comes from the session,
never from client user IDs. Guest data stays separate and is not automatically imported.
Android's existing account-local favorites enter the outbox on first initialization;
the outbox becomes their durable source of truth, with `kitchen_v2` as a UI projection.
