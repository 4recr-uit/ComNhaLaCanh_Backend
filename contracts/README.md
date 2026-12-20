# Email auth contract — milestones 1–2

`openapi.yaml` is the wire contract. `auth-v1.json` contains synthetic request/response
examples consumed by Go model tests and Android MockWebServer tests. `auth-policy.json`
checks Unicode code point limits and email normalization in both implementations.

The canonical files live here. Android keeps identical copies in
`app/src/test/resources/contracts/` so each repository can build independently.
When changing the contract, update both copies and run:

```powershell
python -m pip install -r scripts/requirements-contract.txt
python scripts/validate_auth_contract.py --android ../ComNhaLaCanh
```

Auth handlers are now implemented and mounted when `AUTH_ENABLED=true` with PostgreSQL and SMTP configured.
OpenAPI operations are marked `implemented`; default runtime keeps `AUTH_ENABLED=false` until secrets,
migrated database (`000002`), and SMTP are provided. No in-memory user store is shipped in production.

## Verification screen contract for milestone 3

- Email summary, six-digit input, confirm button, resend button and back/change-email action.
- Deadline-based countdown survives recreation; password/OTP are not saved.
- A single pending operation disables duplicate submits; requests can be cancelled.
- Wrong/expired code shows a generic inline error; 429 uses Retry-After.
- Mail/network failure preserves the pending registration and exposes retry.
- Verification returns to Login with email populated, never directly authenticates the app.

The stored hash implementation currently enforces length/resource bounds. A production
common-password blocklist, registration challenge service, mail sender and throttling
must be added before exposing register/login handlers in milestones 3–4.
